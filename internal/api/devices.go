package api

import (
	"crypto/rand"
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"time"

	"ams/internal/auth"
)

// Apps sign in with a token in the Authorization header. A TV, where typing a password is a
// chore, gets one with a code instead, as with plex.tv/link: the TV shows a short code, someone
// enters it in the web app (Profiles menu > Link a Device, or /link), and the TV is signed in.

// linkLife is how long a TV's code works.
const linkLife = 10 * time.Minute

type linkRequest struct {
	code      string
	device    string
	client    string // canonical client IP, never caller-provided forwarding metadata
	expires   time.Time
	token     string // set once approved, until the TV collects it
	approving bool
}

type linkCodes struct {
	mu     sync.Mutex
	byPoll map[string]*linkRequest
}

// Codes leave out letters and digits that are easy to mix up (0/O, 1/I/L).
const codeAlphabet = "ABCDEFGHJKMNPQRSTUVWXYZ23456789"

func newCode() string {
	b := make([]byte, 4)
	rand.Read(b)
	for i := range b {
		b[i] = codeAlphabet[int(b[i])%len(codeAlphabet)]
	}
	return string(b)
}

func (l *linkCodes) add(device, client string) (code, poll string, ok bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.byPoll == nil {
		l.byPoll = map[string]*linkRequest{}
	}
	for p, req := range l.byPoll {
		if !req.approving && !time.Now().Before(req.expires) {
			delete(l.byPoll, p)
		}
	}
	clientSlots := 0
	for _, req := range l.byPoll {
		if req.client == client {
			clientSlots++
		}
	}
	if len(l.byPoll) >= 100 || clientSlots >= 5 {
		return "", "", false
	}
	for {
		code = newCode()
		taken := false
		for _, req := range l.byPoll {
			taken = taken || req.code == code
		}
		if !taken {
			break
		}
	}
	poll, _ = auth.NewToken()
	l.byPoll[poll] = &linkRequest{code: code, device: device, client: client, expires: time.Now().Add(linkLife)}
	return code, poll, true
}

// reserve allows only one approver to create a session for this code.
func (l *linkCodes) reserve(code string) *linkRequest {
	l.mu.Lock()
	defer l.mu.Unlock()
	code = strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(code), " ", ""))
	for _, req := range l.byPoll {
		if req.code == code && req.token == "" && !req.approving && time.Now().Before(req.expires) {
			req.approving = true
			return req
		}
	}
	return nil
}

// finish makes the session available to the TV or releases the reservation for a retry.
func (l *linkCodes) finish(req *linkRequest, token string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	req.approving = false
	if token != "" {
		req.token = token
		req.expires = time.Now().Add(linkLife)
	}
}

// startLink: POST /api/auth/link {"device"} (anyone) gives a TV a code to show, and a poll token
// to ask with whether it's been approved.
func (s *Server) startLink(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Device string `json:"device"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&body); err != nil || strings.TrimSpace(body.Device) == "" {
		writeError(w, http.StatusBadRequest, `send {"device": "a name for this device"}`)
		return
	}
	device := strings.TrimSpace(body.Device)
	if len(device) > 256 {
		writeError(w, http.StatusBadRequest, "device name is too long")
		return
	}
	code, poll, ok := s.links.add(device, clientIP(r))
	if !ok {
		writeError(w, http.StatusTooManyRequests, "too many devices are waiting to be linked; try again in a few minutes")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"code": code, "poll": poll, "expires_in": int(linkLife.Seconds())})
}

// pollLink: GET /api/auth/link/{poll} (anyone) answers 202 while the code waits, then once with
// {"token"} after it's approved; 404 when it has run out.
func (s *Server) pollLink(w http.ResponseWriter, r *http.Request) {
	s.links.mu.Lock()
	req := s.links.byPoll[r.PathValue("poll")]
	valid := req != nil && (req.approving || time.Now().Before(req.expires))
	token := ""
	if valid {
		token = req.token
	}
	if req != nil && (token != "" || !valid) {
		delete(s.links.byPoll, r.PathValue("poll"))
	}
	s.links.mu.Unlock()
	switch {
	case !valid:
		writeError(w, http.StatusNotFound, "this code has run out; ask for a new one")
	case token == "":
		writeJSON(w, http.StatusAccepted, map[string]string{"status": "waiting"})
	default:
		writeJSON(w, http.StatusOK, map[string]string{"token": token})
	}
}

// approveLink: POST /api/auth/link/approve {"code"} signs the TV showing the code in, as this
// household (it then picks a profile) or, for a friend, as them. The household needs the password
// to have been used here (or the admin profile), so someone at home without it can't give a device
// a sign-in that works away from home.
func (s *Server) approveLink(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Code string `json:"code"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	s.approveDevice(w, r, body.Code, "")
}

// approveProfileLink: POST /api/auth/link/approve-profile {"code","profile_id"} (admin)
// links a device to one non-admin household profile. The TV unlocks it with the PIN if set.
func (s *Server) approveProfileLink(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Code      string `json:"code"`
		ProfileID string `json:"profile_id"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&body); err != nil || body.Code == "" || body.ProfileID == "" {
		writeError(w, http.StatusBadRequest, "provide a code and household profile")
		return
	}
	s.approveDevice(w, r, body.Code, body.ProfileID)
}

func (s *Server) approveDevice(w http.ResponseWriter, r *http.Request, code, boundProfileID string) {
	key := "link:" + clientIP(r)
	if !s.limiter.Attempt(key) {
		writeError(w, http.StatusTooManyRequests, auth.ErrTooManyAttempts.Error())
		return
	}
	se, ok := s.readSession(w, r)
	if !ok {
		return
	}
	u := currentUser(r)
	if se == nil || se.UserID != u.ID || se.BoundProfileID != "" ||
		(boundProfileID != "" && !u.IsAdmin) {
		writeError(w, http.StatusForbidden, "this sign-in cannot link a device")
		return
	}
	if se.Via != "friend" && se.Via != "password" && !u.IsAdmin {
		writeError(w, http.StatusForbidden, "sign in with the password first (Sign Out, then sign in) to link a device")
		return
	}
	req := s.links.reserve(code)
	if req == nil {
		writeError(w, http.StatusNotFound, "that code isn't right, or has run out")
		return
	}
	token := ""
	defer func() { s.links.finish(req, token) }()
	if boundProfileID != "" {
		raw, hash := auth.NewToken()
		created, err := s.store.CreateBoundSession(r.Context(), hash, boundProfileID, r.UserAgent(), utf8BytePrefix(req.device, 80))
		if err != nil {
			s.fail(w, err)
			return
		}
		if !created {
			writeError(w, http.StatusNotFound, "no such household profile")
			return
		}
		token = raw
	} else {
		userID, via := "", "password"
		if se.Via == "friend" {
			userID, via = u.ID, "friend"
		}
		raw, err := s.deviceSession(r, userID, via, req.device)
		if err != nil {
			s.fail(w, err)
			return
		}
		token = raw
	}
	s.limiter.Succeed(key)
	s.log.Info("device linked", "device", req.device, "by", u.Name, "profile_bound", boundProfileID != "")
	writeJSON(w, http.StatusOK, map[string]string{"device": req.device})
}

// listDevices: GET /api/devices (admin) lists the signed-in browsers and apps.
func (s *Server) listDevices(w http.ResponseWriter, r *http.Request) {
	list, err := s.store.ListSessions(r.Context())
	if err != nil {
		s.fail(w, err)
		return
	}
	current := currentSession(r)
	out := make([]map[string]any, 0, len(list))
	for _, si := range list {
		out = append(out, map[string]any{"id": si.TokenHash, "device": si.Device, "user_agent": si.UserAgent, "via": si.Via,
			"profile": si.UserName, "created_at": si.CreatedAt, "last_seen_at": si.LastSeen, "this_device": si.TokenHash == current, "is_tool": si.IsTool})
	}
	writeJSON(w, http.StatusOK, out)
}

// signOutDevice: DELETE /api/devices/{id} (admin) signs a browser or app out.
func (s *Server) signOutDevice(w http.ResponseWriter, r *http.Request) {
	if err := s.store.DeleteSession(r.Context(), r.PathValue("id")); err != nil {
		s.fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
