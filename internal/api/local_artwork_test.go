package api

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"ams/internal/store"
)

func TestLocalArtworkURLsChangeAfterReplacement(t *testing.T) {
	path := filepath.Join(t.TempDir(), "poster.jpg")
	show := store.Item{ID: "show", Kind: "series", LocalPoster: path}
	episode := store.Item{ID: "episode", Kind: "episode"}
	urls := func() [3]string {
		return [3]string{
			toDTO(show).Images["primary"],
			(&Server{}).episodeDTO(episode, &show, nil).Images["series_primary"],
			seasonPosterURL(show.ID, 1, store.SeasonArt{Local: path}),
		}
	}
	missing := urls()
	write := func(content, stamp string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		modified, err := time.Parse(time.RFC3339, stamp)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(path, modified, modified); err != nil {
			t.Fatal(err)
		}
	}
	write("first", "2026-12-01T12:00:00Z")
	first := urls()
	if again := urls(); again != first {
		t.Fatalf("unchanged artwork URLs differ: %v and %v", first, again)
	}
	write("other", "2026-12-01T12:00:01Z")
	second := urls()
	for i := range first {
		if first[i] == missing[i] || first[i] == second[i] {
			t.Errorf("revisions did not change for artwork %d: %q, %q, %q", i, missing[i], first[i], second[i])
		}
	}
}
