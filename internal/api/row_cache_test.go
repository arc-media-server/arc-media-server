package api

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"ams/internal/auth"
	"ams/internal/events"
	"ams/internal/settings"
	"ams/internal/store"
)

func TestRowCacheRequestLog(t *testing.T) {
	var logs bytes.Buffer
	s := &Server{
		log:  slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug})),
		rows: newRowCache(events.New()),
	}
	mux := http.NewServeMux()
	respond := func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusOK) }
	mux.HandleFunc("GET /api/libraries/{id}/recommended", s.cachedRows(respond))
	mux.HandleFunc("GET /api/activity", respond)
	h := s.logRequests(mux)
	check := func(path, want string) {
		t.Helper()
		logs.Reset()
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", path+"?token=must-not-log", nil))
		line := logs.String()
		fields := strings.Fields(line)
		validResult := !strings.Contains(line, " row_cache=")
		if want != "" {
			validResult = slices.Contains(fields, "row_cache="+want)
		}
		if w.Code != http.StatusOK || strings.Count(line, "\n") != 1 ||
			!slices.Contains(fields, "request_id="+w.Header().Get(requestIDHeader)) ||
			strings.Contains(line, "must-not-log") || !validResult {
			t.Fatalf("cache result %q: status %d, log %q", want, w.Code, line)
		}
	}
	const recommended = "/api/libraries/1/recommended"
	check(recommended, "miss")
	check(recommended, "hit")
	s.rows.begin()
	check(recommended, "bypass")
	s.rows.end()
	check("/api/activity", "")
}

// Row answers are kept per profile until a hint says something they show changed: a change made
// through the API shows at once, another profile's change doesn't clear them, a library's does.
func TestRowCacheKeepsAnswersUntilAHint(t *testing.T) {
	ctx := t.Context()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "ams.db"), store.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	u, err := st.CreateUser(ctx, "Sam", true, "blue", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := st.CreateSession(ctx, auth.HashToken("row-cache-token"), u.ID, "password", ""); err != nil {
		t.Fatal(err)
	}
	lib, err := st.SyncLibrary(ctx, "Movies", "movies", "tmdb_aired", []string{"/m"})
	if err != nil {
		t.Fatal(err)
	}
	film, _, err := st.EnsureItem(ctx, &store.Item{LibraryID: lib, Kind: "movie", Title: "Film"}, "film")
	if err != nil {
		t.Fatal(err)
	}
	file, err := st.SaveFile(ctx, &store.MediaFile{LibraryID: lib, Path: "/m/film.mkv"}, 1, 1)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.SetFileItems(ctx, file, []string{film}, 0); err != nil {
		t.Fatal(err)
	}
	hub := events.New()
	h := New(Deps{Store: st, Events: hub, Log: slog.New(slog.NewTextHandler(io.Discard, nil)),
		Settings: func() settings.Settings { return settings.Settings{} }})
	call := func(method, path, body string) string {
		t.Helper()
		r := httptest.NewRequest(method, "http://arc/api/v1"+path, strings.NewReader(body)).WithContext(ctx)
		r.Header.Set("Authorization", "Bearer row-cache-token")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code/100 != 2 {
			t.Fatalf("%s %s = %d %s", method, path, w.Code, w.Body)
		}
		return w.Body.String()
	}
	played := func() bool {
		t.Helper()
		var page struct {
			Items []struct {
				UserData *struct{ Played bool } `json:"user_data"`
			}
		}
		if err := json.Unmarshal([]byte(call("GET", fmt.Sprintf("/items?library_id=%d&kind=movie&sort=added", lib), "")), &page); err != nil {
			t.Fatal(err)
		}
		if len(page.Items) != 1 {
			t.Fatalf("items = %+v", page.Items)
		}
		return page.Items[0].UserData != nil && page.Items[0].UserData.Played
	}
	if played() {
		t.Fatal("watched before anything happened")
	}
	// Changed behind Arc's back (no hint): the kept answer is served.
	if err := st.SetPlayed(ctx, u.ID, []string{film}, true); err != nil {
		t.Fatal(err)
	}
	if played() {
		t.Fatal("the answer wasn't kept")
	}
	// Changed through the API: the very next request sees it.
	call("PUT", "/items/"+film+"/played", `{"played":false}`)
	call("PUT", "/items/"+film+"/played", `{"played":true}`)
	if !played() {
		t.Fatal("a change through the API wasn't shown")
	}
	// Another profile's hint leaves this profile's answers alone; a hint about the library doesn't.
	if err := st.SetPlayed(ctx, u.ID, []string{film}, false); err != nil {
		t.Fatal(err)
	}
	hub.Publish(events.Event{Topic: "profile", UserID: "someone-else"})
	hub.Publish(events.Event{Topic: "sessions", Admin: true})
	if !played() {
		t.Fatal("an unrelated hint cleared the answer")
	}
	hub.Publish(events.Event{Topic: "catalog", LibraryID: lib})
	if played() {
		t.Fatal("a library hint didn't clear the answer")
	}
}

// Answers are forgotten after rowCacheTTL; one worked out while a hint arrived isn't kept; the
// cache stays within its size.
func TestRowCacheLimits(t *testing.T) {
	hub := events.New()
	c := newRowCache(hub)
	now := time.Unix(1_700_000_000, 0)
	c.now = func() time.Time { return now }
	_, stamp, _ := c.get("a", 1, "p")
	c.put(&rowEntry{key: "a", stamp: stamp, library: 1, profile: "p", body: []byte("x")})
	if hit, _, _ := c.get("a", 1, "p"); hit == nil {
		t.Fatal("not kept")
	}
	now = now.Add(rowCacheTTL)
	if hit, _, _ := c.get("a", 1, "p"); hit != nil {
		t.Fatal("kept past its time")
	}
	_, stamp, _ = c.get("b", 1, "p")
	hub.Publish(events.Event{Topic: "catalog", LibraryID: 1})
	c.put(&rowEntry{key: "b", stamp: stamp, library: 1, profile: "p", body: []byte("x")})
	if hit, _, _ := c.get("b", 1, "p"); hit != nil {
		t.Fatal("kept an answer worked out while a hint arrived")
	}
	c.begin()
	_, stamp, _ = c.get("c", 0, "p")
	c.end()
	c.put(&rowEntry{key: "c", stamp: stamp, profile: "p", body: []byte("x")})
	if hit, _, _ := c.get("c", 0, "p"); hit != nil {
		t.Fatal("kept an answer worked out while a change was saved")
	}
	big := make([]byte, rowCacheMaxEntry)
	for i := range rowCacheBytes/rowCacheMaxEntry + 2 {
		_, stamp, _ = c.get(fmt.Sprint(i), 0, "p")
		c.put(&rowEntry{key: fmt.Sprint(i), stamp: stamp, profile: "p", body: big})
	}
	if c.bytes > rowCacheBytes || len(c.entries) != rowCacheBytes/rowCacheMaxEntry {
		t.Fatalf("%d bytes in %d answers", c.bytes, len(c.entries))
	}
}
