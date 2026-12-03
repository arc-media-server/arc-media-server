package api

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"

	"ams/internal/events"
	"ams/internal/store"
)

// A playing title's progress reports refresh the profile's other screens only when they change
// what those screens show, or when the player closes; not every 10 seconds.
func TestProgressReportsHintOnlyWhatChanged(t *testing.T) {
	s, u := securityServer(t)
	s.events = events.New()
	ctx := t.Context()
	lib, err := s.store.SyncLibrary(ctx, "Movies", "movies", "tmdb_aired", nil)
	if err != nil {
		t.Fatal(err)
	}
	id, _, err := s.store.EnsureItem(ctx, &store.Item{LibraryID: lib, Kind: "movie", Title: "Film"}, "film")
	if err != nil {
		t.Fatal(err)
	}
	_, cursor, _ := s.events.Read("")
	report := func(body string) int {
		t.Helper()
		r := httptest.NewRequest("PUT", "/api/items/"+id+"/progress", strings.NewReader(body))
		r.SetPathValue("id", id)
		r = r.WithContext(context.WithValue(ctx, userKey, u))
		w := httptest.NewRecorder()
		s.reportProgress(w, r)
		if w.Code != 200 {
			t.Fatalf("%s = %d %s", body, w.Code, w.Body)
		}
		s.publishMutation(r, "") // the request boundary adds nothing for progress
		var batch []events.Event
		batch, cursor, _ = s.events.Read(cursor)
		hints := 0
		for _, e := range batch {
			if e.Topic != "profile" || e.UserID != u.ID {
				t.Fatalf("unexpected hint %+v", e)
			}
			hints++
		}
		return hints
	}
	for _, step := range []struct {
		body  string
		hints int
	}{
		{`{"position_ms":5000,"duration_ms":600000}`, 1},  // a viewing starts
		{`{"position_ms":15000,"duration_ms":600000}`, 0}, // playing on
		{`{"position_ms":70000,"duration_ms":600000}`, 1}, // now in Continue Watching
		{`{"position_ms":80000,"duration_ms":600000,"state":"paused"}`, 0},
		{`{"position_ms":90000,"duration_ms":600000,"state":"stopped"}`, 1}, // its final resume point
	} {
		if got := report(step.body); got != step.hints {
			t.Fatalf("%s: %d hints, want %d", step.body, got, step.hints)
		}
	}
}
