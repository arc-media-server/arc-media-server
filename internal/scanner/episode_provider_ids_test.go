package scanner

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"

	"ams/internal/importer"
	"ams/internal/metadata"
	"ams/internal/store"
)

func TestStandardEpisodeIDsPreserveNumberingAndMatchBothTVDBOrders(t *testing.T) {
	// Redirect every connection made by newly constructed provider clients to the
	// local TLS fixture. No DNS lookup or real-provider connection is possible.
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		var body string
		switch r.URL.Path {
		case "/v4/login":
			body = `{"data":{"token":"fixture-token"}}`
		case "/v4/series/404/extended":
			body = `{"data":{"id":404,"name":"Example","year":"2020","firstAired":"2020-01-01","overview":"TVDB overview","seasonTypes":[{"type":"official"},{"type":"dvd"}],"remoteIds":[{"type":12,"id":"303"}]}}`
		case "/v4/series/404/translations/eng":
			body = `{"data":{}}`
		case "/v4/series/404/episodes/official/eng":
			body = `{"data":{"episodes":[{"id":7831897,"name":"Sanctuary for All (2)","seasonNumber":1,"number":2,"aired":"2008-10-03","runtime":46}]},"links":{"next":null}}`
		case "/v4/series/404/episodes/dvd/eng":
			body = `{"data":{"episodes":[{"id":389374,"name":"Sanctuary for All (2)","seasonNumber":1,"number":1,"aired":"2008-10-03"}]},"links":{"next":null}}`
		case "/3/tv/303":
			if r.URL.Query().Get("append_to_response") == "season/1" {
				body = `{"season/1":{"episodes":[{"id":59945,"name":"Sanctuary for All (2)","season_number":1,"episode_number":2,"air_date":"2008-10-03","overview":"TMDB episode","runtime":43,"still_path":"/tmdb-still.jpg"}]}}`
			} else {
				body = `{"id":303,"name":"Example","original_name":"Example","first_air_date":"2020-01-01","overview":"","external_ids":{"tvdb_id":404},"seasons":[{"season_number":1,"name":"Season 1"}]}`
			}
		default:
			t.Errorf("unexpected fixture request: %s", r.URL.Path)
			http.Error(w, "unexpected request", 500)
			return
		}
		fmt.Fprint(w, body)
	}))
	defer srv.Close()
	transport := srv.Client().Transport.(*http.Transport).Clone()
	transport.Proxy = nil
	transport.TLSClientConfig.ServerName = "example.com"
	transport.DialContext = func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "tcp", srv.Listener.Addr().String())
	}
	previous := http.DefaultTransport
	http.DefaultTransport = transport
	t.Cleanup(func() { http.DefaultTransport = previous; transport.CloseIdleConnections() })
	for _, tc := range []struct {
		order, provider string
		episode         int
		id              int64
	}{
		{"tmdb_aired", "tmdb", 2, 59945},
		{"tvdb_aired", "tvdb", 2, 7831897},
		{"tvdb_dvd", "tvdb", 1, 389374},
	} {
		t.Run(tc.order, func(t *testing.T) {
			ctx := t.Context()
			path := fmt.Sprintf("Example/Example S01E%02d.mkv", tc.episode)
			st, s, lib, _ := libraryFixture(t, "shows", map[string]string{path: "episode"})
			if err := s.scan(ctx, lib); err != nil {
				t.Fatal(err)
			}
			shows, _, err := st.ListItems(ctx, store.ItemQuery{LibraryID: lib, Kind: "series"})
			if err != nil || len(shows) != 1 {
				t.Fatalf("shows=%v err=%v", shows, err)
			}
			show := shows[0].ID
			items, err := st.Children(ctx, show)
			if err != nil || len(items) != 1 {
				t.Fatalf("episodes=%v err=%v", items, err)
			}
			id := items[0].ID
			if tc.order == "tmdb_aired" {
				// Seed the scalar cross-reference written before aired IDs were preferred.
				if err := st.RekeyItem(ctx, id, episodeKey(show, "tmdb", 59945)); err != nil {
					t.Fatal(err)
				}
				legacy := &store.Item{ID: id, Title: "Sanctuary for All (2)", TMDBID: 59945, TVDBID: 389374, MetadataState: "matched"}
				if err := st.UpdateMetadata(ctx, legacy); err != nil {
					t.Fatal(err)
				}
			}
			if err := st.SetSourceOrdering(ctx, show, tc.order); err != nil {
				t.Fatal(err)
			}
			if err := st.AdoptIDs(ctx, show, 303, 404, ""); err != nil {
				t.Fatal(err)
			}
			user, err := st.CreateUser(ctx, "Viewer", true, "blue", "", "")
			if err != nil {
				t.Fatal(err)
			}
			if err := st.SetPlayed(ctx, user.ID, []string{id}, true); err != nil {
				t.Fatal(err)
			}
			s.tmdb, s.tvdb = metadata.NewTMDB("fixture"), metadata.NewTVDB("fixture")
			library, err := st.GetLibrary(ctx, lib)
			if err != nil {
				t.Fatal(err)
			}
			for range 2 {
				if err := s.RefreshSeries(ctx, library, show, false, nil); err != nil {
					t.Fatal(err)
				}
				key := episodeKey(show, tc.provider, tc.id)
				got, err := st.GetItemByKey(ctx, lib, key)
				if err != nil || got == nil || got.ID != id || got.TMDBID != 59945 || got.TVDBID != 7831897 {
					t.Fatalf("source key %s lost its item or aired IDs: %+v, %v", key, got, err)
				}
				catalog, err := st.WatchSyncCatalog(ctx, user.ID, store.Access{}, false)
				if err != nil || len(catalog) != 1 || catalog[0].ID != id || !catalog[0].Played ||
					!reflect.DeepEqual(catalog[0].Aliases.TVDB, []int64{389374}) {
					t.Fatalf("stored watch sync catalog=%+v, err=%v", catalog, err)
				}
				for _, tvdb := range []int64{7831897, 389374} {
					remote := []importer.SyncTitle{{ID: "remote", Ref: store.ImportRef{Kind: "episode", TMDB: 59945, TVDB: tvdb}}}
					if matched := importer.MatchSyncTitles(catalog, remote, nil); len(matched) != 1 {
						t.Fatalf("TVDB %d did not match %+v", tvdb, catalog[0])
					}
				}
				if imported, err := st.FindImported(ctx, store.ImportRef{Kind: "episode", TVDB: 389374}); err != nil || imported != id {
					t.Fatalf("one-time import could not resolve the alias: %s %v", imported, err)
				}
				if ok, err := st.RecheckWatchSyncItem(ctx, user.ID, store.Access{}, catalog[0], false); err != nil || !ok {
					t.Fatalf("stored alias could not be rechecked: %v %v", ok, err)
				}
				catalog[0].Aliases.TVDB = nil
				if ok, err := st.RecheckWatchSyncItem(ctx, user.ID, store.Access{}, catalog[0], false); err != nil || ok {
					t.Fatalf("changed alias was not detected: %v %v", ok, err)
				}
			}
		})
	}
}

func TestAiredEpisodeAliasesExcludeAmbiguousOrDifferentCuts(t *testing.T) {
	episode := func(id int64, title string, runtime int) metadata.Entry {
		return metadata.Entry{Episode: &metadata.Episode{ID: id, Title: title, RuntimeMin: runtime, AirDate: "2008-10-03"}}
	}
	orders := []metadata.Ordering{
		{Source: "tvdb_aired", Entries: []metadata.Entry{episode(100, "Part 2", 46), episode(101, "Double", 45), episode(102, "Double", 45), episode(103, "TBA", 45)}},
		{Source: "tvdb_dvd", Entries: []metadata.Entry{episode(1, "Part 2", 46), episode(2, "Double", 45), episode(3, "TBA", 45)}},
		{Source: "tvdb_alternate", Entries: []metadata.Entry{episode(4, "Part 2", 90)}},
	}
	got := airedEpisodeIDs(orders, "tvdb")
	if !reflect.DeepEqual(got.aliases, map[int64][]int64{100: {1}}) {
		t.Fatalf("unexpected alias groups: %+v", got)
	}
}
