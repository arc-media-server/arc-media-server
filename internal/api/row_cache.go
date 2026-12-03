package api

import (
	"bytes"
	"container/list"
	"fmt"
	"maps"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"ams/internal/events"
)

// The row cache keeps the answers to the requests that fill Home's rows and a library's
// Recommended page (Continue Watching, Up Next, Recently Added, the watchlist, item lists,
// collections, Recommended), per profile, so opening Home again doesn't work them all out again.
//
// An answer is kept until something it may show changes. That's the same change hints the apps
// get (/api/events): a profile hint clears that profile's answers; a library hint clears that
// library's answers and those spanning every library; any other hint, or a gap in the hints,
// clears everything. Hints are published only after the change is saved, and an answer worked
// out while a hint arrived isn't kept, so a kept answer is never older than the last hint. While a
// change is being saved, answers are worked out afresh and not kept: an app may ask again as soon
// as it has the change's answer, a moment before its hint is published. Arc
// also forgets answers after a few minutes (for changes nothing hints, such as an episode's air
// date passing) and at midnight UTC (rows that change daily).
const (
	rowCacheTTL      = 10 * time.Minute
	rowCacheBytes    = 32 << 20 // all answers together
	rowCacheMaxEntry = 2 << 20  // one answer; larger ones aren't kept
)

// Hints that change nothing a row shows.
var rowCacheIgnored = map[string]bool{"sessions": true, "activity": true, "maintenance": true,
	"playback": true, "watch_together": true, "optimized": true, "previews": true, "markers": true}

type rowStamp struct{ all, library, profile, writes uint64 }

type rowEntry struct {
	key     string
	stamp   rowStamp
	library int64
	profile string
	kept    time.Time
	header  http.Header
	body    []byte
}

type rowCache struct {
	hub *events.Hub
	now func() time.Time

	mu        sync.Mutex
	cursor    string
	all       uint64           // every answer
	anyLib    uint64           // answers spanning every library: any library changed
	libraries map[int64]uint64 // answers about one library
	profiles  map[string]uint64
	saving    int    // changes being saved now: nothing is served or kept
	writes    uint64 // changes started or finished
	entries   map[string]*list.Element
	order     *list.List // most recently used first
	bytes     int
}

func newRowCache(hub *events.Hub) *rowCache {
	c := &rowCache{hub: hub, now: time.Now, libraries: map[int64]uint64{}, profiles: map[string]uint64{},
		entries: map[string]*list.Element{}, order: list.New()}
	_, c.cursor, _ = hub.Read("")
	return c
}

// syncLocked takes in the hints published since it last looked.
func (c *rowCache) syncLocked() {
	batch, next, reset := c.hub.Read(c.cursor)
	c.cursor = next
	if reset {
		c.all++
		return
	}
	for _, e := range batch {
		switch {
		case rowCacheIgnored[e.Topic]:
		case e.UserID != "":
			c.profiles[e.UserID]++
		case e.LibraryID != 0:
			c.libraries[e.LibraryID]++
			c.anyLib++
		default:
			c.all++
		}
	}
}

func (c *rowCache) stampLocked(library int64, profile string) rowStamp {
	lib := c.anyLib
	if library != 0 {
		lib = c.libraries[library]
	}
	return rowStamp{c.all, lib, c.profiles[profile], c.writes}
}

// begin and end bracket a request that may change rows, from before it saves until after its
// hint is published.
func (c *rowCache) begin() {
	c.mu.Lock()
	c.saving++
	c.writes++
	c.mu.Unlock()
}

func (c *rowCache) end() {
	c.mu.Lock()
	c.saving--
	c.writes++
	c.mu.Unlock()
}

func (c *rowCache) get(key string, library int64, profile string) (*rowEntry, rowStamp, string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.syncLocked()
	stamp := c.stampLocked(library, profile)
	if c.saving > 0 {
		return nil, stamp, "bypass"
	}
	el, ok := c.entries[key]
	if !ok {
		return nil, stamp, "miss"
	}
	e := el.Value.(*rowEntry)
	if e.stamp != stamp || c.now().Sub(e.kept) >= rowCacheTTL {
		c.removeLocked(el)
		return nil, stamp, "miss"
	}
	c.order.MoveToFront(el)
	return e, stamp, "hit"
}

// put keeps an answer worked out from stamp, unless a hint arrived or a change was saved meanwhile.
func (c *rowCache) put(e *rowEntry) {
	if len(e.body) > rowCacheMaxEntry {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.syncLocked()
	if c.stampLocked(e.library, e.profile) != e.stamp {
		return
	}
	if el, ok := c.entries[e.key]; ok {
		c.removeLocked(el)
	}
	e.kept = c.now()
	c.entries[e.key] = c.order.PushFront(e)
	c.bytes += len(e.body)
	for c.bytes > rowCacheBytes {
		c.removeLocked(c.order.Back())
	}
}

func (c *rowCache) removeLocked(el *list.Element) {
	e := c.order.Remove(el).(*rowEntry)
	delete(c.entries, e.key)
	c.bytes -= len(e.body)
}

// rowCapture holds a handler's answer so it can be kept, then sent.
type rowCapture struct {
	http.ResponseWriter
	header http.Header
	status int
	body   bytes.Buffer
}

func (w *rowCapture) Header() http.Header         { return w.header }
func (w *rowCapture) WriteHeader(status int)      { w.status = status }
func (w *rowCapture) Write(b []byte) (int, error) { return w.body.Write(b) }
func (w *rowCapture) Unwrap() http.ResponseWriter { return w.ResponseWriter }

// cachedRows serves a row request from the row cache, working it out (and keeping it) when it
// isn't there. Goes inside s.signedIn: answers are per profile and its access.
func (s *Server) cachedRows(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		rec := responseRecorder(w)
		if s.rows == nil || r.Method != http.MethodGet {
			if rec != nil {
				rec.rowCache = "bypass"
			}
			next(w, r)
			return
		}
		profile := currentUserID(r)
		library, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
		if !strings.HasPrefix(r.URL.Path, "/api/libraries/") {
			library, _ = strconv.ParseInt(r.URL.Query().Get("library_id"), 10, 64)
		}
		day := s.rows.now().UTC().Format(time.DateOnly)
		key := fmt.Sprintf("%s\x00%+v\x00%s\x00%s?%s", profile, access(r), day, r.URL.Path, r.URL.RawQuery)
		hit, stamp, result := s.rows.get(key, library, profile)
		if rec != nil {
			rec.rowCache = result
		}
		if hit != nil {
			maps.Copy(w.Header(), hit.header)
			w.WriteHeader(http.StatusOK)
			w.Write(hit.body)
			return
		}
		capture := &rowCapture{ResponseWriter: w, header: w.Header().Clone(), status: http.StatusOK}
		next(capture, r)
		maps.Copy(w.Header(), capture.header)
		w.WriteHeader(capture.status)
		w.Write(capture.body.Bytes())
		if capture.status == http.StatusOK && r.Context().Err() == nil {
			header := http.Header{}
			for _, name := range []string{"Content-Type", "Cache-Control"} {
				if v := capture.header.Values(name); len(v) > 0 {
					header[name] = v
				}
			}
			s.rows.put(&rowEntry{key: key, stamp: stamp, library: library, profile: profile, header: header,
				body: bytes.Clone(capture.body.Bytes())})
		}
	}
}
