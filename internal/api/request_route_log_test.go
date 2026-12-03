package api

import (
	"bytes"
	"log/slog"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"ams/internal/settings"
	"ams/internal/store"
)

// The request log names the route each request matched, whether or not the answer is compressed
// (#597 put compression between the log and the router, and every request read "unmatched route",
// which also switched off slow-request warnings for the routes Arc watches).
func TestRequestLogNamesTheRoute(t *testing.T) {
	st, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "ams.db"), store.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	var logs bytes.Buffer
	h := New(Deps{Store: st, Log: slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug})),
		Settings: func() settings.Settings { return settings.Settings{} }})
	for _, accept := range []string{"", "gzip"} {
		logs.Reset()
		r := httptest.NewRequest("GET", "http://arc/api/v1/health", nil)
		r.Header.Set("Accept-Encoding", accept)
		h.ServeHTTP(httptest.NewRecorder(), r)
		if !strings.Contains(logs.String(), `route="GET /api/health"`) {
			t.Fatalf("Accept-Encoding %q: %s", accept, logs.String())
		}
	}
}
