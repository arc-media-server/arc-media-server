package api

import (
	"bytes"
	"context"
	"log/slog"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

func TestLibraryPageTimingRetainsSlowRequestWithoutDetailedLogging(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var output bytes.Buffer
		server := &Server{log: slog.New(slog.NewTextHandler(&output, nil))}
		req := httptest.NewRequest("GET", "/api/v1/items?token=must-not-log", nil)
		req = req.WithContext(context.WithValue(req.Context(), correlationKey{}, uint64(42)))

		started := time.Now()
		fast := libraryPageTiming{started: started, previous: started}
		fast.mark("catalog_ms")
		fast.log(server, req, 7, 24)
		if output.Len() != 0 {
			t.Fatal("fast request was logged with detailed logging off")
		}

		slow := libraryPageTiming{started: started, previous: started}
		time.Sleep(5 * time.Second)
		slow.mark("catalog_ms")
		time.Sleep(25 * time.Millisecond)
		slow.mark("response_ms")
		slow.log(server, req, 7, 24)
		for _, field := range []string{"level=WARN", "request_id=42", "library_id=7", "catalog_ms=5000", "response_ms=25", "total_ms=5025"} {
			if !strings.Contains(output.String(), field) {
				t.Errorf("missing %q in %s", field, output.String())
			}
		}
		if strings.Contains(output.String(), "must-not-log") {
			t.Fatal("query leaked into diagnostics")
		}
	})
}
