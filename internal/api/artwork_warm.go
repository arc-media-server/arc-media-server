package api

import (
	"context"
	"net/http"
	"strings"

	"ams/internal/artwork"
	"ams/internal/metadata"
	"ams/internal/store"
)

const artworkWarmHeader = "X-Arc-Artwork-Warm"

// warmVisibleArtwork prepares the first visible cards in an opted-in metadata response.
// Artwork comes exclusively from the authorized items already selected for that response.
func (s *Server) warmVisibleArtwork(r *http.Request, items []itemDTO, episodes *episodeContexts) {
	const visibleCards = 6
	hint := strings.Fields(r.Header.Get(artworkWarmHeader))
	if s.artwork == nil || len(items) == 0 || len(hint) != 3 {
		return
	}
	style := hint[0]
	if style != "poster" && style != "thumb" && style != "backdrop" {
		return
	}
	width, height := artwork.Dimension(hint[1]), artwork.Dimension(hint[2])
	if width == 0 || width > 1280 || height == 0 || height > 1080 {
		return
	}
	if !s.artworkWarmBusy.CompareAndSwap(false, true) {
		return
	}
	sources := make([]artwork.CardSource, 0, min(visibleCards, len(items)))
	for _, item := range items[:min(visibleCards, len(items))] {
		var series *store.Item
		if episodes != nil {
			series = episodes.cached[item.ParentID].series
		}
		if source := warmCardSource(item, series, style); source.URL != "" {
			sources = append(sources, source)
		}
	}
	if len(sources) != 0 && s.launchWork(func(ctx context.Context) {
		defer s.artworkWarmBusy.Store(false)
		s.artwork.WarmCards(ctx, sources, width, height)
	}) {
		return
	}
	s.artworkWarmBusy.Store(false)
}

func warmCardSource(item itemDTO, series *store.Item, style string) artwork.CardSource {
	it, typ := &item.Item, "primary"
	preferFull := false
	if style == "poster" {
		if series != nil {
			it = series
		}
	} else if series != nil && item.Images["series_backdrop"] != "" {
		it, typ = series, "backdrop"
	} else if item.Kind != "episode" || style == "backdrop" {
		if item.Images["backdrop"] != "" {
			typ = "backdrop"
			preferFull = style == "backdrop"
		}
	}
	path, local := imagePaths(it, typ)
	if local != "" || path == "" || strings.HasPrefix(path, metadata.UploadPrefix) {
		return artwork.CardSource{}
	}
	src := artwork.CardSource{URL: artwork.Source(it.Kind, typ, path)}
	if typ == "backdrop" {
		src.FullURL = artwork.FullSource(it.Kind, path)
		if preferFull && src.FullURL != "" {
			src = artwork.CardSource{URL: src.FullURL}
		}
	}
	return src
}
