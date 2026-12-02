package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"ams/internal/store"
)

// A show watched in a DVD-style order: each season shows the poster chosen for it, else the aired
// season most of its episodes come from; a choice belongs to that order alone and is what Home
// shows.
func TestSeasonPostersFollowTheEpisodeOrder(t *testing.T) {
	s, u := securityServer(t)
	ctx := t.Context()
	lib, err := s.store.SyncLibrary(ctx, "Shows", "shows", "tmdb_aired", nil)
	if err != nil {
		t.Fatal(err)
	}
	sid, _, err := s.store.EnsureItem(ctx, &store.Item{LibraryID: lib, Kind: "series", Title: "Show"}, "show")
	if err != nil {
		t.Fatal(err)
	}
	// Aired: seasons 1 and 2 of two episodes each. DVD: episodes 1-3 in season 1, episode 4 in
	// season 2.
	var aired, dvd []store.OrderingEntry
	var episodes []string
	for i := 0; i < 4; i++ {
		id, _, err := s.store.EnsureItem(ctx, &store.Item{LibraryID: lib, Kind: "episode", ParentID: sid, Title: strconv.Itoa(i)}, strconv.Itoa(i))
		if err != nil {
			t.Fatal(err)
		}
		episodes = append(episodes, id)
		aired = append(aired, store.OrderingEntry{EpisodeID: id, Season: i/2 + 1, Episode: i%2 + 1})
		season, episode := 1, i+1
		if i == 3 {
			season, episode = 2, 1
		}
		dvd = append(dvd, store.OrderingEntry{EpisodeID: id, Season: season, Episode: episode})
	}
	airedID, err := s.store.UpsertOrdering(ctx, sid, "tmdb_aired", "", "Aired", "")
	if err != nil {
		t.Fatal(err)
	}
	dvdID, err := s.store.UpsertOrdering(ctx, sid, "tvdb_dvd", "", "DVD", "")
	if err != nil {
		t.Fatal(err)
	}
	for id, entries := range map[int64][]store.OrderingEntry{airedID: aired, dvdID: dvd} {
		if err := s.store.ReplaceOrdering(ctx, id, nil, nil, entries); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.store.SetSeasonPosters(ctx, sid, map[int]string{1: "/aired1.jpg", 2: "/aired2.jpg"}); err != nil {
		t.Fatal(err)
	}
	if err := s.store.SetDisplayOrdering(ctx, sid, "", dvdID); err != nil {
		t.Fatal(err)
	}
	airedURL := func(n int) string {
		return seasonPosterURL(sid, n, store.SeasonArt{Path: "/aired" + strconv.Itoa(n) + ".jpg"})
	}
	call := func(method, target, body string, handler http.HandlerFunc, n int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, target, strings.NewReader(body))
		r.SetPathValue("id", sid)
		r.SetPathValue("n", strconv.Itoa(n))
		r = r.WithContext(context.WithValue(ctx, userKey, u))
		w := httptest.NewRecorder()
		handler(w, r)
		if w.Code != http.StatusOK {
			t.Fatalf("%s %s = %d %s", method, target, w.Code, w.Body)
		}
		return w
	}
	list := func(target string) map[int]seasonArtDTO {
		t.Helper()
		var out struct{ Seasons []seasonArtDTO }
		if err := json.Unmarshal(call("GET", target, "", s.seasonArtList, 0).Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		m := map[int]seasonArtDTO{}
		for _, season := range out.Seasons {
			m[season.SeasonNumber] = season
		}
		return m
	}

	// Automatic: DVD season 2 holds aired season 2's episode, so it shows aired season 2's poster.
	got := list("/api/test")
	if len(got) != 2 || got[1].Image != airedURL(1) || got[2].Image != airedURL(2) || got[2].Chosen {
		t.Fatalf("automatic DVD posters = %+v", got)
	}

	// Chosen for DVD season 2: it wins there, and only there.
	call("PUT", "/api/test", `{"path":"/dvd2.jpg"}`, s.chooseSeasonArtwork, 2)
	got = list("/api/test")
	want := orderingSeasonPosterURL(sid, dvdID, 2, "/dvd2.jpg")
	if got[2].Image != want || !got[2].Chosen || got[1].Image != airedURL(1) {
		t.Fatalf("chosen DVD posters = %+v", got)
	}
	if aired := list("/api/test?ordering=" + strconv.FormatInt(airedID, 10)); aired[2].Image != airedURL(2) || aired[2].Chosen {
		t.Fatalf("a DVD choice changed the aired order: %+v", aired)
	}

	// Home shows the season poster of the order the show uses.
	r := httptest.NewRequest("GET", "/", nil).WithContext(context.WithValue(ctx, userKey, u))
	ep, err := s.store.GetItem(ctx, episodes[3])
	if err != nil {
		t.Fatal(err)
	}
	cards, err := s.homeDTOs(r, []homeEntry{{item: *ep}})
	if err != nil {
		t.Fatal(err)
	}
	if len(cards) != 1 || cards[0].Images["season_primary"] != want {
		t.Fatalf("home season poster = %+v", cards)
	}

	// Back to automatic.
	call("PUT", "/api/test", `{"path":null}`, s.chooseSeasonArtwork, 2)
	if got = list("/api/test"); got[2].Image != airedURL(2) || got[2].Chosen {
		t.Fatalf("automatic again = %+v", got)
	}
}
