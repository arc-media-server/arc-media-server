package api

import (
	"bytes"
	"compress/gzip"
	"mime"
	"net/http"
	"strings"
	"sync"
)

// compressMin is the smallest JSON answer worth compressing: below it gzip's own framing and the
// work cost more than the bytes saved.
const compressMin = 1024

var gzipWriters = sync.Pool{New: func() any {
	w, _ := gzip.NewWriterLevel(nil, gzip.BestSpeed)
	return w
}}

// compressJSON gzips JSON answers for clients that accept it (browsers, and apps that ask), as
// Plex and Jellyfin do. Lists of titles are repetitive text and shrink several times over. Only
// application/json is touched: artwork, media, downloads, subtitles and event streams pass
// through unchanged.
func compressJSON(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodHead || !acceptsGzip(r.Header.Get("Accept-Encoding")) {
			next.ServeHTTP(w, r)
			return
		}
		cw := &compressWriter{ResponseWriter: w}
		defer cw.finish()
		next.ServeHTTP(cw, r)
	})
}

func acceptsGzip(header string) bool {
	for _, part := range strings.Split(header, ",") {
		name, params, _ := strings.Cut(strings.TrimSpace(part), ";")
		if !strings.EqualFold(strings.TrimSpace(name), "gzip") {
			continue
		}
		q := strings.ReplaceAll(strings.TrimSpace(params), " ", "")
		return q != "q=0" && q != "q=0.0" && q != "q=0.00" && q != "q=0.000"
	}
	return false
}

type compressWriter struct {
	http.ResponseWriter
	status   int
	decided  bool // WriteHeader has been seen
	eligible bool
	buf      bytes.Buffer
	gz       *gzip.Writer
	sent     bool // the header has gone to the client
}

// Unwrap lets http.ResponseController and the request log reach the writer underneath.
func (c *compressWriter) Unwrap() http.ResponseWriter { return c.ResponseWriter }

func (c *compressWriter) WriteHeader(code int) {
	if c.decided {
		return
	}
	c.decided = true
	c.status = code
	h := c.Header()
	mediaType, _, _ := mime.ParseMediaType(h.Get("Content-Type"))
	c.eligible = mediaType == "application/json" && h.Get("Content-Encoding") == "" &&
		code != http.StatusNoContent && code != http.StatusNotModified && code >= 200
	if c.eligible {
		h.Add("Vary", "Accept-Encoding")
		return // wait for the body: small answers go out as they are
	}
	c.sent = true
	c.ResponseWriter.WriteHeader(code)
}

func (c *compressWriter) Write(b []byte) (int, error) {
	if !c.decided {
		c.WriteHeader(http.StatusOK)
	}
	switch {
	case c.gz != nil:
		return c.gz.Write(b)
	case !c.eligible:
		return c.ResponseWriter.Write(b)
	}
	c.buf.Write(b)
	if c.buf.Len() >= compressMin {
		if err := c.startGzip(); err != nil {
			return 0, err
		}
	}
	return len(b), nil
}

func (c *compressWriter) startGzip() error {
	h := c.Header()
	h.Del("Content-Length")
	h.Set("Content-Encoding", "gzip")
	c.sent = true
	c.ResponseWriter.WriteHeader(c.status)
	c.gz = gzipWriters.Get().(*gzip.Writer)
	c.gz.Reset(c.ResponseWriter)
	_, err := c.gz.Write(c.buf.Bytes())
	c.buf.Reset()
	return err
}

// Flush sends what's buffered (compressing it if the answer is JSON) and flushes the connection.
func (c *compressWriter) Flush() {
	if c.eligible && c.gz == nil && c.buf.Len() > 0 {
		_ = c.startGzip()
	}
	if c.gz != nil {
		_ = c.gz.Flush()
	}
	_ = http.NewResponseController(c.ResponseWriter).Flush()
}

func (c *compressWriter) finish() {
	if c.gz != nil {
		_ = c.gz.Close()
		c.gz.Reset(nil)
		gzipWriters.Put(c.gz)
		c.gz = nil
		return
	}
	if c.eligible && !c.sent {
		c.sent = true
		c.ResponseWriter.WriteHeader(c.status)
		_, _ = c.ResponseWriter.Write(c.buf.Bytes())
	}
}
