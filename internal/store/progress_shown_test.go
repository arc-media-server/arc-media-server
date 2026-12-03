package store

import (
	"context"
	"testing"
)

// Only reports that change how lists show the title count as shown: the first report of a viewing,
// the resume point appearing, becoming watched. Moving the resume point along doesn't.
func TestReportProgressShownOnlyWhenListsChange(t *testing.T) {
	st := openTest(t)
	ctx := context.Background()
	lib, _ := st.SyncLibrary(ctx, "Movies", "movies", "tmdb_aired", []string{"/m"})
	sam, _ := st.CreateUser(ctx, "Sam", false, "blue", "", "")
	id, _, err := st.EnsureItem(ctx, &Item{LibraryID: lib, Kind: "movie", Title: "Film"}, "film")
	if err != nil {
		t.Fatal(err)
	}
	const duration = 600_000
	for _, step := range []struct {
		name     string
		position int64
		shown    bool
	}{
		{"a new viewing starts", 5_000, true},
		{"playing on", 15_000, false},
		{"the resume point appears", 70_000, true},
		{"the resume point moves along", 80_000, false},
		{"watched", 590_000, true},
		{"still past the end", 595_000, false},
	} {
		_, shown, err := st.ReportProgressAt(ctx, sam.ID, id, step.position, duration, 90)
		if err != nil {
			t.Fatal(err)
		}
		if shown != step.shown {
			t.Fatalf("%s: shown = %t, want %t", step.name, shown, step.shown)
		}
	}
	// Coming back to it later is a new viewing: it moves to the front of Continue Watching.
	if _, err := st.db.ExecContext(ctx, `UPDATE user_item_data SET last_played_at = last_played_at - ? WHERE user_id = ? AND item_id = ?`,
		newViewingGap, sam.ID, id); err != nil {
		t.Fatal(err)
	}
	if _, shown, err := st.ReportProgressAt(ctx, sam.ID, id, 0, duration, 90); err != nil || !shown {
		t.Fatalf("a later viewing: shown = %t, %v", shown, err)
	}
}
