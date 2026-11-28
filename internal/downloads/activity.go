package downloads

import (
	"slices"
	"strings"

	"ams/internal/store"
)

type ActiveDownload struct {
	Download      *store.Download
	Progress      *int
	TransferBytes int64
	SentBytes     int64
}

// ActiveDownloads snapshots the worker and current media responses without holding the
// transfer lock during database lookups or serialization.
func (m *Manager) ActiveDownloads() []ActiveDownload {
	c := &m.transfers
	c.mu.Lock()
	out := make([]ActiveDownload, 0, len(c.owners)+1)
	for _, active := range c.owners {
		if active.length > 0 {
			out = append(out, ActiveDownload{
				Download: active.download, TransferBytes: active.length, SentBytes: active.sent.Load(),
			})
		}
	}
	c.mu.Unlock()
	// Keep layout stable as the Dashboard polls.
	slices.SortFunc(out, func(a, b ActiveDownload) int { return strings.Compare(a.Download.ID, b.Download.ID) })
	if d := m.preparing.Load(); d != nil && !slices.ContainsFunc(out, func(a ActiveDownload) bool { return a.Download.ID == d.ID }) {
		out = append(out, ActiveDownload{Download: d, Progress: m.ProgressPercent(d)})
	}
	return out
}
