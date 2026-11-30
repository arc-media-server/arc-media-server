package importer

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"ams/internal/store"
)

// SyncConnection is kept on the server. The source password and Plex cloud token are
// only needed by the import sign-in flow; sync needs the selected server's access token.
type SyncConnection struct {
	Base     string
	DeviceID string
	Token    string
	ServerID string
}

type SyncTitle struct {
	ID      string
	Title   string
	Ref     store.ImportRef
	Edition string
	Played  bool
	Resume  int64
}

type SyncSource interface {
	SyncServerID(context.Context) (string, error)
	SyncTitles(context.Context, string) ([]SyncTitle, error)
	SyncTitle(context.Context, string, string) (SyncTitle, error)
	SetSyncPlayed(context.Context, string, string, bool) error
}

// SyncClient keeps authenticated requests on the selected origin. In particular Plex
// tokens and Jellyfin's legacy auth header must never be forwarded by an HTTP redirect.
func SyncClient(base *http.Client) *http.Client {
	client := *base
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &client
}

// SyncAddress accepts a direct server address without embedded credentials,
// queries or fragments. The access token is sent independently in headers.
func SyncAddress(base string) (string, error) {
	base = strings.TrimRight(strings.TrimSpace(base), "/")
	if !strings.Contains(base, "://") {
		base = "http://" + base
	}
	u, err := url.Parse(base)
	if err != nil || u.Hostname() == "" || u.User != nil || u.ForceQuery || u.RawQuery != "" ||
		strings.Contains(base, "#") || (u.Scheme != "http" && u.Scheme != "https") {
		return "", errors.New("enter a direct HTTP or HTTPS server address without credentials, a query or a fragment")
	}
	return base, nil
}

func (p *Plex) SyncConnection() SyncConnection {
	return SyncConnection{Base: p.base, DeviceID: p.clientID, Token: p.token}
}

func (j *Jellyfin) SyncConnection() SyncConnection {
	return SyncConnection{Base: j.base, DeviceID: j.deviceID, Token: j.token}
}

func OpenSyncSource(client *http.Client, provider string, conn SyncConnection) SyncSource {
	if provider == "plex" {
		p := NewPlexDirect(client, conn.DeviceID, conn.Base, conn.Token)
		p.strictCatalog = true
		return p
	}
	return &Jellyfin{http: client, base: conn.Base, deviceID: conn.DeviceID, token: conn.Token}
}

func (p *Plex) SyncServerID(ctx context.Context) (string, error) {
	var res struct {
		MediaContainer struct {
			ID string `json:"machineIdentifier"`
		} `json:"MediaContainer"`
	}
	err := p.get(ctx, "/identity", nil, &res)
	return res.MediaContainer.ID, err
}

func (p *Plex) SyncTitles(ctx context.Context, _ string) ([]SyncTitle, error) {
	if err := p.load(ctx, func(string) {}); err != nil {
		return nil, err
	}
	out := make([]SyncTitle, 0, len(p.items))
	for id, it := range p.items {
		out = append(out, SyncTitle{ID: id, Title: it.title, Ref: it.ref, Edition: it.edition, Played: it.watch.Played, Resume: it.watch.PositionMS})
	}
	slices.SortFunc(out, func(a, b SyncTitle) int { return strings.Compare(a.ID, b.ID) })
	return out, nil
}

func (p *Plex) SyncTitle(ctx context.Context, _, id string) (SyncTitle, error) {
	items, err := p.list(ctx, "/library/metadata/"+url.PathEscape(id), url.Values{"includeGuids": {"1"}}, nil)
	if err != nil {
		return SyncTitle{}, err
	}
	if len(items) != 1 || items[0].RatingKey != id {
		return SyncTitle{}, errors.New("Plex title unavailable")
	}
	m := items[0]
	tmdb, tvdb, imdb, _, _ := m.ids()
	return SyncTitle{ID: id, Ref: store.ImportRef{Kind: m.Type, TMDB: tmdb, TVDB: tvdb, IMDB: imdb},
		Edition: m.Edition, Played: m.ViewCount > 0, Resume: m.ViewOffset}, nil
}

func (p *Plex) SetSyncPlayed(ctx context.Context, _, id string, played bool) error {
	action := "unscrobble"
	if played {
		action = "scrobble"
	}
	return p.get(ctx, "/:/"+action, url.Values{"key": {id}, "identifier": {"com.plexapp.plugins.library"}}, nil)
}

func (j *Jellyfin) SyncServerID(ctx context.Context) (string, error) {
	var res struct {
		ID string `json:"Id"`
	}
	err := j.do(ctx, http.MethodGet, "/System/Info", nil, nil, &res)
	return res.ID, err
}

func jellyfinSyncTitle(it jellyfinItem) SyncTitle {
	title, _ := it.listItem(nil)
	return SyncTitle{ID: it.ID, Title: title.Title, Ref: title.Ref, Played: it.UserData.Played,
		Resume: it.UserData.PlaybackPositionTicks / 10000}
}

func (j *Jellyfin) SyncTitles(ctx context.Context, user string) ([]SyncTitle, error) {
	items, err := j.pages(ctx, "/Users/"+url.PathEscape(user)+"/Items", url.Values{
		"Recursive": {"true"}, "IncludeItemTypes": {"Movie,Episode"}, "EnableUserData": {"true"}, "EnableTotalRecordCount": {"true"},
	})
	if err != nil {
		return nil, err
	}
	out := make([]SyncTitle, 0, len(items))
	for _, it := range items {
		if it.UserData != nil && (it.Type == "Movie" || it.Type == "Episode") {
			out = append(out, jellyfinSyncTitle(it))
		}
	}
	return out, nil
}

func (j *Jellyfin) SyncTitle(ctx context.Context, user, id string) (SyncTitle, error) {
	var it jellyfinItem
	if err := j.do(ctx, http.MethodGet, "/Users/"+url.PathEscape(user)+"/Items/"+url.PathEscape(id), nil, nil, &it); err != nil {
		return SyncTitle{}, err
	}
	if it.ID != id || it.UserData == nil {
		return SyncTitle{}, errors.New("Jellyfin title unavailable")
	}
	return jellyfinSyncTitle(it), nil
}

func (j *Jellyfin) SetSyncPlayed(ctx context.Context, user, id string, played bool) error {
	method := http.MethodDelete
	if played {
		method = http.MethodPost
	}
	return j.do(ctx, method, "/Users/"+url.PathEscape(user)+"/PlayedItems/"+url.PathEscape(id), nil, nil, nil)
}

// SyncIdentifiers are only direct provider IDs. A show's season and episode
// numbers can differ across servers when DVD or custom order is in use.
func SyncIdentifiers(ref store.ImportRef) map[string]string {
	ids := make(map[string]string, 3)
	if ref.TMDB > 0 {
		ids["tmdb"] = strconv.FormatInt(ref.TMDB, 10)
	}
	if ref.TVDB > 0 {
		ids["tvdb"] = strconv.FormatInt(ref.TVDB, 10)
	}
	if imdb := strings.ToLower(strings.TrimSpace(ref.IMDB)); strings.HasPrefix(imdb, "tt") && parseID(imdb[2:]) > 0 {
		ids["imdb"] = imdb
	}
	return ids
}
