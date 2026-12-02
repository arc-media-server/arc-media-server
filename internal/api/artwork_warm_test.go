package api

import (
	"bytes"
	"fmt"
	"image"
	"image/jpeg"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"ams/internal/artwork"
	"ams/internal/store"
)

func TestWarmVisibleArtworkLimitsWorkToFirstSixCards(t *testing.T) {
	dir := t.TempDir()
	var workers sync.WaitGroup
	s := &Server{artwork: artwork.New(dir, slog.New(slog.DiscardHandler)), workers: &workers, workContext: t.Context()}
	var jpegBytes bytes.Buffer
	if err := jpeg.Encode(&jpegBytes, image.NewRGBA(image.Rect(0, 0, 500, 750)), nil); err != nil {
		t.Fatal(err)
	}
	var items []itemDTO
	var variants []string
	for i := range 8 {
		poster := fmt.Sprintf("/%d.jpg", i)
		key := artwork.Key(artwork.Source("movie", "primary", poster))
		if err := os.MkdirAll(filepath.Join(dir, key[:2]), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, key[:2], key), jpegBytes.Bytes(), 0o600); err != nil {
			t.Fatal(err)
		}
		items = append(items, toDTO(store.Item{ID: fmt.Sprint(i), Kind: "movie", PosterPath: poster}))
		variants = append(variants, filepath.Join(dir, "sized", "320", key[:2], key))
	}
	r := httptest.NewRequest(http.MethodGet, "/api/v1/items", nil)
	for _, hint := range []string{"", "poster 1281 366", "https://example.org/image.jpg 244 366"} {
		r.Header.Set(artworkWarmHeader, hint)
		s.warmVisibleArtwork(r, items, nil)
		workers.Wait()
		if _, err := os.Stat(variants[0]); !os.IsNotExist(err) {
			t.Fatalf("invalid or absent hint %q warmed artwork: %v", hint, err)
		}
	}

	r.Header.Set(artworkWarmHeader, "poster 244 366")
	s.warmVisibleArtwork(r, items, nil)
	workers.Wait()
	for i, path := range variants {
		_, err := os.Stat(path)
		if i < 6 && err != nil || i >= 6 && !os.IsNotExist(err) {
			t.Errorf("unexpected warm-up result for card %d: %v", i, err)
		}
	}
}
