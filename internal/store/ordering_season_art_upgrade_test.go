package store

import (
	"path/filepath"
	"testing"
)

// Posters chosen before episode orders kept their own were for the aired seasons: the upgrade
// gives them to the show's aired orders and drops the old column.
func TestOrderingSeasonArtUpgradeKeepsChosenPosters(t *testing.T) {
	ctx := t.Context()
	st, err := Open(ctx, filepath.Join(t.TempDir(), "arc.db"), Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	lib, err := st.SyncLibrary(ctx, "Shows", "shows", "tmdb_aired", nil)
	if err != nil {
		t.Fatal(err)
	}
	show, _, err := st.EnsureItem(ctx, &Item{LibraryID: lib, Kind: "series", Title: "Show"}, "show")
	if err != nil {
		t.Fatal(err)
	}
	orders := map[string]int64{}
	for _, source := range []string{"tmdb_aired", "tvdb_aired", "tvdb_dvd"} {
		if orders[source], err = st.UpsertOrdering(ctx, show, source, "", source, ""); err != nil {
			t.Fatal(err)
		}
	}
	if err := st.SetSeasonPosters(ctx, show, map[int]string{1: "/provider.jpg"}); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`DROP TABLE ordering_season_art`,
		`ALTER TABLE season_art ADD COLUMN chosen_path TEXT NOT NULL DEFAULT ''`,
		`UPDATE season_art SET chosen_path = 'upload:mine.jpg' WHERE season_number = 1`,
		`INSERT INTO season_art (series_id, season_number, chosen_path) VALUES ('` + show + `', 2, '/chosen2.jpg')`,
		`DELETE FROM schema_migrations WHERE version >= '0081_ordering_season_art'`,
	} {
		if _, err := st.db.ExecContext(ctx, q); err != nil {
			t.Fatal(q, err)
		}
	}
	old := filepath.Join(t.TempDir(), "old.db")
	if err := st.BackupTo(ctx, old); err != nil {
		t.Fatal(err)
	}
	upgraded, err := Open(ctx, old, Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer upgraded.Close()
	chosen, err := upgraded.OrderingSeasonPosters(ctx, []int64{orders["tmdb_aired"], orders["tvdb_aired"], orders["tvdb_dvd"]})
	if err != nil {
		t.Fatal(err)
	}
	for _, source := range []string{"tmdb_aired", "tvdb_aired"} {
		if got := chosen[orders[source]]; got[1] != "upload:mine.jpg" || got[2] != "/chosen2.jpg" || len(got) != 2 {
			t.Fatalf("%s choices = %v", source, got)
		}
	}
	if got := chosen[orders["tvdb_dvd"]]; len(got) != 0 {
		t.Fatalf("aired choices reached the DVD order: %v", got)
	}
	art, err := upgraded.SeasonPosters(ctx, show)
	if err != nil {
		t.Fatal(err)
	}
	if len(art) != 1 || art[1].Path != "/provider.jpg" {
		t.Fatalf("provider season art = %+v", art)
	}
	// An upload both aired orders share isn't handed back for removal while one still uses it.
	if old, err := upgraded.SetOrderingSeasonChosen(ctx, orders["tmdb_aired"], 1, ""); err != nil || old != "" {
		t.Fatalf("shared upload handed back: %q %v", old, err)
	}
	if old, err := upgraded.SetOrderingSeasonChosen(ctx, orders["tvdb_aired"], 1, ""); err != nil || old != "upload:mine.jpg" {
		t.Fatalf("last user of the upload = %q %v", old, err)
	}
}
