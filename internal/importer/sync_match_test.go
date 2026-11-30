package importer

import (
	"fmt"
	"reflect"
	"testing"

	"ams/internal/store"
)

func TestSyncMatchingRequiresUnambiguousTitleAndEdition(t *testing.T) {
	local := []store.WatchSyncItem{
		{ID: "cut", Ref: store.ImportRef{Kind: "movie", TMDB: 42}, Edition: "Director’s Cut"},
		{ID: "movie", Ref: store.ImportRef{Kind: "movie", TMDB: 42, IMDB: "tt123"}},
		{ID: "ep", Ref: store.ImportRef{Kind: "episode", TMDB: 42, TVDB: 76}},
	}
	remote := []SyncTitle{
		{ID: "cut", Ref: store.ImportRef{Kind: "movie", TMDB: 42}, Edition: "  director’s   cut  "},
		{ID: "other-movie", Ref: store.ImportRef{Kind: "movie", TMDB: 42, IMDB: "tt999"}},
		{ID: "legacy", Ref: store.ImportRef{Kind: "episode", SeriesTVDB: 33, Season: 1, Episode: 2}},
		{ID: "episode", Ref: store.ImportRef{Kind: "episode", TVDB: 76}},
	}
	pairs := MatchSyncTitles(local, remote, nil)
	if len(pairs) != 2 || pairs[0].Arc.ID != "cut" || pairs[1].Arc.ID != "ep" {
		t.Fatalf("got %+v", pairs)
	}
	duplicate := remote[3]
	duplicate.ID = "episode-copy"
	issues := map[string]string{}
	pairs = MatchSyncTitles(local, append(remote, duplicate), func(arc bool, index int, reason string) {
		issues[fmt.Sprintf("%t:%d", arc, index)] = reason
	})
	if len(pairs) != 1 || pairs[0].Arc.ID != "cut" {
		t.Fatalf("episode paired despite a duplicate: %+v", pairs)
	}
	want := map[string]string{
		"false:1": "no_compatible_match",
		"false:2": "missing_provider_id",
		"false:3": "ambiguous_match",
		"false:4": "ambiguous_match",
		"true:1":  "no_compatible_match",
		"true:2":  "ambiguous_match",
	}
	if !reflect.DeepEqual(issues, want) {
		t.Fatalf("got unmatched results %v, want %v", issues, want)
	}
}

func TestSyncMatchingWithVerifiedEpisodeAlias(t *testing.T) {
	local := store.WatchSyncItem{
		ID: "arc", Ref: store.ImportRef{Kind: "episode", TMDB: 59945, TVDB: 7831897},
		Aliases: store.EpisodeAliases{TVDB: []int64{389374}},
	}
	remote := SyncTitle{ID: "remote", Ref: store.ImportRef{Kind: "episode", TVDB: 389374}}
	pairs := MatchSyncTitles([]store.WatchSyncItem{local}, []SyncTitle{remote}, nil)
	if len(pairs) != 1 {
		t.Fatalf("an alternate ID alone should match: %+v", pairs)
	}
	old := pairs[0]
	old.Arc.Ref.TVDB = 389374
	old.Arc.Aliases = store.EpisodeAliases{}
	if !pairs[0].MatchesPreviousIdentity(old.Identity(), pairs[0].Identity()) {
		t.Fatal("aired-order promotion discarded the old sync baseline")
	}
	old.Arc.Ref.TVDB = 2
	if pairs[0].MatchesPreviousIdentity(old.Identity(), pairs[0].Identity()) {
		t.Fatal("unverified changes must invalidate the old baseline")
	}
	conflict := remote
	conflict.Ref.TMDB = 999
	if pairs := MatchSyncTitles([]store.WatchSyncItem{local}, []SyncTitle{conflict}, nil); len(pairs) != 0 {
		t.Fatalf("alias hid a conflicting TMDB ID: %+v", pairs)
	}
	unknown := remote
	unknown.Ref.TMDB, unknown.Ref.TVDB = 59945, 2
	if pairs := MatchSyncTitles([]store.WatchSyncItem{local}, []SyncTitle{unknown}, nil); len(pairs) != 0 {
		t.Fatalf("shared TMDB ID hid an unverified TVDB ID: %+v", pairs)
	}
	duplicate := remote
	duplicate.ID, duplicate.Ref.TVDB = "duplicate", local.Ref.TVDB
	if pairs := MatchSyncTitles([]store.WatchSyncItem{local}, []SyncTitle{remote, duplicate}, nil); len(pairs) != 0 {
		t.Fatalf("an aired and alternate copy are ambiguous: %+v", pairs)
	}
}
