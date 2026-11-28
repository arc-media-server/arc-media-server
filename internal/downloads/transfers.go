package downloads

import (
	"sync"
	"sync/atomic"
	"time"

	"ams/internal/store"
)

type transferControl struct {
	mu       sync.Mutex
	owners   map[string]*activeTransfer
	outcomes map[string]time.Time
}

type activeTransfer struct {
	download *store.Download
	length   int64
	sent     atomic.Int64
}

// BeginTransfer bounds live requests independently of playback slots. The request owns release.
// mediaBytes is the response length for media, or zero for artwork and captions.
func (m *Manager) BeginTransfer(d *store.Download, mediaBytes int64) (report func(int64), release func(), admitted bool) {
	c := &m.transfers
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.owners == nil {
		c.owners = map[string]*activeTransfer{}
	}
	key := d.UserID + ":" + d.SessionHash
	if c.owners[key] != nil || len(c.owners) >= 4 {
		return nil, nil, false
	}
	entry := &activeTransfer{download: d, length: mediaBytes}
	c.owners[key] = entry
	var once sync.Once
	return entry.sent.Store, func() { once.Do(func() { c.mu.Lock(); delete(c.owners, key); c.mu.Unlock() }) }, true
}

// TransferOutcome bounds successful/failed range diagnostics to one per record per minute;
// expected interruptions stay debug-only. No provenance or owner/session values are logged.
func (m *Manager) TransferOutcome(id string, bytes int64, took time.Duration, reason string) {
	if reason == "cancelled" || reason == "revoked" {
		m.log.Debug("download transfer interrupted", "download_id", id, "reason_code", reason)
		return
	}
	c := &m.transfers
	c.mu.Lock()
	now := time.Now()
	if c.outcomes == nil {
		c.outcomes = map[string]time.Time{}
	}
	if until := c.outcomes[id]; now.Before(until) {
		c.mu.Unlock()
		return
	}
	if len(c.outcomes) >= 256 {
		for k, until := range c.outcomes {
			if !now.Before(until) {
				delete(c.outcomes, k)
			}
		}
	}
	if len(c.outcomes) >= 256 {
		c.mu.Unlock()
		return
	}
	c.outcomes[id] = now.Add(time.Minute)
	c.mu.Unlock()
	if reason != "" {
		m.log.Warn("download transfer unavailable", "download_id", id, "reason_code", reason, "took", took)
		return
	}
	m.log.Info("download transfer finished", "download_id", id, "bytes", bytes, "took", took)
}
