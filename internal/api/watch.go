package api

import (
	"ams/internal/events"
	"ams/internal/notify"
	"cmp"
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"time"

	"ams/internal/store"
)

// fillUserData adds the current profile's watch state to items: progress and watched for movies
// and episodes, unwatched episode counts for series.
func (s *Server) fillUserData(r *http.Request, items []*itemDTO) error {
	return s.itemData(r).fill(items)
}

func ptrs(items []itemDTO) []*itemDTO {
	out := make([]*itemDTO, len(items))
	for i := range items {
		out[i] = &items[i]
	}
	return out
}

// reportProgress: PUT /api/items/{id}/progress {"position_ms", "duration_ms"} from the player, every
// few seconds and on pause or close.
func (s *Server) reportProgress(w http.ResponseWriter, r *http.Request) {
	it, ok := s.itemFromPath(w, r)
	if !ok {
		return
	}
	if it.Kind != "movie" && it.Kind != "episode" {
		writeError(w, http.StatusBadRequest, "only movies and episodes are played")
		return
	}
	var body struct {
		PositionMS int64 `json:"position_ms"`
		DurationMS int64 `json:"duration_ms"`
		// playing (the default), paused, or stopped when the player closes.
		State string `json:"state"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.PositionMS < 0 || body.DurationMS < 0 {
		writeError(w, http.StatusBadRequest, `send {"position_ms": ..., "duration_ms": ...}`)
		return
	}
	if body.DurationMS == 0 {
		// Fall back to what the file says.
		if files, err := s.store.ItemFiles(r.Context(), it.ID); err == nil && len(files) > 0 {
			body.DurationMS = files[0].DurationMS
		}
	}
	prefs, err := s.loadPrefs(r)
	if err != nil {
		s.fail(w, err)
		return
	}
	requestStage(r, "saving playback progress", it.LibraryID)
	d, shown, err := s.store.ReportProgressAt(r.Context(), currentUserID(r), it.ID, body.PositionMS, body.DurationMS, prefs.WatchedPercent)
	if err != nil {
		s.fail(w, err)
		return
	}
	// The profile's other screens refresh only when this report changes what they show, or the
	// player closed (its final resume point). Players report every 10 seconds; a hint for each
	// made every open Home reload all its rows that often while anything played.
	if s.events != nil && (shown || body.State == "stopped") {
		s.events.Publish(events.Event{Topic: "profile", UserID: currentUserID(r)})
	}
	if d.Played && it.Kind == "movie" {
		// Watched: off the watchlist, as in Plex.
		requestStage(r, "saving watchlist", it.LibraryID)
		if err := s.store.SetWatchlist(r.Context(), currentUserID(r), it.ID, false); err != nil {
			s.log.Warn("taking a watched movie off the watchlist failed", "err", err)
		}
	}
	// The progress is saved either way, but a player the admin stopped is told to close.
	why, play := s.playing.progressAt(r, it.ID, body.PositionMS, body.DurationMS, body.State, prefs.WatchedPercent)
	if play != nil {
		s.recordPlay(r.Context(), it, play)
	}
	if why != "" {
		writeJSON(w, http.StatusConflict, map[string]string{"error": why, "needs": "stopped"})
		return
	}
	writeJSON(w, http.StatusOK, d)
}

// recordPlay adds a viewing to watch history, or updates it. Failures are only logged: they
// mustn't interrupt playback.
func (s *Server) recordPlay(ctx context.Context, it *store.Item, u *playUpdate) {
	if u.justCompleted || u.add {
		profile := "Someone"
		if user, err := s.store.GetUser(ctx, u.userID); err == nil && user != nil {
			profile = user.Name
		}
		if u.add {
			s.notify.Playback(ctx, notify.PlaybackStart, profile, it)
		}
		if u.justCompleted {
			s.notify.Playback(ctx, notify.PlaybackDone, profile, it)
		}
	}
	p := store.Play{ID: u.historyID, UserID: u.userID, ItemID: it.ID, Kind: it.Kind, LibraryID: it.LibraryID, Title: it.Title,
		StartedAt: u.started.Unix(), EndedAt: time.Now().Unix(), WatchedMS: u.watchedMS, PositionMS: u.positionMS,
		DurationMS: u.durationMS, Completed: u.completed, Device: u.device, Method: u.method}
	if !u.add {
		if err := s.store.UpdatePlay(ctx, p); err != nil {
			s.log.Warn("updating watch history failed", "item", it.Title, "err", err)
		}
		return
	}
	if it.Kind == "episode" {
		p.SeriesID = it.ParentID
		if series, err := s.store.GetItem(ctx, it.ParentID); err == nil && series != nil {
			p.SeriesTitle = series.Title
		}
	}
	id, err := s.store.AddPlay(ctx, p)
	if err != nil {
		s.log.Warn("adding to watch history failed", "item", it.Title, "err", err)
	}
	s.playing.played(u.key, id)
}

// setPlayed: PUT /api/items/{id}/played {"played": true} marks a movie or episode watched or
// unwatched for the current profile. For a series it applies to all its episodes, or with
// "season_number" to one season of the profile's episode order.
func (s *Server) setPlayed(w http.ResponseWriter, r *http.Request) {
	it, ok := s.itemFromPath(w, r)
	if !ok {
		return
	}
	var body struct {
		Played *bool `json:"played"`
		Season *int  `json:"season_number"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Played == nil {
		writeError(w, http.StatusBadRequest, `send {"played": true or false}`)
		return
	}
	ids := []string{it.ID}
	if it.Kind == "series" {
		var err error
		if ids, err = s.seriesEpisodeIDs(r, it, body.Season); err != nil {
			s.fail(w, err)
			return
		}
	}
	requestStage(r, "saving watched state", it.LibraryID)
	if err := s.store.SetPlayed(r.Context(), currentUserID(r), ids, *body.Played); err != nil {
		s.fail(w, err)
		return
	}
	if *body.Played && it.Kind == "movie" {
		if err := s.store.SetWatchlist(r.Context(), currentUserID(r), it.ID, false); err != nil {
			s.fail(w, err)
			return
		}
	}
	w.WriteHeader(http.StatusNoContent)
}

// seriesEpisodeIDs returns a series' episodes on disk: all of them, or one season of the
// show's display ordering.
func (s *Server) seriesEpisodeIDs(r *http.Request, series *store.Item, season *int) ([]string, error) {
	ctx := r.Context()
	available, err := s.store.AvailableChildren(ctx, series.ID)
	if err != nil {
		return nil, err
	}
	var ids []string
	if season == nil {
		for id := range available {
			ids = append(ids, id)
		}
		return ids, nil
	}
	lib, err := s.store.GetLibrary(ctx, series.LibraryID)
	if err != nil {
		return nil, err
	}
	oid, err := s.store.DisplayOrdering(ctx, series.ID, cmp.Or(series.SourceOrdering, lib.SourceOrdering))
	if err != nil || oid == 0 {
		return nil, err
	}
	entries, err := s.store.DisplayEntries(ctx, oid)
	if err != nil {
		return nil, err
	}
	for _, e := range entries {
		if e.GroupSeason == *season && available[e.EpisodeID] {
			ids = append(ids, e.EpisodeID)
		}
	}
	return ids, nil
}

// episodeDTO describes an episode on its own (e.g. in Continue Watching): with its series' title
// and its place in the profile's episode order.
func (s *Server) episodeDTO(ep store.Item, series *store.Item, positions map[string][2]int) itemDTO {
	d := toDTO(ep)
	if series != nil {
		d.SeriesTitle = series.Title
		// The series' backdrop, for an episode with no still of its own or whose still would be a
		// spoiler.
		seriesImages := toDTO(*series).Images
		if b := seriesImages["backdrop"]; b != "" {
			d.Images["series_backdrop"] = b
		}
		if l := seriesImages["logo"]; l != "" {
			d.Images["series_logo"] = l
		}
		d.Images["series_primary"] = cmp.Or(seriesImages["primary"], "/api/items/"+series.ID+"/images/primary")
	}
	if p, ok := positions[ep.ID]; ok {
		season, number := p[0], p[1]
		d.SeasonNumber, d.EpisodeNumber = &season, &number
	}
	return d
}

// orderPositions returns where each episode of a series sits in its episode order (its first
// position), and the entries in order.
func (s *Server) orderPositions(ctx context.Context, series *store.Item) (map[string][2]int, []store.OrderingEntry, error) {
	lib, err := s.store.GetLibrary(ctx, series.LibraryID)
	if err != nil || lib == nil {
		return nil, nil, err
	}
	oid, err := s.store.DisplayOrdering(ctx, series.ID, cmp.Or(series.SourceOrdering, lib.SourceOrdering))
	if err != nil || oid == 0 {
		return map[string][2]int{}, nil, err
	}
	entries, err := s.store.DisplayEntries(ctx, oid)
	if err != nil {
		return nil, nil, err
	}
	return entryPositions(entries), entries, nil
}

func entryPositions(entries []store.OrderingEntry) map[string][2]int {
	pos := map[string][2]int{}
	for _, e := range entries {
		if _, ok := pos[e.EpisodeID]; !ok {
			pos[e.EpisodeID] = [2]int{e.Season, e.Episode}
		}
	}
	return pos
}

// homeEntry is a movie or episode on the home page, with when the profile was last watching it
// (or, for an episode up next, the show).
type homeEntry struct {
	item store.Item
	at   int64
}

// continueWatching: GET /api/home/continue lists what the profile is part-way through, most
// recent first. With ?with_up_next=1 it also has the next episode of each show they're watching,
// one entry per show.
func (s *Server) continueWatching(w http.ResponseWriter, r *http.Request) {
	contexts := s.episodeContexts(r.Context())
	entries, err := s.inProgress(r, access(r))
	if err != nil {
		s.fail(w, err)
		return
	}
	if r.URL.Query().Get("with_up_next") == "1" {
		next, err := s.upNextWithContexts(r, access(r), contexts)
		if err != nil {
			s.fail(w, err)
			return
		}
		entries = mergeHome(entries, next, 30)
	}
	s.writeHome(w, r, entries, contexts)
}

// nextUp: GET /api/home/next-up lists, for each show the profile has been watching, the next
// episode in their episode order that's on disk and not watched yet (skipping specials and
// anything already in Continue Watching).
func (s *Server) nextUp(w http.ResponseWriter, r *http.Request) {
	contexts := s.episodeContexts(r.Context())
	entries, err := s.upNextWithContexts(r, access(r), contexts)
	if err != nil {
		s.fail(w, err)
		return
	}
	s.writeHome(w, r, entries, contexts)
}

// mergeHome puts part-watched items and up-next episodes together, most recent first, keeping
// only the most recent entry for each show.
func mergeHome(inProgress, upNext []homeEntry, limit int) []homeEntry {
	all := append(slices.Clone(inProgress), upNext...)
	slices.SortStableFunc(all, func(a, b homeEntry) int { return cmp.Compare(b.at, a.at) })
	out := []homeEntry{}
	shows := map[string]bool{}
	for _, e := range all {
		if e.item.Kind == "episode" {
			if shows[e.item.ParentID] {
				continue
			}
			shows[e.item.ParentID] = true
		}
		out = append(out, e)
		if len(out) == limit {
			break
		}
	}
	return out
}

// writeHome sends home entries with their episode numbers (in the series' order) and watch state.
func (s *Server) writeHome(w http.ResponseWriter, r *http.Request, entries []homeEntry, contexts *episodeContexts) {
	out, err := s.homeDTOsWithContexts(r, entries, contexts)
	if err != nil {
		s.fail(w, err)
		return
	}
	s.warmVisibleArtwork(r, out, contexts)
	writeJSON(w, http.StatusOK, out)
}

// homeDTOs describes home entries: episodes with their series and their numbers in its order,
// all with the profile's watch state.
func (s *Server) homeDTOs(r *http.Request, entries []homeEntry) ([]itemDTO, error) {
	return s.homeDTOsWithContexts(r, entries, s.episodeContexts(r.Context()))
}

func (s *Server) homeDTOsWithContexts(r *http.Request, entries []homeEntry, contexts *episodeContexts) ([]itemDTO, error) {
	var parents []string
	for _, entry := range entries {
		if entry.item.Kind == "episode" {
			parents = append(parents, entry.item.ParentID)
		}
	}
	if err := contexts.preload(parents); err != nil {
		return nil, err
	}
	// Season posters for every show in one batch: its aired season art and the posters chosen for
	// its order. Working out an order that isn't aired reads that show's episodes.
	var shows []string
	var orders []int64
	seen := map[string]bool{}
	for _, id := range parents {
		if c := contexts.cached[id]; !seen[id] && c.series != nil && c.orderingID != 0 {
			shows = append(shows, id)
			orders = append(orders, c.orderingID)
		}
		seen[id] = true
	}
	art, err := s.store.SeasonPostersBySeries(r.Context(), shows)
	if err != nil {
		return nil, err
	}
	chosen, err := s.store.OrderingSeasonPosters(r.Context(), orders)
	if err != nil {
		return nil, err
	}
	posters := seasonPosterCache{}
	for _, id := range shows {
		c := contexts.cached[id]
		if posters[id], err = s.seasonPostersWith(r.Context(), id, c.orderingID, c.source, art[id], chosen[c.orderingID]); err != nil {
			return nil, err
		}
	}
	return s.homeDTOsWith(r, entries, contexts, posters, func(items []*itemDTO) error {
		return s.fillUserData(r, items)
	})
}

func (s *Server) homeDTOsWith(r *http.Request, entries []homeEntry, contexts *episodeContexts, posters seasonPosterCache, fill func([]*itemDTO) error) ([]itemDTO, error) {
	out := make([]itemDTO, 0, len(entries))
	for _, e := range entries {
		it := e.item
		if it.Kind != "episode" {
			out = append(out, toDTO(it))
			continue
		}
		context, err := contexts.get(it.ParentID)
		if err != nil {
			return nil, err
		}
		sr := context.series
		d := s.episodeDTO(it, sr, context.positions)
		if err := s.withSeasonPoster(r, &d, sr, posters); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	if err := fill(ptrs(out)); err != nil {
		return nil, err
	}
	return out, nil
}

// inProgress lists the movies and episodes the profile is part-way through and may see (acc),
// most recent first.
func (s *Server) inProgress(r *http.Request, acc store.Access) ([]homeEntry, error) {
	ctx := r.Context()
	items, err := s.store.InProgress(ctx, currentUserID(r), 30, acc)
	if err != nil {
		return nil, err
	}
	var ids []string
	for _, it := range items {
		ids = append(ids, it.ID)
	}
	data, err := s.store.UserDataFor(ctx, currentUserID(r), ids)
	if err != nil {
		return nil, err
	}
	out := []homeEntry{}
	for _, it := range items {
		at := data[it.ID].LastPlayedAt
		out = append(out, homeEntry{it, at})
	}
	return out, nil
}

// upNext finds the next episode to watch of each show the profile has been watching and may see
// (acc).
func (s *Server) upNextWithContexts(r *http.Request, acc store.Access, contexts *episodeContexts) ([]homeEntry, error) {
	ctx := r.Context()
	userID := currentUserID(r)
	watched, err := s.store.RecentlyWatchedSeries(ctx, userID, 40, acc)
	if err != nil {
		return nil, err
	}
	dismissed, err := s.store.ContinueDismissed(ctx, userID)
	if err != nil {
		return nil, err
	}
	var parents []string
	for _, ws := range watched {
		if dismissed[ws.SeriesID] < ws.LastPlayedAt {
			parents = append(parents, ws.SeriesID)
		}
	}
	if err := contexts.preload(parents); err != nil {
		return nil, err
	}
	// Each show the profile is watching, with its display order and where its last watched
	// episode is in it.
	type watching struct {
		show    store.WatchedSeries
		series  *store.Item
		entries []store.OrderingEntry
		start   int
	}
	var shows []watching
	for _, ws := range watched {
		if dismissed[ws.SeriesID] >= ws.LastPlayedAt {
			continue // removed since an episode was last watched
		}
		context, err := contexts.get(ws.SeriesID)
		if err != nil {
			return nil, err
		}
		series := context.series
		if series == nil {
			continue
		}
		if ok, err := s.store.CanSee(ctx, series, acc); err != nil {
			return nil, err
		} else if !ok {
			continue
		}
		// Start after the last episode watched; specials don't count as next.
		start := slices.IndexFunc(context.entries, func(e store.OrderingEntry) bool { return e.EpisodeID == ws.LastEpisodeID })
		if start < 0 {
			continue // the last one watched isn't in this order
		}
		shows = append(shows, watching{ws, series, context.entries, start})
	}

	// The next episode is the first after the last watched that's on disk and not watched,
	// following the shared display traversal (custom orders, inline specials). It's nearly
	// always one of the next few, so those are checked for every show in one query; a show
	// whose next is further on probes growing windows of its own, so its whole order's watch
	// state and files are never loaded when only the next episode is needed.
	const firstWindow = 8
	candidates := func(entries []store.OrderingEntry, ws store.WatchedSeries) []string {
		ids := make([]string, 0, len(entries))
		for _, e := range entries {
			if (e.Season != 0 || e.InlineSpecial) && e.EpisodeID != ws.LastEpisodeID {
				ids = append(ids, e.EpisodeID)
			}
		}
		return ids
	}
	var firstIDs []string
	for _, w := range shows {
		firstIDs = append(firstIDs, candidates(w.entries[w.start+1:min(w.start+1+firstWindow, len(w.entries))], w.show)...)
	}
	firstState, err := s.store.AvailableUnwatched(ctx, userID, firstIDs)
	if err != nil {
		return nil, err
	}
	// next is the first candidate in a window that's available and unwatched in this show.
	next := func(w watching, ids []string, state map[string]store.UnwatchedEpisode) (string, int64, bool) {
		for _, id := range ids {
			if st, ok := state[id]; ok && st.SeriesID == w.series.ID {
				return id, st.PositionMS, true
			}
		}
		return "", 0, false
	}
	var picked []string
	var pickedFrom []store.WatchedSeries
	for _, w := range shows {
		id, position, found := next(w, candidates(w.entries[w.start+1:min(w.start+1+firstWindow, len(w.entries))], w.show), firstState)
		for at, window := w.start+1+firstWindow, 32; !found && at < len(w.entries); at, window = at+window, min(window*4, 128) {
			ids := candidates(w.entries[at:min(at+window, len(w.entries))], w.show)
			state, err := s.store.AvailableUnwatched(ctx, userID, ids)
			if err != nil {
				return nil, err
			}
			id, position, found = next(w, ids, state)
		}
		if found && position == 0 { // part-watched successors already appear in Continue Watching
			picked = append(picked, id)
			pickedFrom = append(pickedFrom, w.show)
			if len(picked) >= 20 {
				break
			}
		}
	}
	episodes, err := s.store.ItemsByID(ctx, picked)
	if err != nil {
		return nil, err
	}
	out := []homeEntry{}
	for i, id := range picked {
		if ep, ok := episodes[id]; ok {
			out = append(out, homeEntry{ep, pickedFrom[i].LastPlayedAt})
		}
	}
	return out, nil
}

// nextEpisode: GET /api/items/{id}/next is the episode that follows one in the profile's episode
// order, for playing on: the next one on disk, staying out of specials unless the episode is one.
// 204 when there's none (the last episode, a movie, or an episode the order doesn't place).
func (s *Server) nextEpisode(w http.ResponseWriter, r *http.Request) {
	it, ok := s.itemFromPath(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	if it.Kind != "episode" {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	series, err := s.store.GetItem(ctx, it.ParentID)
	if err != nil || series == nil {
		if err != nil {
			s.fail(w, err)
		} else {
			w.WriteHeader(http.StatusNoContent)
		}
		return
	}
	pos, entries, err := s.orderPositions(ctx, series)
	if err != nil {
		s.fail(w, err)
		return
	}
	available, err := s.store.AvailableChildren(ctx, series.ID)
	if err != nil {
		s.fail(w, err)
		return
	}
	next := nextInOrder(entries, it.ID, available)
	if next == "" {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	ep, err := s.store.GetItem(ctx, next)
	if err != nil || ep == nil {
		if err != nil {
			s.fail(w, err)
		} else {
			w.WriteHeader(http.StatusNoContent)
		}
		return
	}
	if ok, err := s.store.CanSee(ctx, ep, access(r)); err != nil || !ok {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	d := s.episodeDTO(*ep, series, pos)
	if err := s.fillUserData(r, []*itemDTO{&d}); err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, d)
}

// nextInOrder finds the episode after current in an order's entries (sorted by season and number):
// the next one on disk at a later position, not a special unless current is one. "" if none.
func nextInOrder(entries []store.OrderingEntry, current string, available map[string]bool) string {
	at := -1
	for i, e := range entries {
		if e.EpisodeID == current {
			at = i // its last position, so a two-part episode doesn't repeat
		}
	}
	if at < 0 {
		return ""
	}
	special := entries[at].Season == 0 && !entries[at].InlineSpecial
	for _, e := range entries[at+1:] {
		if e.EpisodeID == current || !available[e.EpisodeID] || (e.Season == 0 && !e.InlineSpecial) != special {
			continue
		}
		return e.EpisodeID
	}
	return ""
}

// removeFromContinue: DELETE /api/home/continue/{id} takes a movie or episode out of the profile's
// Continue Watching (and Up Next) without marking it watched; for an episode its whole show goes,
// until something is played again. The resume point is kept.
func (s *Server) removeFromContinue(w http.ResponseWriter, r *http.Request) {
	it, ok := s.itemFromPath(w, r)
	if !ok {
		return
	}
	ids := []string{it.ID}
	if it.Kind == "episode" && it.ParentID != "" {
		ids = append(ids, it.ParentID)
	}
	if err := s.store.DismissContinue(r.Context(), currentUserID(r), ids); err != nil {
		s.fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// setUserRating: PUT /api/items/{id}/rating {"rating": 1-10, or 0 to clear} is the profile's own
// rating of a movie, show or episode (half stars out of five).
func (s *Server) setUserRating(w http.ResponseWriter, r *http.Request) {
	it, ok := s.itemFromPath(w, r)
	if !ok {
		return
	}
	var body struct {
		Rating *int `json:"rating"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Rating == nil || *body.Rating < 0 || *body.Rating > 10 {
		writeError(w, http.StatusBadRequest, `send {"rating": 1 to 10, or 0 to clear}`)
		return
	}
	if err := s.store.SetUserRating(r.Context(), currentUserID(r), it.ID, *body.Rating); err != nil {
		s.fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// setWatchlist: PUT /api/items/{id}/watchlist {"on": true} puts a movie or show on the profile's
// watchlist, or takes it off.
func (s *Server) setWatchlist(w http.ResponseWriter, r *http.Request) {
	it, ok := s.itemFromPath(w, r)
	if !ok {
		return
	}
	if it.Kind != "movie" && it.Kind != "series" {
		writeError(w, http.StatusBadRequest, "only movies and shows go on the watchlist")
		return
	}
	var body struct {
		On *bool `json:"on"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.On == nil {
		writeError(w, http.StatusBadRequest, `send {"on": true or false}`)
		return
	}
	requestStage(r, "saving watchlist", it.LibraryID)
	if err := s.store.SetWatchlist(r.Context(), currentUserID(r), it.ID, *body.On); err != nil {
		s.fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// watchlist: GET /api/watchlist is the profile's watchlist, most recently added first.
func (s *Server) watchlist(w http.ResponseWriter, r *http.Request) {
	items, err := s.store.Watchlist(r.Context(), currentUserID(r), access(r))
	if err != nil {
		s.fail(w, err)
		return
	}
	out := toDTOs(items)
	if err := s.fillUserData(r, ptrs(out)); err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}
