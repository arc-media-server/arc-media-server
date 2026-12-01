package scanner

import (
	"ams/internal/events"
	"context"
	"fmt"
	"io/fs"
	"log/slog"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"ams/internal/metadata"
	"ams/internal/store"
)

// Existing series metadata is refreshed at this age during metadata maintenance.
const resyncAfter = 7 * 24 * time.Hour

type episodeFile struct {
	fileID int64
	path   string
	ep     EpisodeName
}

type seriesGroup struct {
	name MovieName
	// The series' own folder, or "" when its files sit in the library folder itself.
	folder string
	files  []episodeFile
}

func (s *Scanner) collectEpisodeFile(ctx context.Context, lib *store.Library, root, path string, d fs.DirEntry,
	scanStart int64, groups map[string]*seriesGroup) error {
	fileID, err := s.recordFile(ctx, lib, path, d, scanStart, false)
	if err != nil {
		return err
	}
	key, name, ep, ok := ParseEpisodePath(root, path)
	if !ok {
		s.update(lib.ID, func(st *Status) { st.Unrecognised++ })
		s.log.Info("not recognised as an episode", "path", path)
		return s.store.SetFileItems(ctx, fileID, nil, 0)
	}
	g := groups[key]
	if g == nil {
		g = &seriesGroup{name: name}
		groups[key] = g
	}
	if g.folder == "" {
		if rel, err := filepath.Rel(root, path); err == nil && strings.Contains(filepath.ToSlash(rel), "/") {
			g.folder = filepath.Join(root, strings.Split(filepath.ToSlash(rel), "/")[0])
		}
	}
	g.files = append(g.files, episodeFile{fileID: fileID, path: path, ep: ep})
	return nil
}

func (s *Scanner) hasProviders() bool { return s.tvdb.Configured() || s.tmdb.Configured() }

func (s *Scanner) syncSeriesGroup(ctx context.Context, lib *store.Library, g *seriesGroup, log *slog.Logger) error {
	ctx, finish := s.working(ctx, lib.ID, "Checking series", activityTitle(g.name.Title, g.name.Year), "Checking saved metadata and local artwork")
	defer finish()
	groupFileIDs := make([]int64, 0, len(g.files))
	for _, f := range g.files {
		groupFileIDs = append(groupFileIDs, f.fileID)
	}
	id, created, err := s.ensureNamedItem(ctx, &store.Item{
		LibraryID: lib.ID, Kind: "series", Title: g.name.Title, Year: g.name.Year,
		TVDBID: g.name.TVDBID, TMDBID: g.name.TMDBID, IMDBID: g.name.IMDBID,
	}, seriesMatchKey(g.name), groupFileIDs)
	if err != nil {
		return err
	}
	if created {
		s.update(lib.ID, func(st *Status) { st.NewItems++ })
		// The library's preview may have identified it already: no need to search again.
		if c := s.remembered.get("shows", g.name); c != nil && g.name.TVDBID == 0 && g.name.TMDBID == 0 {
			tmdb, tvdb := int64(0), int64(0)
			if c.Provider == "tvdb" {
				tvdb = c.ID
			} else {
				tmdb = c.ID
			}
			if err := s.store.AdoptIDs(ctx, id, tmdb, tvdb, ""); err != nil {
				return err
			}
		}
	}
	// Explicitly unmatched titles still discover/link new files, but never re-import metadata.
	existing, err := s.store.GetItem(ctx, id)
	if err != nil {
		return err
	}
	if existing.MatchSuppressed {
		_, err := s.linkEpisodeFiles(ctx, lib, id, g.files, true)
		return err
	}
	// Local artwork and tvshow.nfo ids from the show's folder (before looking it up, so the ids are used).
	if g.folder != "" {
		art := seriesArt(g.folder)
		if err := s.store.SetLocalArt(ctx, id, art.Poster, art.Backdrop, art.Logo); err != nil {
			return err
		}
		if err := s.store.SetLocalTheme(ctx, id, art.Theme); err != nil {
			return err
		}
		if err := s.store.SetSeasonLocalPosters(ctx, id, art.Seasons); err != nil {
			return err
		}
		if nfo := readNFO(filepath.Join(g.folder, "tvshow.nfo")); !nfo.empty() {
			if err := s.store.AdoptIDs(ctx, id, nfo.TMDBID, nfo.TVDBID, nfo.IMDBID); err != nil {
				return err
			}
		}
	}
	syncedAt, err := s.store.SyncedAt(ctx, id)
	if err != nil {
		return err
	}

	series, err := s.store.GetItem(ctx, id)
	if err != nil {
		return err
	}
	fileIDs := make([]int64, 0, len(g.files))
	for _, file := range g.files {
		fileIDs = append(fileIDs, file.fileID)
	}
	links, err := s.store.FileLinks(ctx, fileIDs)
	if err != nil {
		return err
	}
	hasUnlinked := false
	for _, file := range g.files {
		hasUnlinked = hasUnlinked || len(links[file.fileID]) == 0
	}
	synced := false
	secondary, _ := ctx.Value(secondaryKey{}).(*secondaryShows)
	essential := syncedAt == 0 && secondary != nil && s.hasProviders()
	if essential {
		children, err := s.store.Children(ctx, id)
		if err != nil {
			return err
		}
		// Existing episodes may be moving between providers. Use the complete mapping
		// path so identity/history are never sacrificed for a faster refresh.
		essential = len(children) == 0
	}
	if s.hasProviders() && (created || series.MetadataState == "pending" || syncedAt == 0 && series.MetadataState == "matched" || series.MetadataState == "unmatched" && hasUnlinked) {
		if err := s.syncSeriesMetadata(ctx, lib, id, false, essential); err != nil {
			if ctx.Err() != nil {
				return err
			}
			s.update(lib.ID, func(st *Status) { st.MetadataErrors++ })
			log.Warn("series metadata failed", "series", g.name.Title, "err", err)
			s.retryLater(lib.ID)
		} else {
			synced = true
		}
	}
	if essential && synced {
		secondary.add(id, g.files)
	}

	// A genuinely new unlinked file can need new provider episodes. Previously linked
	// unknown files retry in metadata maintenance, not on every otherwise unchanged scan.
	canResync := !synced && s.hasProviders() && syncedAt != 0 && hasUnlinked
	unknown, err := s.linkEpisodeFiles(ctx, lib, id, g.files, !canResync)
	if err != nil {
		return err
	}
	if unknown > 0 && canResync {
		log.Info("unknown episodes found, refreshing metadata", "series", g.name.Title, "files", unknown)
		if err := s.SyncSeriesMetadata(metadata.WithFresh(ctx), lib, id, false); err != nil {
			s.update(lib.ID, func(st *Status) { st.MetadataErrors++ })
			log.Warn("series metadata failed", "series", g.name.Title, "err", err)
			s.retryLater(lib.ID)
		}
		if _, err = s.linkEpisodeFiles(ctx, lib, id, g.files, true); err != nil {
			return err
		}
	}
	// Episodes left behind by an earlier, wrong match no longer have files: clear them out.
	if n, err := s.store.DeleteOrphanEpisodes(ctx, id); err != nil {
		return err
	} else if n > 0 {
		log.Info("removed episodes no longer in the series", "series", g.name.Title, "count", n)
	}
	return nil
}

// SyncSeriesMetadata fetches a series from TVDB and TMDB, creates its episodes and rebuilds every
// provider ordering. Episodes are identified by the provider whose numbering the files use
// ("canonical"); the other provider's episodes are mapped onto them.
//
// Mapping by remembered ids and by air date + title is free and always done. The thorough mapping
// (a TMDB lookup per remaining episode, then looser matches) only runs when deep is set or the
// series is displayed in the other provider's ordering, since that's the only time it matters.
func (s *Scanner) SyncSeriesMetadata(ctx context.Context, lib *store.Library, seriesID string, deep bool) error {
	release, ok := s.store.BeginCatalogWork()
	if !ok {
		return ErrLibraryBusy
	}
	defer release()
	return s.syncSeriesMetadata(ctx, lib, seriesID, deep, false)
}

func (s *Scanner) syncSeriesMetadata(ctx context.Context, lib *store.Library, seriesID string, deep, essential bool) (err error) {
	series, err := s.store.GetItem(ctx, seriesID)
	if err != nil {
		return err
	}
	if series == nil {
		return fmt.Errorf("series %s not found", seriesID)
	}
	if series.MatchSuppressed {
		return nil
	}
	defer s.Events.Publish(events.Event{Topic: "catalog", LibraryID: lib.ID})
	if currentWork(ctx) == nil {
		var finish func()
		ctx, finish = s.working(ctx, lib.ID, "Refreshing series", activityTitle(series.Title, series.Year), "Updating known metadata")
		defer finish()
	}
	work := currentWork(ctx)
	work.BeginMetadata(seriesID)
	matched := false
	defer func() { work.FinishMetadata(err, matched) }()
	ctx = metadata.WithSeasonProgress(ctx, work.MetadataSeasons)
	lib = forSeries(lib, series)
	ctx = metadata.WithRegion(metadata.WithLanguage(ctx, lib.MetadataLanguage), lib.RatingRegion)
	ctx = metadata.WithEssentialTV(ctx, "")
	if essential {
		ctx = metadata.WithEssentialTV(metadata.WithPreviewCache(ctx), lib.SourceOrdering)
	}
	log := s.log.With("series", series.Title)
	ctx, save := s.traced(ctx, series.ID)
	defer save()

	var tvdbSeries, tmdbSeries *metadata.Series
	var orderings []metadata.Ordering
	tvdbID, tmdbID := series.TVDBID, series.TMDBID

	fetchTVDB := func() error {
		currentWork(ctx).Update("Fetching series and episodes", "TheTVDB")
		ser, types, err := s.tvdb.Series(ctx, tvdbID)
		if err != nil {
			return fmt.Errorf("tvdb series %d: %w", tvdbID, err)
		}
		currentWork(ctx).Update("Fetching episode orders", "TheTVDB")
		ords, err := s.tvdb.Orderings(ctx, tvdbID, types)
		if err != nil {
			return err
		}
		tvdbSeries = ser
		orderings = append(orderings, ords...)
		if tmdbID == 0 {
			tmdbID = ser.TMDBID
		}
		return nil
	}

	if s.tvdb.Configured() && (!essential || strings.HasPrefix(lib.SourceOrdering, "tvdb") || lib.DetailsProvider == "tvdb") {
		currentWork(ctx).Update("Matching series", "TheTVDB")
		if tvdbID == 0 {
			if tvdbID, err = s.tvdb.SearchSeries(ctx, series.Title, series.Year); err != nil {
				return fmt.Errorf("tvdb search: %w", err)
			}
		}
		if tvdbID != 0 {
			if err := fetchTVDB(); err != nil {
				return err
			}
		}
	}
	if s.tmdb.Configured() && (!essential || strings.HasPrefix(lib.SourceOrdering, "tmdb") || lib.DetailsProvider != "tvdb") {
		currentWork(ctx).Update("Matching series", "TMDB")
		if tmdbID == 0 && tvdbID != 0 {
			if tmdbID, err = s.tmdb.FindTV(ctx, strconv.FormatInt(tvdbID, 10), "tvdb_id"); err != nil {
				return fmt.Errorf("tmdb find: %w", err)
			}
		}
		if tmdbID == 0 && series.IMDBID != "" {
			if tmdbID, err = s.tmdb.FindTV(ctx, series.IMDBID, "imdb_id"); err != nil {
				return fmt.Errorf("tmdb find: %w", err)
			}
		}
		if tmdbID == 0 && tvdbSeries == nil {
			if tmdbID, err = s.tmdb.SearchTV(ctx, series.Title, series.Year); err != nil {
				return fmt.Errorf("tmdb search: %w", err)
			}
		}
		if tmdbID != 0 {
			currentWork(ctx).Update("Fetching series and episodes", "TMDB")
			ser, ords, err := s.tmdb.TV(ctx, tmdbID)
			if err != nil {
				return fmt.Errorf("tmdb series %d: %w", tmdbID, err)
			}
			tmdbSeries = ser
			orderings = append(orderings, ords...)
			if tvdbSeries == nil && ser.TVDBID != 0 && s.tvdb.Configured() && !essential {
				tvdbID = ser.TVDBID
				if err := fetchTVDB(); err != nil {
					return err
				}
			}
		}
	}

	if tvdbSeries == nil && tmdbSeries == nil {
		log.Info("no match found for series")
		s.update(lib.ID, func(st *Status) { st.Unmatched++ })
		return s.store.SetMetadataState(ctx, series.ID, "unmatched")
	}

	matched = true
	if err := s.validateProviderEpisodes(ctx, series.ID, lib.SourceOrdering, orderings); err != nil {
		return err
	}

	// Episodes are identified by the provider the filenames are numbered with.
	canon := "tmdb"
	if tvdbSeries != nil && (strings.HasPrefix(lib.SourceOrdering, "tvdb") || tmdbSeries == nil) {
		canon = "tvdb"
	}
	if canon == "tmdb" && strings.HasPrefix(lib.SourceOrdering, "tvdb") {
		log.Warn("series not found on TVDB; reading its file names using TMDB numbering")
	}

	// Series details follow the library provider: TMDB, unless the library selects TheTVDB (or the show is not on
	// TMDB at all). Gaps are left as they are rather than filled from the other provider.
	primary := tmdbSeries
	if (lib.DetailsProvider == "tvdb" && tvdbSeries != nil) || primary == nil {
		primary = tvdbSeries
	}
	it := *series
	it.Title, it.OriginalTitle, it.Overview = primary.Title, primary.OriginalTitle, primary.Overview
	it.ReleaseDate, it.Year = primary.FirstAired, primary.Year
	it.PosterPath, it.BackdropPath = primary.PosterPath, primary.BackdropPath
	it.IMDBID = primary.IMDBID
	it.TVDBID, it.TMDBID = tvdbID, tmdbID
	if tvdbSeries == nil && !essential {
		it.TVDBID = 0
	}
	if tmdbSeries == nil && !essential {
		it.TMDBID = 0
	}
	applyDetails(&it, primary.Details)
	it.MetadataState = "matched"
	currentWork(ctx).Update("Saving series details", "Saving metadata and artwork references")
	if err := s.store.UpdateMetadata(ctx, &it); err != nil {
		return err
	}
	if err := s.saveDetails(ctx, it.ID, primary.Details); err != nil {
		return err
	}
	if primary == tmdbSeries {
		if err := s.store.SetSeasonPosters(ctx, it.ID, tmdbSeries.SeasonPosters); err != nil {
			return err
		}
	}

	// Canonical episodes, in first-seen order.
	canonEps := map[int64]*metadata.Episode{}
	var canonOrder []int64
	otherEps := map[int64]*metadata.Episode{}
	for _, o := range orderings {
		for _, e := range o.Entries {
			if o.Provider() == canon {
				if canonEps[e.Episode.ID] == nil {
					canonEps[e.Episode.ID] = e.Episode
					canonOrder = append(canonOrder, e.Episode.ID)
				}
			} else if otherEps[e.Episode.ID] == nil {
				otherEps[e.Episode.ID] = e.Episode
			}
		}
	}

	canonIDs := airedEpisodeIDs(orderings, canon)
	otherIDs := airedEpisodeIDs(orderings, otherProvider(canon))
	srcSource := pickSource(lib.SourceOrdering, func(src string) bool {
		for _, o := range orderings {
			if o.Source == src {
				return true
			}
		}
		return false
	})
	sourceIDs := map[int64]bool{}
	for _, o := range orderings {
		if o.Source == srcSource && o.Provider() == canon {
			for _, e := range o.Entries {
				sourceIDs[e.Episode.ID] = true
			}
		}
	}
	previousIdentities, err := s.store.EpisodeIdentities(ctx, series.ID)
	if err != nil {
		return err
	}

	if !deep {
		if deep, err = s.store.DisplaysProvider(ctx, series.ID, otherProvider(canon)); err != nil {
			return err
		}
	}
	currentWork(ctx).Update("Mapping episode orders", "Preserving episode identity across providers")
	otherToCanon, err := s.mapEpisodes(ctx, series.ID, canon, tmdbID, canonEps, otherEps, canonIDs, otherIDs, sourceIDs, previousIdentities, deep)
	if err != nil {
		return err
	}
	if len(otherEps) > 0 {
		log.Info("mapped episodes between providers", "canonical", canon,
			"mapped", len(otherToCanon), "of", len(otherEps), "deep", deep)
	}
	// For a provider switch, adopt the previous key that actually owns files
	// before any other placement that also maps to this episode.
	previousKeyFiles := make(map[string]bool, len(previousIdentities))
	for _, identity := range previousIdentities {
		previousKeyFiles[identity.MatchKey] = identity.OwnsFiles
	}
	canonToOther := map[int64]int64{}
	for o, c := range otherToCanon {
		prev := canonToOther[c]
		ownsFiles := previousKeyFiles[episodeKey(series.ID, otherProvider(canon), o)]
		prevOwnsFiles := previousKeyFiles[episodeKey(series.ID, otherProvider(canon), prev)]
		if prev == 0 || ownsFiles && !prevOwnsFiles || ownsFiles == prevOwnsFiles && o < prev {
			canonToOther[c] = o
		}
	}

	crossIDs := episodeCrossReferences(otherToCanon, canonIDs, otherIDs)

	// Positions that file-only episodes may have been created at, so they can be adopted (keeping
	// their id and watch history) now that the provider knows them.
	sourcePos := map[int64]string{}
	for _, o := range orderings {
		if o.Source == srcSource || o.Source == "tvdb_absolute" {
			for _, e := range o.Entries {
				if _, ok := sourcePos[e.Episode.ID]; ok {
					continue
				}
				if o.Source == "tvdb_absolute" {
					sourcePos[e.Episode.ID] = fileEpisodeKey(series.ID, true, 0, e.Number)
				} else {
					sourcePos[e.Episode.ID] = fileEpisodeKey(series.ID, false, e.Season, e.Number)
				}
			}
		}
	}

	priorPositions, err := s.priorSourceEpisodes(ctx, series.ID, srcSource)
	if err != nil {
		return err
	}
	currentKeys := make(map[string]bool, len(canonEps))
	for cid := range canonEps {
		currentKeys[episodeKey(series.ID, canon, cid)] = true
	}

	// Report the seasons as positioned by the selected file order. A single
	// canonical episode can appear more than once in an order.
	seasonFor := map[int64]int{}
	seasonRemaining := map[int]int{}
	for _, o := range orderings {
		if o.Source != srcSource {
			continue
		}
		for _, entry := range o.Entries {
			id := entry.Episode.ID
			if o.Provider() != canon {
				id = otherToCanon[id]
			}
			if _, seen := seasonFor[id]; id != 0 && !seen {
				seasonFor[id] = entry.Season
				seasonRemaining[entry.Season]++
			}
		}
	}
	itemFor := map[int64]string{}
	refreshed, _ := ctx.Value(refreshedEpisodesKey{}).(map[string]bool)
	early, _ := ctx.Value(episodeMetadataRetryKey{}).(map[string]store.EpisodeMetadataIssues)
	currentWork(ctx).Update("Saving episodes", "Saving provider episode metadata")
	currentWork(ctx).Progress(0, len(canonOrder))
	lastSeason := -1
	for index, cid := range canonOrder {
		season, placed := seasonFor[cid]
		if placed && season != lastSeason {
			work.MetadataSeasons(srcSource, []int{season})
			lastSeason = season
		} else if !placed && lastSeason != -1 {
			work.MetadataSeasons(srcSource, nil)
			lastSeason = -1
		}
		e := canonEps[cid]
		key := episodeKey(series.ID, canon, cid)
		if fk, ok := sourcePos[cid]; ok {
			if err := s.adoptEpisode(ctx, lib.ID, fk, key); err != nil {
				return err
			}
		}
		// A file-order provider switch reuses the previous item and its watch history.
		if o := canonToOther[cid]; o != 0 {
			if err := s.adoptEpisode(ctx, lib.ID, episodeKey(series.ID, otherProvider(canon), o), key); err != nil {
				return err
			}
		}
		if position, ok := sourcePos[cid]; ok {
			if err := s.adoptReplacedEpisode(ctx, lib.ID, key, priorPositions[position], previousIdentities, currentKeys); err != nil {
				return err
			}
		}

		itemID, _, err := s.store.EnsureItem(ctx, &store.Item{
			LibraryID: lib.ID, Kind: "episode", ParentID: series.ID, Title: e.Title,
		}, key)
		if err != nil {
			return err
		}
		ep := store.Item{ID: itemID, Title: e.Title, Overview: e.Overview, ReleaseDate: e.AirDate,
			Year: yearFromDate(e.AirDate), RuntimeMin: e.RuntimeMin, PosterPath: e.Still, MetadataState: "matched"}
		primaryID := canonIDs.primary(cid)
		aliases := assignEpisodeIDs(&ep, canon, primaryID, crossIDs[primaryID], canonIDs, otherIDs)
		var issues store.EpisodeMetadataIssues
		if e.PlaceholderTitle || metadata.EpisodeTitlePlaceholder(e.Title) {
			issues |= store.EpisodePlaceholderTitle
		}
		if e.TitleFallback {
			issues |= store.EpisodeTitleFallback
		}
		if e.OverviewFallback {
			issues |= store.EpisodeOverviewFallback
		}
		if err := s.store.UpdateEpisodeMetadata(ctx, &ep, issues, early[itemID], aliases); err != nil {
			return err
		}
		// Episode information, including credits, follows the file-numbering provider.
		if err := s.store.SetItemDetails(ctx, itemID, nil, storedCredits(e.People)); err != nil {
			return err
		}

		itemFor[cid] = itemID
		if refreshed != nil {
			refreshed[itemID] = true
		}
		if placed {
			seasonRemaining[season]--
			if seasonRemaining[season] == 0 {
				work.MetadataSeasonFinished(srcSource, season)
			}
		}
		work.Progress(index+1, len(canonOrder))
	}
	work.MetadataSeasons(srcSource, nil)

	// Resolve TVDB aired placement hints to stable identities, not display numbers.
	// Partial/essential fetches without aired data retain the previous hint set.
	for _, o := range orderings {
		if o.Source != "tvdb_aired" {
			continue
		}
		stable := func(providerID int64) string {
			if canon == "tvdb" {
				return itemFor[providerID]
			}
			return itemFor[otherToCanon[providerID]]
		}
		before := specialPlacements(o, stable)
		if err := s.store.ReplaceSpecialPlacements(ctx, series.ID, before); err != nil {
			return err
		}
	}

	currentWork(ctx).Update("Saving episode orders", "Preserving provider and custom episode orders")
	keep := map[int64]bool{}
	for _, o := range orderings {
		var entries []store.OrderingEntry
		unmapped := 0
		for _, e := range o.Entries {
			cid := e.Episode.ID
			if o.Provider() != canon {
				c, ok := otherToCanon[cid]
				if !ok {
					unmapped++
					continue
				}
				cid = c
			}
			entries = append(entries, store.OrderingEntry{EpisodeID: itemFor[cid], Season: e.Season, Episode: e.Number})
		}
		oid, err := s.store.UpsertOrdering(ctx, series.ID, o.Source, o.SourceRef, o.Name, o.Description)
		if err != nil {
			return err
		}
		if err := s.store.ReplaceOrdering(ctx, oid, o.Seasons, o.SeasonOverviews, entries); err != nil {
			return err
		}
		keep[oid] = true
		if unmapped > 0 {
			log.Info("episodes in ordering without a matching episode", "ordering", o.Name, "count", unmapped)
		}
	}

	// Drop orderings a provider no longer offers, and the file-name fallback ordering.
	existing, err := s.store.ListOrderings(ctx, series.ID)
	if err != nil {
		return err
	}
	keptEdited := 0
	for _, o := range existing {
		if keep[o.ID] || o.Source == "custom" {
			continue
		}
		stale := o.Source == "file" || !essential && ((strings.HasPrefix(o.Source, "tvdb") && tvdbSeries != nil) ||
			(strings.HasPrefix(o.Source, "tmdb") && tmdbSeries != nil))
		if stale {
			if removed, err := s.store.DeleteUneditedOrdering(ctx, o.ID); err != nil {
				return err
			} else if !removed {
				keptEdited++
			}
		}
	}

	if keptEdited > 0 {
		log.Warn("keeping edited orderings omitted by provider", "count", keptEdited)
	}

	if series.MetadataState != "matched" {
		s.update(lib.ID, func(st *Status) { st.Matched++ })
	}
	log.Info("series synced", "episodes", len(canonEps), "orderings", len(orderings))
	if essential {
		return nil
	} // Remain unsynced until the alternate-order pass succeeds.
	return s.store.MarkSynced(ctx, series.ID)
}

// mapEpisodes maps the non-canonical provider's episodes onto canonical ones: ids remembered from
// earlier syncs, then same air date and title. With deep set it continues with TMDB's record of
// TVDB ids (an API call per episode), then a unique title, then a unique air date. Several
// episodes may map to one (a two-part pilot shown as one episode).
func (s *Scanner) mapEpisodes(ctx context.Context, seriesID, canon string, tmdbSeriesID int64,
	canonEps, otherEps map[int64]*metadata.Episode, canonIDs, otherIDs episodeOrderIDs,
	sourceIDs map[int64]bool, previous map[string]store.EpisodeIdentity, deep bool) (map[int64]int64, error) {
	out := map[int64]int64{}
	if len(otherEps) == 0 {
		return out, nil
	}

	kids, err := s.store.Children(ctx, seriesID)
	if err != nil {
		return nil, err
	}

	// Cached metadata IDs may now describe the aired record while match keys
	// still describe the episode that owns the file in the source order.
	prefer := func(id, old int64) bool {
		if old == 0 {
			return true
		}
		if sourceIDs[id] != sourceIDs[old] {
			return sourceIDs[id]
		}
		return id < old
	}
	for _, k := range kids {
		c, o := k.TVDBID, k.TMDBID
		if canon == "tmdb" {
			c, o = k.TMDBID, k.TVDBID
		}
		key := previous[k.ID].MatchKey
		if raw, ok := strings.CutPrefix(key, "ep:"+seriesID+":"+canon+":"); ok {
			c, _ = strconv.ParseInt(raw, 10, 64)
		} else if raw, ok := strings.CutPrefix(key, "ep:"+seriesID+":"+otherProvider(canon)+":"); ok {
			o, _ = strconv.ParseInt(raw, 10, 64)
			standard := canonIDs.primary(c)
			if prefer(standard, c) {
				c = standard
			}
			for _, alias := range canonIDs.aliases[standard] {
				if prefer(alias, c) {
					c = alias
				}
			}
		} else {
			continue
		}
		if c != 0 && o != 0 && canonEps[c] != nil && otherEps[o] != nil && prefer(c, out[o]) {
			out[o] = c
		}
	}

	// Fill missing placements from an already mapped ID only if every known
	// member of the verified alias group points to the same catalog episode.
	mappedGroups := map[int64]int64{}
	for o, c := range out {
		group := otherIDs.primary(o)
		if prev, ok := mappedGroups[group]; ok && prev != c {
			c = 0
		}
		mappedGroups[group] = c
	}

	type dateTitle struct{ date, title string }
	byDT := map[dateTitle][]int64{}
	byTitle := map[string][]int64{}
	byDate := map[string][]int64{}
	for id, e := range canonEps {
		t := metadata.Normalize(e.Title)
		if e.AirDate != "" && t != "" {
			byDT[dateTitle{e.AirDate, t}] = append(byDT[dateTitle{e.AirDate, t}], id)
		}
		if t != "" {
			byTitle[t] = append(byTitle[t], id)
		}
		if e.AirDate != "" {
			byDate[e.AirDate] = append(byDate[e.AirDate], id)
		}
	}
	unresolved := func() []int64 {
		var ids []int64
		for id := range otherEps {
			if _, ok := out[id]; !ok {
				ids = append(ids, id)
			}
		}
		sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
		return ids
	}

	for _, oid := range unresolved() {
		e := otherEps[oid]
		candidates := byDT[dateTitle{e.AirDate, metadata.Normalize(e.Title)}]
		var chosen int64
		for _, c := range candidates {
			if chosen != 0 && canonIDs.primary(c) != canonIDs.primary(chosen) {
				chosen = 0
				break
			}
			if prefer(c, chosen) {
				chosen = c
			}
		}
		if len(candidates) == 0 {
			chosen = mappedGroups[otherIDs.primary(oid)]
		}
		if chosen != 0 {
			out[oid] = chosen
		}
	}

	if !deep {
		return out, nil
	}

	if s.tmdb.Configured() && tmdbSeriesID != 0 && len(unresolved()) > 0 {
		if canon == "tvdb" {
			for _, oid := range unresolved() {
				e := otherEps[oid]
				tv, err := s.tmdb.EpisodeTVDBID(ctx, tmdbSeriesID, e.AiredSeason, e.AiredNumber)
				if err != nil {
					if ctx.Err() != nil {
						return nil, ctx.Err()
					}
					s.log.Warn("tmdb episode lookup failed", "err", err)
					break
				}
				if tv != 0 && canonEps[tv] != nil {
					out[oid] = tv
				}
			}
		} else {
			// Canonical episodes are TMDB's: learn their TVDB ids until every TVDB episode is placed.
			taken := map[int64]bool{}
			for _, c := range out {
				taken[c] = true
			}
			ids := make([]int64, 0, len(canonEps))
			for id := range canonEps {
				ids = append(ids, id)
			}
			sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
			for _, cid := range ids {
				if len(unresolved()) == 0 {
					break
				}
				if taken[cid] {
					continue
				}
				e := canonEps[cid]
				tv, err := s.tmdb.EpisodeTVDBID(ctx, tmdbSeriesID, e.AiredSeason, e.AiredNumber)
				if err != nil {
					if ctx.Err() != nil {
						return nil, ctx.Err()
					}
					s.log.Warn("tmdb episode lookup failed", "err", err)
					break
				}
				if _, done := out[tv]; tv != 0 && otherEps[tv] != nil && !done {
					out[tv] = cid
				}
			}
		}
	}

	for _, oid := range unresolved() {
		if c := byTitle[metadata.Normalize(otherEps[oid].Title)]; len(c) == 1 {
			out[oid] = c[0]
		}
	}
	for _, oid := range unresolved() {
		if c := byDate[otherEps[oid].AirDate]; otherEps[oid].AirDate != "" && len(c) == 1 {
			out[oid] = c[0]
		}
	}
	return out, nil
}

// forSeries is the library as one show sees it: with the show's own episode numbering, if it has one.
func forSeries(lib *store.Library, series *store.Item) *store.Library {
	if series == nil || series.SourceOrdering == "" || series.SourceOrdering == lib.SourceOrdering {
		return lib
	}
	l := *lib
	l.SourceOrdering = series.SourceOrdering
	return &l
}

func otherProvider(p string) string {
	if p == "tvdb" {
		return "tmdb"
	}
	return "tvdb"
}

// adoptEpisode re-keys an episode to its provider key (keeping its id, and so its watch history),
// unless an item with that key already exists: a file-only episode (created before metadata knew
// about it), or one keyed by the provider the show used to be numbered by.
func (s *Scanner) adoptEpisode(ctx context.Context, libraryID int64, fileKey, providerKey string) error {
	fileItem, err := s.store.GetItemByKey(ctx, libraryID, fileKey)
	if err != nil || fileItem == nil {
		return err
	}
	existing, err := s.store.GetItemByKey(ctx, libraryID, providerKey)
	if err != nil || existing != nil {
		return err
	}
	return s.store.RekeyItem(ctx, fileItem.ID, providerKey)
}

// linkEpisodeFiles attaches files to episodes using the series' source ordering (how its files are
// numbered). Files naming episodes the ordering doesn't contain are counted as unknown; when
// createMissing is set they get file-only episodes so they're still visible and playable.
func (s *Scanner) linkEpisodeFiles(ctx context.Context, lib *store.Library, seriesID string, files []episodeFile,
	createMissing bool) (unknown int, err error) {
	series, err := s.store.GetItem(ctx, seriesID)
	if err != nil {
		return 0, err
	}
	if currentWork(ctx) == nil {
		var finish func()
		ctx, finish = s.working(ctx, lib.ID, "Checking episode links", activityTitle(series.Title, series.Year), "Using saved episode metadata")
		defer finish()
	}
	currentWork(ctx).Update("Checking episode links", "Using saved episode metadata")
	currentWork(ctx).Progress(0, len(files))
	lib = forSeries(lib, series)
	ctx = metadata.WithRegion(metadata.WithLanguage(ctx, lib.MetadataLanguage), lib.RatingRegion)
	orderings, err := s.store.ListOrderings(ctx, seriesID)
	if err != nil {
		return 0, err
	}
	bySource := map[string]int64{}
	for _, o := range orderings {
		if o.SourceRef == "" {
			bySource[o.Source] = o.ID
		}
	}
	srcID := bySource[pickSource(lib.SourceOrdering, func(src string) bool { return bySource[src] != 0 })]
	if srcID == 0 {
		if srcID, err = s.store.UpsertOrdering(ctx, seriesID, "file", "", "File Order", "From file names"); err != nil {
			return 0, err
		}
	}

	entries, err := s.store.OrderingEntries(ctx, srcID)
	if err != nil {
		return 0, err
	}
	type pos struct{ season, episode int }
	at := map[pos][]string{}
	for _, e := range entries {
		at[pos{e.Season, e.Episode}] = append(at[pos{e.Season, e.Episode}], e.EpisodeID)
	}

	// Absolute numbers: TVDB's absolute order if the series has one, otherwise count through the
	// source ordering's regular seasons.
	absolute := map[int][]string{}
	if absID := bySource["tvdb_absolute"]; absID != 0 {
		absEntries, err := s.store.OrderingEntries(ctx, absID)
		if err != nil {
			return 0, err
		}
		for _, e := range absEntries {
			absolute[e.Episode] = append(absolute[e.Episode], e.EpisodeID)
		}
	} else {
		n, seen := 0, map[string]bool{}
		for _, e := range entries { // already sorted by season, episode
			if e.Season > 0 && !seen[e.EpisodeID] {
				seen[e.EpisodeID] = true
				n++
				absolute[n] = []string{e.EpisodeID}
			}
		}
	}

	fileIDs := make([]int64, 0, len(files))
	for _, file := range files {
		fileIDs = append(fileIDs, file.fileID)
	}
	links, err := s.store.FileLinks(ctx, fileIDs)
	if err != nil {
		return 0, err
	}
	var byDate map[string][]string
	images := map[string]func(...string) string{}
	for index, f := range files {
		currentWork(ctx).Update("Checking episode links", "Using saved episode metadata")
		currentWork(ctx).Progress(index, len(files))
		if series.MatchSuppressed && len(links[f.fileID]) > 0 {
			// An explicit reset never reassigns an already-linked file, especially when an
			// old multi-episode/date mapping cannot be reconstructed without a provider.
			continue
		}
		var ids []string
		missing := false
		switch {
		case f.ep.AirDate != "" && series.MatchSuppressed:
			// Keep stable existing identities; new date-named files become visible unplaced
			// entries without asking providers to interpret their dates.
			for _, link := range links[f.fileID] {
				ids = append(ids, link.ItemID)
			}
			if len(ids) == 0 {
				id, _, e := s.store.EnsureItem(ctx, &store.Item{LibraryID: lib.ID, Kind: "episode", ParentID: seriesID, Title: f.ep.AirDate}, "ep:"+seriesID+":file:date"+f.ep.AirDate)
				if e != nil {
					return 0, e
				}
				if e = s.store.SetMetadataState(ctx, id, "unmatched"); e != nil {
					return 0, e
				}
				ids = []string{id}
			}
		case f.ep.AirDate != "":
			if byDate == nil {
				byDate = map[string][]string{}
				kids, err := s.store.Children(ctx, seriesID)
				if err != nil {
					return 0, err
				}
				for _, k := range kids {
					if k.ReleaseDate != "" {
						byDate[k.ReleaseDate] = append(byDate[k.ReleaseDate], k.ID)
					}
				}
			}
			if c := byDate[f.ep.AirDate]; len(c) > 0 {
				ids = c[:1]
			} else {
				missing = true
			}
		default:
			for _, n := range f.ep.Episodes {
				var c []string
				if f.ep.Absolute {
					c = absolute[n]
				} else {
					c = at[pos{f.ep.Season, n}]
				}
				if len(c) > 0 {
					ids = append(ids, c...)
					continue
				}
				missing = true
				if createMissing {
					id, err := s.fileOnlyEpisode(ctx, lib.ID, seriesID, srcID, f.ep.Absolute, f.ep.Season, n)
					if err != nil {
						return 0, err
					}
					ids = append(ids, id)
				}
			}
		}
		if missing {
			unknown++
		}
		if !sameEpisodeLinks(links[f.fileID], dedupe(ids)) {
			currentWork(ctx).Update("Linking episodes", filepath.Base(f.path))
			currentWork(ctx).Progress(index, len(files))
			if err := s.store.SetFileItems(ctx, f.fileID, dedupe(ids), 0); err != nil {
				return 0, err
			}
		}
		// A "<file>-thumb.jpg" beside the episode is its still.
		dir := filepath.Dir(f.path)
		image := images[dir]
		if image == nil {
			image = imageFinder(dir)
			images[dir] = image
		}
		stem := strings.TrimSuffix(filepath.Base(f.path), filepath.Ext(f.path))
		thumb := image(stem+"-thumb", stem)
		for _, id := range dedupe(ids) {
			if series.MatchSuppressed {
				continue
			}
			if err := s.store.SetLocalArt(ctx, id, thumb, "", ""); err != nil {
				return 0, err
			}
		}
	}
	currentWork(ctx).Progress(len(files), len(files))
	return unknown, nil
}

// fileOnlyEpisode returns an episode known only from its file name, creating it if needed, and
// places it in the source ordering at the position the file name gives.
func (s *Scanner) fileOnlyEpisode(ctx context.Context, libraryID int64, seriesID string, orderingID int64,
	absolute bool, season, number int) (string, error) {
	if absolute {
		season = 1
	}
	key := fileEpisodeKey(seriesID, absolute, season, number)
	id, created, err := s.store.EnsureItem(ctx, &store.Item{
		LibraryID: libraryID, Kind: "episode", ParentID: seriesID, Title: "Episode " + strconv.Itoa(number),
	}, key)
	if err != nil {
		return "", err
	}
	if created {
		if err := s.store.SetMetadataState(ctx, id, "unmatched"); err != nil {
			return "", err
		}
	}
	return id, s.store.AddEntry(ctx, orderingID, id, season, number)
}

// pickSource chooses the ordering files are numbered in: the library's setting if the series has
// it, otherwise the closest available fallback.
func pickSource(preferred string, has func(string) bool) string {
	for _, src := range []string{preferred, "tvdb_aired", "tmdb_aired", "file"} {
		if has(src) {
			return src
		}
	}
	return ""
}

func seriesMatchKey(n MovieName) string {
	switch {
	case n.TVDBID != 0:
		return "series:tvdb:" + strconv.FormatInt(n.TVDBID, 10)
	case n.TMDBID != 0:
		return "series:tmdb:" + strconv.FormatInt(n.TMDBID, 10)
	case n.IMDBID != "":
		return "series:imdb:" + n.IMDBID
	}
	return "series:title:" + metadata.Normalize(n.Title) + ":" + strconv.Itoa(n.Year)
}

func episodeKey(seriesID, provider string, id int64) string {
	return "ep:" + seriesID + ":" + provider + ":" + strconv.FormatInt(id, 10)
}

func fileEpisodeKey(seriesID string, absolute bool, season, number int) string {
	if absolute {
		return fmt.Sprintf("ep:%s:file:a%d", seriesID, number)
	}
	return fmt.Sprintf("ep:%s:file:s%de%d", seriesID, season, number)
}

func yearFromDate(date string) int {
	if len(date) < 4 {
		return 0
	}
	y, _ := strconv.Atoi(date[:4])
	return y
}

func dedupe(ids []string) []string {
	seen := map[string]bool{}
	out := ids[:0:0]
	for _, id := range ids {
		if !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	return out
}

// Inputs are fresh snapshots; set comparison preserves multi-episode and multipart correctness.
func sameEpisodeLinks(existing []store.FileLink, desired []string) bool {
	if len(existing) != len(desired) {
		return false
	}
	want := map[string]bool{}
	for _, id := range desired {
		want[id] = true
	}
	for _, link := range existing {
		if link.Part != 0 || !want[link.ItemID] {
			return false
		}
	}
	return true
}
