package api

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"ams/internal/importer"
	"ams/internal/store"
)

func TestWatchSyncPlexReconcilesInBothDirections(t *testing.T) {
	s, profile := securityServer(t)
	ctx := t.Context()
	lib, err := s.store.SyncLibrary(ctx, "Movies", "movies", "tmdb_aired", nil)
	if err != nil {
		t.Fatal(err)
	}
	item, _, err := s.store.EnsureItem(ctx, &store.Item{LibraryID: lib, Kind: "movie", Title: "Film", TMDBID: 42}, "tmdb:42")
	if err != nil {
		t.Fatal(err)
	}
	f, err := s.store.SaveFile(ctx, &store.MediaFile{LibraryID: lib, Path: filepath.Join(t.TempDir(), "film.mkv"), Size: 1}, 1, 1)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.store.SetFileItems(ctx, f, []string{item}, 0); err != nil {
		t.Fatal(err)
	}

	var played atomic.Bool
	var resume, writes atomic.Int64
	var unavailable atomic.Bool
	played.Store(true)
	source := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Plex-Token") != "fixture-plex-token" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if unavailable.Load() {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		var payload any
		switch r.URL.Path {
		case "/identity":
			payload = map[string]string{"machineIdentifier": "fixture"}
		case "/library/sections":
			payload = map[string]any{"Directory": []map[string]string{{"key": "1", "type": "movie"}}}
		case "/library/sections/1/all", "/library/metadata/10":
			viewCount := 0
			if played.Load() {
				viewCount = 1
			}
			payload = map[string]any{"Metadata": []map[string]any{{"ratingKey": "10", "type": "movie", "title": "Film", "viewCount": viewCount,
				"viewOffset": resume.Load(), "Guid": []map[string]string{{"id": "tmdb://42"}}}}}
		case "/:/scrobble", "/:/unscrobble":
			if r.URL.Query().Get("key") != "10" || r.URL.Query().Get("identifier") != "com.plexapp.plugins.library" {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			writes.Add(1)
			played.Store(r.URL.Path == "/:/scrobble")
			return
		default:
			http.NotFound(w, r)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"MediaContainer": payload})
	}))
	defer source.Close()

	conn, _ := json.Marshal(importer.SyncConnection{Base: source.URL, Token: "fixture-plex-token", ServerID: "fixture"})
	mapping, _ := json.Marshal([]importSyncProfile{{AccountID: "1", ProfileID: profile.ID}})
	link := store.WatchSyncLink{ID: "fixture", Provider: "plex", Connection: string(conn), Profiles: string(mapping)}
	if created, err := s.store.CreateWatchSyncLink(ctx, link); err != nil || !created {
		t.Fatalf("create: %v %v", created, err)
	}
	state := func() store.UserData {
		t.Helper()
		d, err := s.store.UserDataFor(ctx, profile.ID, []string{item})
		if err != nil {
			t.Fatal(err)
		}
		return d[item]
	}
	run := func() importSyncSummary {
		t.Helper()
		report, err := s.reconcileImportSync(ctx, link, nil)
		if err != nil {
			t.Fatal(err)
		}
		return report
	}
	var logs bytes.Buffer
	s.log = slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
	s.importSync.pending = make(map[string]bool)
	s.runImportSyncLinks(ctx, true)
	if strings.Contains(logs.String(), "watch sync preview change") {
		t.Fatal("scheduled preview logged a title", logs.String())
	}
	s.importSync.pending[link.ID] = true
	s.runImportSyncLinks(ctx, false)
	links, err := s.store.WatchSyncLinks(ctx)
	if err != nil || len(links) != 1 {
		t.Fatalf("preview link status: %+v (%v)", links, err)
	}
	var report importSyncSummary
	err = json.Unmarshal([]byte(links[0].Summary), &report)
	if err != nil || report.ToArc != 1 || !report.Preview || state().Played || writes.Load() != 0 {
		t.Fatalf("preview changed state or missed change: %+v (%v)", report, err)
	}
	for _, value := range []string{"watch sync preview change", "title=Film", "match=unique", "target=arc", "watched=true"} {
		if !strings.Contains(logs.String(), value) {
			t.Fatalf("missing preview detail %q: %s", value, logs.String())
		}
	}
	if strings.Contains(logs.String(), "fixture-plex-token") || strings.Contains(logs.String(), source.URL) {
		t.Fatalf("preview leaked connection details: %s", logs.String())
	}
	baseline, err := s.store.WatchSyncBaselines(ctx, link.ID, profile.ID)
	if err != nil || len(baseline) != 0 {
		t.Fatalf("preview created baseline: %+v %v", baseline, err)
	}
	link.Enabled = true
	if err := s.store.SetResumePosition(ctx, profile.ID, item, 90_000); err != nil {
		t.Fatal(err)
	}
	if report := run(); report.Protected != 1 || state().Played || state().PositionMS != 90_000 {
		t.Fatalf("resume wasn't protected: %+v %+v", report, state())
	}
	if err := s.store.SetResumePosition(ctx, profile.ID, item, 0); err != nil {
		t.Fatal(err)
	}
	if err := s.store.SetWatchlist(ctx, profile.ID, item, true); err != nil {
		t.Fatal(err)
	}
	if report := run(); report.ToArc != 1 || !state().Played || !state().Watchlisted || state().PlayCount != 0 {
		t.Fatalf("inbound changed more than the watched flag: %+v %+v", report, state())
	}
	if err := s.store.SetPlayed(ctx, profile.ID, []string{item}, false); err != nil {
		t.Fatal(err)
	}
	resume.Store(120_000)
	if report := run(); report.Protected != 1 || !played.Load() {
		t.Fatalf("outbound resume wasn't protected: %+v", report)
	}
	resume.Store(0)
	if report := run(); report.ToRemote != 1 || played.Load() || writes.Load() != 1 {
		t.Fatalf("outbound unwatch failed: %+v", report)
	}
	if err := s.store.SetPlayed(ctx, profile.ID, []string{item}, true); err != nil {
		t.Fatal(err)
	}
	if report := run(); report.ToRemote != 1 || !played.Load() || writes.Load() != 2 {
		t.Fatalf("outbound watch failed: %+v", report)
	}
	unavailable.Store(true)
	if _, err := s.reconcileImportSync(ctx, link, nil); err != errSyncSource || !state().Played || writes.Load() != 2 {
		t.Fatalf("unavailable source changed data: %v", err)
	}
	unavailable.Store(false)
	played.Store(false)
	if report := run(); report.ToArc != 1 || state().Played || writes.Load() != 2 {
		t.Fatalf("inbound unwatch failed: %+v", report)
	}
	if report := run(); report.ToArc != 0 || report.ToRemote != 0 {
		t.Fatalf("repeated snapshot wrote again: %+v", report)
	}
	w := httptest.NewRecorder()
	s.listImportSync(w, httptest.NewRequest("GET", "/api/import-sync", nil))
	if w.Code != 200 || strings.Contains(w.Body.String(), "fixture-plex-token") || strings.Contains(w.Body.String(), source.URL) {
		t.Fatalf("unexpected public status (%d): %s", w.Code, w.Body.String())
	}
}
