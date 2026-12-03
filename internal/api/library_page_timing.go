package api

import (
	"log/slog"
	"net/http"
	"time"
)

// Keep the breakdown for the first page only. A slow result is retained even
// when detailed logging is off, so it can be matched to the client's request ID.
type libraryPageTiming struct {
	started, previous time.Time
	stages            []slog.Attr
}

func (t *libraryPageTiming) mark(stage string) {
	if t.started.IsZero() {
		return
	}
	now := time.Now()
	t.stages = append(t.stages, slog.Int64(stage, now.Sub(t.previous).Milliseconds()))
	t.previous = now
}

func (t *libraryPageTiming) log(s *Server, r *http.Request, libraryID int64, count int) {
	if t.started.IsZero() || r.Context().Err() != nil {
		return
	}
	duration := t.previous.Sub(t.started)
	level := slog.LevelDebug
	if duration >= 2*time.Second && s.requests.allowWarning() {
		level = slog.LevelWarn
	}
	if !s.log.Enabled(r.Context(), level) {
		return
	}
	id, _ := r.Context().Value(correlationKey{}).(uint64)
	attrs := append(t.stages, slog.Uint64("request_id", id), slog.Int64("library_id", libraryID),
		slog.Int("items", count), slog.Int64("total_ms", duration.Milliseconds()))
	s.log.LogAttrs(r.Context(), level, "library first page timing", attrs...)
}
