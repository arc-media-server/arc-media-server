package api

import (
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"time"

	"ams/internal/auth"
)

const friendHandoffLife = 2 * time.Minute

type friendHandoff struct {
	browser string
	expires time.Time
}

type friendHandoffs struct {
	mu     sync.Mutex
	byHash map[string]friendHandoff
}

// Each browser has at most one pending code, and only its hash is retained.
func (h *friendHandoffs) issue(browser string, now time.Time) (string, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.byHash == nil {
		h.byHash = make(map[string]friendHandoff)
	}
	for hash, pending := range h.byHash {
		if pending.browser == browser || !now.Before(pending.expires) {
			delete(h.byHash, hash)
		}
	}
	if len(h.byHash) >= 1000 {
		return "", false
	}
	code, hash := auth.NewToken()
	h.byHash[hash] = friendHandoff{browser: browser, expires: now.Add(friendHandoffLife)}
	return code, true
}

func (h *friendHandoffs) take(code string, now time.Time) string {
	h.mu.Lock()
	defer h.mu.Unlock()
	hash := auth.HashToken(code)
	pending := h.byHash[hash]
	delete(h.byHash, hash)
	if !now.Before(pending.expires) {
		return ""
	}
	return pending.browser
}

type friendHandoffDTO struct {
	Code      string `json:"code"`
	ExpiresIn int    `json:"expires_in"`
}

// issueFriendHandoff: POST /api/auth/friend-handoff prepares a mobile app handoff for the
// current friend’s HTTPS browser session.
func (s *Server) issueFriendHandoff(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if !auth.IsHTTPS(r) {
		writeError(w, http.StatusBadRequest, "opening Arc from the browser requires HTTPS")
		return
	}
	cookie, err := r.Cookie(sessionCookie)
	browser := currentSession(r)
	if err != nil || browser != auth.HashToken(cookie.Value) || !currentUser(r).IsFriend {
		writeError(w, http.StatusForbidden, "sign in as a friend in your browser first")
		return
	}
	code, ok := s.friendHandoffs.issue(browser, time.Now())
	if !ok {
		writeError(w, http.StatusTooManyRequests, "try opening Arc again in a moment")
		return
	}
	writeJSON(w, http.StatusOK, friendHandoffDTO{Code: code, ExpiresIn: int(friendHandoffLife.Seconds())})
}

// claimFriendHandoff: POST /api/auth/friend-handoff/claim exchanges the one-use code for
// a device token on the same server. The browser session must still be valid.
func (s *Server) claimFriendHandoff(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if !auth.IsHTTPS(r) {
		writeError(w, http.StatusBadRequest, "opening Arc from the browser requires HTTPS")
		return
	}
	var body struct {
		Code   string `json:"code"`
		Device string `json:"device"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&body); err != nil ||
		len(body.Code) != 43 || strings.TrimSpace(body.Device) == "" || len(body.Device) > 256 {
		writeError(w, http.StatusBadRequest, "provide a handoff code and device name")
		return
	}
	browser := s.friendHandoffs.take(body.Code, time.Now())
	const unavailable = "this app link has expired or been used; open Arc again from your browser"
	if browser == "" {
		writeError(w, http.StatusNotFound, unavailable)
		return
	}

	token, hash := auth.NewToken()
	created, err := s.store.CreateFriendHandoffSession(r.Context(), browser, hash, r.UserAgent(), utf8BytePrefix(strings.TrimSpace(body.Device), 80))
	if err != nil {
		s.fail(w, err)
		return
	}
	if !created {
		writeError(w, http.StatusNotFound, unavailable)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"token": token})
}
