package store

import "testing"

func TestEpisodeMetadataRetryTracksUnlockedEligibleIssues(t *testing.T) {
	st := openTest(t)
	ctx := t.Context()
	lib, err := st.SyncLibrary(ctx, "Shows", "shows", "tvdb_aired", nil)
	if err != nil {
		t.Fatal(err)
	}
	series, _, err := st.EnsureItem(ctx, &Item{LibraryID: lib, Kind: "series", Title: "Series"}, "series")
	if err != nil {
		t.Fatal(err)
	}
	episode, _, err := st.EnsureItem(ctx, &Item{LibraryID: lib, Kind: "episode", ParentID: series, Title: "TBA"}, "episode")
	if err != nil {
		t.Fatal(err)
	}
	item := &Item{ID: episode, Title: "TBA", ReleaseDate: "2030-01-01", MetadataState: "matched"}
	save := func(issues, attempted EpisodeMetadataIssues) {
		t.Helper()
		if err := st.UpdateEpisodeMetadata(ctx, item, issues, attempted, EpisodeAliases{}); err != nil {
			t.Fatal(err)
		}
	}
	check := func(today string, want EpisodeMetadataIssues) {
		t.Helper()
		got, err := st.EpisodeMetadataCandidates(ctx, series, today)
		if err != nil || got[episode] != want {
			t.Fatalf("candidates at %s = %v, %v; want issue mask %d", today, got, err, want)
		}
	}
	allIssues := EpisodePlaceholderTitle | EpisodeOverviewFallback
	save(allIssues, 0)
	check("2029-12-31", 0)
	check("2030-01-01", allIssues)

	file, err := st.SaveFile(ctx, &MediaFile{LibraryID: lib, Path: "/fixture/episode.mkv", Size: 1}, 1, 1)
	if err != nil {
		t.Fatal(err)
	}
	if err = st.SetFileItems(ctx, file, []string{episode}, 0); err != nil {
		t.Fatal(err)
	}
	check("2029-12-31", allIssues)
	if _, err := st.MarkMissing(ctx, lib, 2, 2); err != nil {
		t.Fatal(err)
	}
	check("2029-12-31", 0)

	title := "My title"
	if err := st.EditItem(ctx, episode, ItemEdit{Title: &title}); err != nil {
		t.Fatal(err)
	}
	check("2030-01-01", EpisodeOverviewFallback)
	save(allIssues, allIssues)
	got, err := st.GetItem(ctx, episode)
	if err != nil || got == nil || got.Title != title {
		t.Fatalf("title lock lost: %+v, %v", got, err)
	}
	check("2030-01-01", 0)
	if err := st.EditItem(ctx, episode, ItemEdit{Locked: []string{}}); err != nil {
		t.Fatal(err)
	}
	check("2030-01-01", EpisodePlaceholderTitle)
	save(allIssues, EpisodePlaceholderTitle)
	check("2030-01-01", 0)
	save(0, 0)
	save(EpisodeTitleFallback, 0)
	check("2030-01-01", EpisodeTitleFallback)
}
