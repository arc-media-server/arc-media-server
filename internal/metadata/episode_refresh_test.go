package metadata

import (
	"fmt"
	"net/http"
	"testing"
	"time"
)

func TestEpisodeTranslationFallbackTracksBlankFields(t *testing.T) {
	t.Run("TMDB", func(t *testing.T) {
		local := map[string]*tmdbSeason{"season/1": {Episodes: []tmdbEpisode{
			{ID: 1, Name: "TBD", Overview: "Résumé"},
			{ID: 2, Name: "こんにちは"},
		}}}
		english := map[string]*tmdbSeason{"season/1": {Episodes: []tmdbEpisode{
			{ID: 1, Name: "Real title"}, {ID: 2, Name: "English", Overview: "English synopsis"},
		}}}
		if !untranslatedEpisodes(local) {
			t.Fatal("missing metadata did not request English fallback")
		}
		fillFromEnglish(local, english)
		eps := local["season/1"].Episodes
		first, second := eps[0].toEpisode(), eps[1].toEpisode()
		if first.Title != "Real title" || !first.TitleFallback || first.OverviewFallback ||
			second.Title != "こんにちは" || second.TitleFallback || !second.OverviewFallback {
			t.Fatalf("incorrect fallback provenance: %+v, %+v", first, second)
		}
	})

	t.Run("TVDB", func(t *testing.T) {
		client := NewTVDB("fixture")
		client.token, client.tokenAt = "fixture", time.Now()
		client.http = fixtureClient(t, func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/v4/series/1/episodes/official/fra":
				fmt.Fprint(w, `{"data":{"episodes":[{"id":1,"number":1,"overview":"Résumé"},{"id":2,"number":2,"name":"Nom"}]}}`)
			case "/v4/series/1/episodes/official/eng":
				fmt.Fprint(w, `{"data":{"episodes":[{"id":1,"number":1,"name":"Real title"},{"id":2,"number":2,"overview":"English synopsis"}]}}`)
			default:
				t.Errorf("unexpected path %q", r.URL.Path)
				http.NotFound(w, r)
			}
		})
		entries, err := client.episodes(WithLanguage(t.Context(), "fr-FR"), 1, "official")
		if err != nil || len(entries) != 2 {
			t.Fatalf("TVDB episodes: %+v, %v", entries, err)
		}
		first, second := entries[0].Episode, entries[1].Episode
		if first.Title != "Real title" || !first.TitleFallback || first.OverviewFallback ||
			second.Title != "Nom" || second.TitleFallback || !second.OverviewFallback {
			t.Fatalf("incorrect fallback provenance: %+v, %+v", first, second)
		}
		entries, err = client.episodes(t.Context(), 1, "official")
		if err != nil || len(entries) != 2 || entries[1].Episode.Title != "Episode 2" || !entries[1].Episode.PlaceholderTitle {
			t.Fatalf("TVDB English placeholder lost: %+v, %v", entries, err)
		}
	})
}
