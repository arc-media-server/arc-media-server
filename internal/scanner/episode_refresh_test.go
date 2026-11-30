package scanner

import (
	"fmt"
	"net/http"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"ams/internal/metadata"
	"ams/internal/store"
)

func TestMaintenanceRetriesPlaceholderEpisodeOnceBeforeWeekly(t *testing.T) {
	if os.Getenv("ARC_TEST_POSTGRES_PARITY") != "" {
		t.Skip("this fixture ages rows in SQLite directly")
	}
	var fetches atomic.Int32
	var resolved atomic.Bool
	localProviders(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/3/tv/303" {
			http.NotFound(w, r)
			return
		}
		if r.URL.Query().Get("append_to_response") != "season/1" {
			fetches.Add(1)
			fmt.Fprint(w, `{"id":303,"name":"Fixture","first_air_date":"2020-01-01","seasons":[{"season_number":1}]}`)
			return
		}
		title := "TBA"
		if resolved.Load() {
			title = "The first episode"
		}
		fmt.Fprintf(w, `{"season/1":{"episodes":[{"id":100,"name":%q,"season_number":1,"episode_number":1,"air_date":"2020-01-01"}]}}`, title)
	})
	st, sc, libID, root := libraryFixture(t, "shows", nil)
	ctx := t.Context()
	lib, err := st.GetLibrary(ctx, libID)
	if err != nil {
		t.Fatal(err)
	}
	series, _, err := st.EnsureItem(ctx, &store.Item{LibraryID: libID, Kind: "series", Title: "Fixture", TMDBID: 303}, "series")
	if err != nil {
		t.Fatal(err)
	}
	sc.tmdb = metadata.NewTMDB("fixture")
	if err := sc.SyncSeriesMetadata(ctx, lib, series, false); err != nil {
		t.Fatal(err)
	}
	var allowed atomic.Bool
	sc.MaintenanceAllowed = allowed.Load
	maintain := func(age time.Duration, want int32) {
		t.Helper()
		fixtureSQL(t, root, `UPDATE items SET synced_at=? WHERE id=?`, time.Now().Add(-age).Unix(), series)
		if !sc.Maintain(libID) {
			t.Fatal("could not start maintenance")
		}
		sc.Wait()
		if err := sc.Status(libID).Error; err != "" {
			t.Fatal(err)
		}
		if got := fetches.Load(); got != want {
			t.Fatalf("after %s, fetched metadata %d times; want %d", age, got, want)
		}
	}
	initial := fetches.Load()
	maintain(25*time.Hour, initial)
	allowed.Store(true)
	maintain(23*time.Hour, initial)
	maintain(25*time.Hour, initial+1)
	maintain(48*time.Hour, initial+1)
	resolved.Store(true)
	maintain(8*24*time.Hour, initial+2)
	episode, err := st.GetItemByKey(ctx, libID, episodeKey(series, "tmdb", 100))
	if err != nil || episode == nil || episode.Title != "The first episode" {
		t.Fatalf("weekly metadata = %+v, %v", episode, err)
	}
	maintain(48*time.Hour, initial+2)
}
