package api

import (
	"bytes"
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCompressJSON(t *testing.T) {
	big := `{"items":"` + strings.Repeat("Interstellar ", 200) + `"}`
	h := compressJSON(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/big":
			w.Header().Set("Content-Type", "application/json")
			io.WriteString(w, big)
		case "/small":
			writeJSON(w, http.StatusOK, map[string]string{"ok": "yes"})
		case "/image":
			w.Header().Set("Content-Type", "image/jpeg")
			io.WriteString(w, big)
		}
	}))
	get := func(path, accept string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", path, nil)
		if accept != "" {
			r.Header.Set("Accept-Encoding", accept)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}

	w := get("/big", "gzip, deflate")
	if w.Header().Get("Content-Encoding") != "gzip" || w.Header().Get("Vary") != "Accept-Encoding" {
		t.Fatalf("big JSON not compressed: %v", w.Header())
	}
	if w.Body.Len() >= len(big)/4 {
		t.Fatalf("compressed to %d of %d bytes", w.Body.Len(), len(big))
	}
	zr, err := gzip.NewReader(bytes.NewReader(w.Body.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := io.ReadAll(zr); string(got) != big {
		t.Fatal("body changed by compression")
	}

	for _, c := range []struct{ path, accept string }{
		{"/big", ""}, {"/big", "gzip;q=0"}, {"/small", "gzip"}, {"/image", "gzip"},
	} {
		w := get(c.path, c.accept)
		if w.Header().Get("Content-Encoding") != "" {
			t.Fatalf("%s with %q compressed", c.path, c.accept)
		}
		if c.path == "/small" && !strings.Contains(w.Body.String(), `"ok":"yes"`) {
			t.Fatalf("small body lost: %q", w.Body.String())
		}
		if c.path != "/small" && w.Body.String() != big {
			t.Fatalf("%s body changed", c.path)
		}
	}
}
