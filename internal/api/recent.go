package api

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"ams/internal/artwork"
	"ams/internal/metadata"
	"ams/internal/scanner"
	"ams/internal/store"
)

// seasonPosterURL is the link to an aired season's automatic poster, or "" if it has none.
func seasonPosterURL(seriesID string, season int, art store.SeasonArt) string {
	base := "/api/series/" + seriesID + "/seasons/" + strconv.Itoa(season) + "/image"
	switch {
	case art.Local != "":
		return base + "?local=" + localArtworkRevision(art.Local)
	case art.Path != "":
		return base + "?v=" + artwork.Key(artwork.Source("season", "primary", art.Path))
	}
	return ""
}

// seasonImage: GET /api/series/{id}/seasons/{n}/image is an aired season's automatic poster: the
// file in the show's folder if there is one, otherwise the provider's. With ?ordering= it's the
// poster chosen for a season of that episode order.
func (s *Server) seasonImage(w http.ResponseWriter, r *http.Request) {
	series, ok := s.itemFromPath(w, r)
	if !ok {
		return
	}
	n, err := strconv.Atoi(r.PathValue("n"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid season number")
		return
	}
	var art store.SeasonArt
	if oid, _ := strconv.ParseInt(r.URL.Query().Get("ordering"), 10, 64); oid != 0 {
		o, err := s.store.GetOrdering(r.Context(), oid)
		if err != nil {
			s.fail(w, err)
			return
		}
		if o == nil || o.SeriesID != series.ID {
			writeError(w, http.StatusNotFound, "no image")
			return
		}
		chosen, err := s.store.OrderingSeasonPosters(r.Context(), []int64{oid})
		if err != nil {
			s.fail(w, err)
			return
		}
		if name, ok := strings.CutPrefix(chosen[oid][n], metadata.UploadPrefix); ok {
			art.Local = filepath.Join(s.uploadsDir, filepath.Base(name))
		} else {
			art.Path = chosen[oid][n]
		}
	} else {
		posters, err := s.store.SeasonPosters(r.Context(), series.ID)
		if err != nil {
			s.fail(w, err)
			return
		}
		art = posters[n]
	}
	if art.Local != "" {
		if f, err := os.Open(art.Local); err == nil {
			defer f.Close()
			if info, err := f.Stat(); err == nil {
				w.Header().Set("Cache-Control", "no-cache")
				http.ServeContent(w, r, filepath.Base(art.Local), info.ModTime(), f)
				return
			}
		}
	}
	if art.Path == "" {
		writeError(w, http.StatusNotFound, "no image")
		return
	}
	s.serveArtwork(w, r, artwork.Source("season", "primary", art.Path))
}

// Episodes added within this long of the newest in a group go into the same card.
const recentGroupWindow = 24 * 3600

// airedOrder reports whether an episode order is a provider's aired order. Season posters belong
// to the aired seasons, which both aired orders number alike.
func airedOrder(source string) bool { return source == "tmdb_aired" || source == "tvdb_aired" }

// seasonPoster is the poster a season shows in one episode order.
type seasonPoster struct {
	URL string
	// Chosen by hand, and whether it's a poster file in the show's folder.
	Chosen, Local bool
}

// orderingSeasonPosterURL links the poster chosen for a season of an episode order.
func orderingSeasonPosterURL(seriesID string, orderingID int64, season int, path string) string {
	key := artwork.Key(path)
	if !strings.HasPrefix(path, metadata.UploadPrefix) {
		key = artwork.Key(artwork.Source("season", "primary", path))
	}
	return "/api/series/" + seriesID + "/seasons/" + strconv.Itoa(season) + "/image?ordering=" +
		strconv.FormatInt(orderingID, 10) + "&v=" + key
}

// seasonPosters returns a show's season posters in an episode order, by that order's season
// numbers (none when it has no order yet).
func (s *Server) seasonPosters(ctx context.Context, series *store.Item, o *store.Ordering) (map[int]seasonPoster, error) {
	if o == nil {
		return map[int]seasonPoster{}, nil
	}
	art, err := s.store.SeasonPosters(ctx, series.ID)
	if err != nil {
		return nil, err
	}
	chosen, err := s.store.OrderingSeasonPosters(ctx, []int64{o.ID})
	if err != nil {
		return nil, err
	}
	return s.seasonPostersWith(ctx, series.ID, o.ID, o.Source, art, chosen[o.ID])
}

// seasonPostersWith works out the posters of an episode order's seasons from the show's aired
// season art and the posters chosen for the order. A season shows the poster chosen for it, else
// an automatic one: the provider's or folder's poster of the aired season, which in an order that
// isn't aired (DVD, absolute, an episode group, a custom order) is the aired season most of its
// episodes come from, so an anime's third cour shows its own season's poster rather than aired
// season 3's.
func (s *Server) seasonPostersWith(ctx context.Context, seriesID string, orderingID int64, source string, art map[int]store.SeasonArt, chosen map[int]string) (map[int]seasonPoster, error) {
	out := map[int]seasonPoster{}
	if airedOrder(source) {
		// The aired orders number seasons as the providers' season art does.
		for n, a := range art {
			if u := seasonPosterURL(seriesID, n, a); u != "" {
				out[n] = seasonPoster{URL: u, Local: a.Local != ""}
			}
		}
	} else if len(art) > 0 {
		sources, err := s.airedSeasonsOf(ctx, seriesID, orderingID)
		if err != nil {
			return nil, err
		}
		for n, aired := range sources {
			for _, a := range aired {
				if u := seasonPosterURL(seriesID, a, art[a]); u != "" {
					out[n] = seasonPoster{URL: u}
					break
				}
			}
		}
	}
	for n, path := range chosen {
		out[n] = seasonPoster{URL: orderingSeasonPosterURL(seriesID, orderingID, n, path), Chosen: true}
	}
	return out, nil
}

// airedSeasonsOf lists, for each season of an episode order, the aired seasons its episodes come
// from: most episodes first, specials after the others when tied. Empty when the show has no
// aired order to compare with.
func (s *Server) airedSeasonsOf(ctx context.Context, seriesID string, orderingID int64) (map[int][]int, error) {
	orderings, err := s.store.ListOrderings(ctx, seriesID)
	if err != nil {
		return nil, err
	}
	var airedID int64
	for _, src := range []string{"tmdb_aired", "tvdb_aired"} {
		for _, o := range orderings {
			if o.Source == src && airedID == 0 {
				airedID = o.ID
			}
		}
	}
	out := map[int][]int{}
	if airedID == 0 {
		return out, nil
	}
	airedEntries, err := s.store.OrderingEntries(ctx, airedID)
	if err != nil {
		return nil, err
	}
	airedOf := map[string]int{}
	for _, e := range airedEntries {
		if _, ok := airedOf[e.EpisodeID]; !ok {
			airedOf[e.EpisodeID] = e.Season
		}
	}
	entries, err := s.store.DisplayEntries(ctx, orderingID)
	if err != nil {
		return nil, err
	}
	votes := map[int]map[int]int{}
	vote := func(season, aired int) {
		if votes[season] == nil {
			votes[season] = map[int]int{}
		}
		votes[season][aired]++
	}
	for _, e := range entries {
		aired, ok := airedOf[e.EpisodeID]
		if !ok {
			continue
		}
		// An inline special is shown inside another season but keeps its own number too.
		vote(e.GroupSeason, aired)
		if e.Season != e.GroupSeason {
			vote(e.Season, aired)
		}
	}
	for season, counts := range votes {
		list := make([]int, 0, len(counts))
		for aired := range counts {
			list = append(list, aired)
		}
		slices.SortFunc(list, func(a, b int) int {
			return cmp.Or(cmp.Compare(counts[b], counts[a]), cmp.Compare(seasonSortKey(a), seasonSortKey(b)))
		})
		out[season] = list
	}
	return out, nil
}

// displayOrder is the episode order a show is shown in, or nil if it has none yet.
func (s *Server) displayOrder(ctx context.Context, series *store.Item) (*store.Ordering, error) {
	lib, err := s.store.GetLibrary(ctx, series.LibraryID)
	if err != nil || lib == nil {
		return nil, err
	}
	oid, err := s.store.DisplayOrdering(ctx, series.ID, cmp.Or(series.SourceOrdering, lib.SourceOrdering))
	if err != nil || oid == 0 {
		return nil, err
	}
	return s.store.GetOrdering(ctx, oid)
}

// seasonPostersFor returns a show's season posters in the order it's shown in.
func (s *Server) seasonPostersFor(r *http.Request, series *store.Item) (map[int]seasonPoster, error) {
	o, err := s.displayOrder(r.Context(), series)
	if err != nil || o == nil {
		return nil, err
	}
	return s.seasonPosters(r.Context(), series, o)
}

// seasonPosterCache remembers shows' season posters while a list of episodes is built.
type seasonPosterCache map[string]map[int]seasonPoster

// withSeasonPoster adds an episode's season poster, when its season has one, as
// images["season_primary"].
func (s *Server) withSeasonPoster(r *http.Request, d *itemDTO, series *store.Item, cache seasonPosterCache) error {
	if series == nil || d.SeasonNumber == nil {
		return nil
	}
	art, ok := cache[series.ID]
	if !ok {
		var err error
		if art, err = s.seasonPostersFor(r, series); err != nil {
			return err
		}
		cache[series.ID] = art
	}
	if u := art[*d.SeasonNumber].URL; u != "" {
		d.Images["season_primary"] = u
	}
	return nil
}

// recentCard is one arrival batch in a TV library's Recently Added: episodes across seasons,
// several episodes of one season, or a single episode.
type recentCard struct {
	Type string `json:"type"` // series, season or episode
	// The show (for series and season cards) or the episode.
	Item         itemDTO `json:"item"`
	SeasonNumber *int    `json:"season_number,omitempty"`
	// How many new episodes the card stands for.
	Episodes int `json:"episodes"`
	// The season's poster, when it has one.
	SeasonPoster string `json:"season_poster,omitempty"`
	AddedAt      int64  `json:"added_at"`
}

// recentlyAddedShows: GET /api/libraries/{id}/recent-shows?limit=24 is a TV library's newest
// additions, in fixed 24-hour batches per show anchored to each batch's newest episode. One
// episode appears as itself; multiple episodes in one display season appear as a season;
// multiple seasons (or unplaced episodes in a multi-episode batch) appear as a show. Exactly
// 24 hours is included. Distinct batches of the same show/season remain separate cards;
// consumers should include added_at alongside type/item/season in their card keys.
func (s *Server) recentlyAddedShows(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	lib, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid library id")
		return
	}
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if limit <= 0 || limit > 100 {
		limit = 24
	}
	eps, err := s.store.RecentEpisodes(ctx, lib, access(r), limit)
	if err != nil {
		s.fail(w, err)
		return
	}

	type group struct {
		series    *store.Item
		season    *int
		episodes  []store.Item
		positions map[string][2]int
	}
	var groups []*group
	byKey := map[string]*group{}
	contexts := s.episodeContexts(ctx)
	for _, ep := range eps {
		context, err := contexts.get(ep.ParentID)
		if err != nil {
			s.fail(w, err)
			return
		}
		sr := context.series
		if sr == nil {
			continue
		}
		// Form complete arrival batches before choosing their display level. The newest
		// episode anchors the interval; older members cannot extend it through a chain.
		g := byKey[ep.ParentID]
		position, placed := context.positions[ep.ID]
		if g == nil || ep.AddedAt < g.episodes[0].AddedAt-recentGroupWindow {
			if len(groups) == limit {
				continue
			}
			g = &group{series: sr, positions: context.positions}
			if placed {
				season := position[0]
				g.season = &season
			}
			byKey[ep.ParentID] = g
			groups = append(groups, g)
		} else if g.season != nil && (!placed || *g.season != position[0]) {
			// Unknown placement cannot safely be labelled as one particular season.
			g.season = nil
		}
		g.episodes = append(g.episodes, ep)
	}

	posters := seasonPosterCache{}
	out := make([]recentCard, 0, len(groups))
	for _, g := range groups {
		first := g.episodes[0]
		c := recentCard{Episodes: len(g.episodes), AddedAt: first.AddedAt}
		switch {
		case g.season == nil && len(g.episodes) > 1:
			c.Type, c.Item = "series", toDTO(*g.series)
		case len(g.episodes) > 1:
			c.Type, c.Item, c.SeasonNumber = "season", toDTO(*g.series), g.season
			art, ok := posters[g.series.ID]
			if !ok {
				if art, err = s.seasonPostersFor(r, g.series); err != nil {
					s.fail(w, err)
					return
				}
				posters[g.series.ID] = art
			}
			c.SeasonPoster = art[*g.season].URL
		default:
			c.Type, c.Item = "episode", s.episodeDTO(first, g.series, g.positions)
			if err := s.withSeasonPoster(r, &c.Item, g.series, posters); err != nil {
				s.fail(w, err)
				return
			}
		}
		out = append(out, c)
	}
	items := make([]*itemDTO, len(out))
	for i := range out {
		items[i] = &out[i].Item
	}
	if err := s.fillUserData(r, items); err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

type seasonArtDTO struct {
	SeasonNumber int    `json:"season_number"`
	Name         string `json:"name"`
	Image        string `json:"image,omitempty"`
	// Chosen by hand (rather than automatic), and whether there's a poster file in the folder.
	Chosen bool `json:"chosen"`
	Local  bool `json:"local"`
}

// seasonArtList: GET /api/series/{id}/season-art lists the seasons of the episode order a show is
// shown in (or ?ordering=<id>) with the poster each uses.
func (s *Server) seasonArtList(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	series, o, ok := s.seasonArtOrder(w, r)
	if !ok {
		return
	}
	out := []seasonArtDTO{}
	if o == nil {
		writeJSON(w, http.StatusOK, map[string]any{"seasons": out})
		return
	}
	entries, err := s.store.DisplayEntries(ctx, o.ID)
	if err != nil {
		s.fail(w, err)
		return
	}
	details, err := s.store.SeasonDetails(ctx, o.ID)
	if err != nil {
		s.fail(w, err)
		return
	}
	posters, err := s.seasonPosters(ctx, series, o)
	if err != nil {
		s.fail(w, err)
		return
	}
	seen := map[int]bool{}
	for _, e := range entries {
		if n := e.GroupSeason; !seen[n] {
			seen[n] = true
			p := posters[n]
			out = append(out, seasonArtDTO{SeasonNumber: n, Name: seasonArtName(n, details[n].Name), Image: p.URL, Chosen: p.Chosen, Local: p.Local})
		}
	}
	// Specials last, as on the show's page.
	slices.SortFunc(out, func(a, b seasonArtDTO) int {
		return cmp.Compare(seasonSortKey(a.SeasonNumber), seasonSortKey(b.SeasonNumber))
	})
	writeJSON(w, http.StatusOK, map[string]any{"seasons": out})
}

func seasonArtName(n int, name string) string {
	switch {
	case name != "":
		return name
	case n == 0:
		return "Specials"
	}
	return "Season " + strconv.Itoa(n)
}

// seasonArtOrder reads a show and the episode order its season posters are edited in: ?ordering=
// when given, else the order it's shown in (nil when it has none yet).
func (s *Server) seasonArtOrder(w http.ResponseWriter, r *http.Request) (*store.Item, *store.Ordering, bool) {
	series, _, ok := s.seriesFromPath(w, r)
	if !ok {
		return nil, nil, false
	}
	oid, _ := strconv.ParseInt(r.URL.Query().Get("ordering"), 10, 64)
	if oid == 0 {
		o, err := s.displayOrder(r.Context(), series)
		if err != nil {
			s.fail(w, err)
			return nil, nil, false
		}
		return series, o, true
	}
	o, err := s.store.GetOrdering(r.Context(), oid)
	if err != nil {
		s.fail(w, err)
		return nil, nil, false
	}
	if o == nil || o.SeriesID != series.ID {
		writeError(w, http.StatusNotFound, "ordering not found")
		return nil, nil, false
	}
	return series, o, true
}

func seasonSortKey(n int) int {
	if n == 0 {
		return math.MaxInt
	}
	return n
}

// seasonFromPath reads a show, the episode order (as seasonArtOrder) and a season number from the
// request.
func (s *Server) seasonFromPath(w http.ResponseWriter, r *http.Request) (*store.Item, *store.Ordering, int, bool) {
	n, err := strconv.Atoi(r.PathValue("n"))
	if err != nil || n < 0 {
		writeError(w, http.StatusBadRequest, "invalid season number")
		return nil, nil, 0, false
	}
	series, o, ok := s.seasonArtOrder(w, r)
	if !ok {
		return nil, nil, 0, false
	}
	if o == nil {
		writeError(w, http.StatusNotFound, "this show has no episode order yet")
		return nil, nil, 0, false
	}
	return series, o, n, true
}

// seasonArtwork: GET /api/series/{id}/seasons/{n}/artwork lists the posters TMDB has for a season.
// For a season of an order that isn't aired, they're the posters of the aired seasons its episodes
// come from, most episodes first. It takes ?ordering=, as the other season artwork endpoints do.
func (s *Server) seasonArtwork(w http.ResponseWriter, r *http.Request) {
	series, o, n, ok := s.seasonFromPath(w, r)
	if !ok {
		return
	}
	aired := []int{n}
	if !airedOrder(o.Source) {
		sources, err := s.airedSeasonsOf(r.Context(), series.ID, o.ID)
		if err != nil {
			s.fail(w, err)
			return
		}
		aired = sources[n]
		if len(aired) > 3 {
			aired = aired[:3]
		}
	}
	posters := []metadata.Image{}
	seen := map[string]bool{}
	for _, a := range aired {
		list, err := s.scanner.SeasonImages(r.Context(), series, a)
		if errors.Is(err, scanner.ErrNoProvider) {
			break
		} else if err != nil {
			writeError(w, http.StatusBadGateway, "couldn't get artwork from TMDB: "+err.Error())
			return
		}
		for _, img := range list {
			if !seen[img.Path] {
				seen[img.Path] = true
				posters = append(posters, img)
			}
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"posters": posters})
}

// chooseSeasonArtwork: PUT /api/series/{id}/seasons/{n}/artwork {"path": "/abc.jpg"} uses a TMDB
// poster for a season of an episode order; a null path goes back to automatic.
func (s *Server) chooseSeasonArtwork(w http.ResponseWriter, r *http.Request) {
	_, o, n, ok := s.seasonFromPath(w, r)
	if !ok {
		return
	}
	var body struct {
		Path *string `json:"path"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Path != nil && !strings.HasPrefix(*body.Path, "/") {
		writeError(w, http.StatusBadRequest, `send {"path": "/abc.jpg"} or {"path": null}`)
		return
	}
	path := ""
	if body.Path != nil {
		path = *body.Path
	}
	s.setSeasonChosen(w, r, o, n, path)
}

// uploadSeasonArtwork: POST /api/series/{id}/seasons/{n}/artwork with an image as the body uses it
// as the season's poster.
func (s *Server) uploadSeasonArtwork(w http.ResponseWriter, r *http.Request) {
	series, o, n, ok := s.seasonFromPath(w, r)
	if !ok {
		return
	}
	path, ok := s.saveUpload(w, r, series.ID+"-order"+strconv.FormatInt(o.ID, 10)+"-season"+strconv.Itoa(n))
	if !ok {
		return
	}
	s.setSeasonChosen(w, r, o, n, path)
}

func (s *Server) setSeasonChosen(w http.ResponseWriter, r *http.Request, o *store.Ordering, n int, path string) {
	old, err := s.store.SetOrderingSeasonChosen(r.Context(), o.ID, n, path)
	if err != nil {
		s.removeUpload(path)
		s.fail(w, err)
		return
	}
	if old != path {
		s.removeUpload(old)
	}
	s.seasonArtList(w, r)
}
