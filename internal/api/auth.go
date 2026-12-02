package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"ams/internal/auth"
	"ams/internal/remote"
	"ams/internal/settings"
	"ams/internal/store"
)

const sessionCookie = "ams_session"

var regionRe = regexp.MustCompile(`^[A-Z]{2}$`)

// Profile colours a profile can have (matched by the web app).
var profileColors = map[string]bool{"violet": true, "blue": true, "teal": true, "green": true, "amber": true,
	"orange": true, "rose": true, "slate": true}

type ctxKey int

const (
	userKey ctxKey = iota
	sessionKey
	deviceKey
)

// currentDevice is the name an app gave itself when it signed in (e.g. "Living Room TV"), or "" for
// a browser.
func currentDevice(r *http.Request) string {
	d, _ := r.Context().Value(deviceKey).(string)
	return d
}

// currentSession identifies the signed-in browser or device (its session's token hash).
func currentSession(r *http.Request) string {
	h, _ := r.Context().Value(sessionKey).(string)
	return h
}

// currentUser is the profile making the request (set by signedIn).
func currentUser(r *http.Request) *store.User {
	u, _ := r.Context().Value(userKey).(*store.User)
	return u
}

// currentUserID is the profile's id, or "" (the server default) when there's none.
func currentUserID(r *http.Request) string {
	if u := currentUser(r); u != nil {
		return u.ID
	}
	return ""
}

// session finds the request's valid session, if any. A session started without the password only
// counts while the request still comes from the home network and that's still allowed.
func (s *Server) session(r *http.Request) (*store.Session, error) {
	token := requestToken(r)
	if token == "" {
		return nil, nil
	}
	se, err := s.store.GetSession(r.Context(), auth.HashToken(token))
	if err != nil {
		return nil, err
	}
	if se == nil {
		return nil, nil
	}
	if se.Via == "local" && !s.bypassApplies(r) {
		return nil, nil
	}
	if time.Since(time.Unix(se.LastSeen, 0)) > 5*time.Minute {
		s.store.RecordSessionUse(se.TokenHash)
	}
	return se, nil
}

// readSession distinguishes unavailable storage from absent/revoked credentials.
func (s *Server) readSession(w http.ResponseWriter, r *http.Request) (*store.Session, bool) {
	se, err := s.session(r)
	if err != nil {
		s.sessionUnavailable(w, r, err)
		return nil, false
	}
	return se, true
}
func (s *Server) sessionUnavailable(w http.ResponseWriter, r *http.Request, err error) {
	requestStage(r, "reading session", 0)
	if s.databaseUnavailable(w, err) {
		return
	}
	markFailureLogged(w)
	if r.Context().Err() == nil {
		s.log.Error("session lookup failed", "err", err, "request_id", w.Header().Get(requestIDHeader))
	}
	w.Header().Set("Retry-After", "5")
	writeError(w, http.StatusServiceUnavailable, "sign-in temporarily unavailable; retry shortly")
}

// requestToken is the session token a request carries: an app's "Authorization: Bearer" header,
// or the browser's cookie.
func requestToken(r *http.Request) string {
	if h := r.Header.Get("Authorization"); len(h) > 7 && strings.EqualFold(h[:7], "bearer ") {
		return strings.TrimSpace(h[7:])
	}
	if c, err := r.Cookie(sessionCookie); err == nil {
		return c.Value
	}
	return ""
}

// bypassApplies reports whether this request may pick a profile without the password. Never for a
// cross-origin call (appCORS): any web page on the home network could make one.
func (s *Server) bypassApplies(r *http.Request) bool {
	st := s.settings()
	if !st.LocalBypass || !auth.IsLocal(r) || isCrossOriginApp(r) {
		return false
	}
	// PublicURL is a validated, administrator-configured origin. The exact hostname is
	// eligible for home sign-in even when a reverse proxy terminates TLS.
	var publicHost string
	if publicURL, err := url.Parse(st.PublicURL); err == nil {
		publicHost = publicURL.Hostname()
	}
	return auth.KnownServerHost(r, st.HTTPSDomain, publicHost)
}

// signedIn wraps handlers that need a profile.
func (s *Server) signedIn(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		se, ok := s.readSession(w, r)
		if !ok {
			return
		}
		if se == nil || se.UserID == "" {
			writeError(w, http.StatusUnauthorized, "sign in and choose a profile")
			return
		}
		u, err := s.store.GetUser(r.Context(), se.UserID)
		if err != nil {
			s.fail(w, err)
			return
		}
		if u == nil {
			writeError(w, http.StatusUnauthorized, "choose a profile")
			return
		}
		ctx := context.WithValue(r.Context(), userKey, u)
		requestStage(r, "handling request", 0)
		ctx = context.WithValue(ctx, sessionKey, se.TokenHash)
		if !boundAuthenticatedBody(w, r) {
			return
		}
		h(w, r.WithContext(context.WithValue(ctx, deviceKey, se.Device)))
	}
}

// adminOnly wraps handlers only the admin profile may use.
func (s *Server) adminOnly(h http.HandlerFunc) http.HandlerFunc {
	return s.signedIn(func(w http.ResponseWriter, r *http.Request) {
		if !currentUser(r).IsAdmin {
			writeError(w, http.StatusForbidden, "only the admin profile can do this")
			return
		}
		h(w, r)
	})
}

func (s *Server) setSessionCookie(w http.ResponseWriter, r *http.Request, token string) {
	http.SetCookie(w, &http.Cookie{Name: sessionCookie, Value: token, Path: "/", HttpOnly: true,
		Secure: secureCookie(r), SameSite: http.SameSiteLaxMode, MaxAge: 365 * 24 * 3600})
}

// A proxy's HTTPS hint may only strengthen cookie protection. It never grants local access,
// and a forged "http" header cannot weaken a connection that Arc serves over TLS itself.
func secureCookie(r *http.Request) bool {
	return r.TLS != nil || strings.EqualFold(strings.TrimSpace(r.Header.Get("X-Forwarded-Proto")), "https")
}

// signIn starts a session: for an app (device named), it answers with the token for its
// Authorization header; for a browser, it sets the cookie and answers 204.
func (s *Server) signIn(w http.ResponseWriter, r *http.Request, userID, via, device string) {
	if device == "" {
		if _, err := s.startSession(w, r, userID, via); err != nil {
			s.fail(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
		return
	}
	token, err := s.deviceSession(r, userID, via, device)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"token": token})
}

// deviceSession creates an app's session and returns its token.
func (s *Server) deviceSession(r *http.Request, userID, via, device string) (string, error) {
	token, hash := auth.NewToken()
	if err := s.store.CreateSession(r.Context(), hash, userID, via, r.UserAgent()); err != nil {
		return "", err
	}
	device = utf8BytePrefix(device, 80)
	return token, s.store.SetSessionDevice(r.Context(), hash, device)
}

// startSession creates a session and sets its cookie.
func (s *Server) startSession(w http.ResponseWriter, r *http.Request, userID, via string) (string, error) {
	token, hash := auth.NewToken()
	if err := s.store.CreateSession(r.Context(), hash, userID, via, r.UserAgent()); err != nil {
		return "", err
	}
	s.setSessionCookie(w, r, token)
	return hash, nil
}

type profileDTO struct {
	AllowDownloads bool   `json:"allow_downloads"`
	ID             string `json:"id"`
	Name           string `json:"name"`
	Color          string `json:"color"`
	HasPIN         bool   `json:"has_pin"`
	IsAdmin        bool   `json:"is_admin"`
	// Age limit: the oldest age rating the profile may watch, 0 for none.
	MaxAge int `json:"max_age"`
	// The libraries the profile may see; null for all of them.
	LibraryIDs []int64 `json:"library_ids" api:"nullable" description:"null means all libraries; an empty array means no libraries; otherwise the listed library IDs."`
	// Titles with these labels are hidden from the profile.
	ExcludeLabels []string `json:"exclude_labels" api:"nullable" description:"Labels hidden from this profile; null and an empty array both mean no excluded labels."`
	// A friend, and whether they've accepted their invite (set a password) yet.
	IsFriend bool `json:"is_friend,omitempty"`
	Joined   bool `json:"joined,omitempty"`
	// A new friend's invite link token (only when it's just been made).
	InviteToken string `json:"invite_token,omitempty"`
}

func toProfile(u store.User) profileDTO {
	return profileDTO{AllowDownloads: u.IsAdmin || u.AllowDownloads, ID: u.ID, Name: u.Name, Color: u.Color, HasPIN: u.HasPIN, IsAdmin: u.IsAdmin, MaxAge: u.MaxAge,
		LibraryIDs: u.LibraryIDs, ExcludeLabels: u.ExcludeLabels, IsFriend: u.IsFriend, Joined: u.IsFriend && u.PasswordHash != ""}
}

type authStatusDTO struct {
	DatabaseNeeded  bool         `json:"database_needed,omitempty"`
	SetupNeeded     bool         `json:"setup_needed"`
	SignedIn        bool         `json:"signed_in"`
	Profile         *profileDTO  `json:"profile" api:"nullable"`
	Profiles        []profileDTO `json:"profiles"`
	PasswordSession bool         `json:"password_session"`
	Local           bool         `json:"local"`
	Bypass          bool         `json:"bypass"`
	Friend          bool         `json:"friend"`
}

// authStatus: GET /api/auth/status tells the web app what to show: first-run setup, the sign-in
// screen, the profile picker, or the app.
func (s *Server) authStatus(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	n, err := s.store.CountUsers(ctx)
	if err != nil {
		s.fail(w, err)
		return
	}
	out := authStatusDTO{SetupNeeded: n == 0, Profiles: []profileDTO{}, Local: auth.IsLocal(r), Bypass: s.bypassApplies(r)}
	se, ok := s.readSession(w, r)
	if !ok {
		return
	}
	bound := se != nil && se.BoundProfileID != ""
	if se != nil {
		out.SignedIn = true
		out.PasswordSession = !bound && se.Via == "password"
		profileID := se.UserID
		if bound {
			out.Bypass = false
			profileID = se.BoundProfileID
		}
		if profileID != "" {
			u, err := s.store.GetUser(ctx, profileID)
			if err != nil {
				s.fail(w, err)
				return
			}
			if u != nil {
				profile := toProfile(*u)
				if se.UserID != "" {
					out.Profile = &profile
				}
				if bound {
					out.Profiles = append(out.Profiles, profile)
				}
			}
		}
	}
	if !bound && (se != nil || out.Bypass) && (se == nil || se.Via != "friend") {
		users, err := s.store.ListUsers(ctx)
		if err != nil {
			s.fail(w, err)
			return
		}
		profiles := make([]profileDTO, 0, len(users))
		for _, u := range users {
			if !u.IsFriend { // friends sign in with their own name and password
				profiles = append(profiles, toProfile(u))
			}
		}
		out.Profiles = profiles
	}
	out.Friend = se != nil && se.Via == "friend"
	s.databaseRecovered()
	writeJSON(w, http.StatusOK, out)
}

// setup: POST /api/auth/setup {"name", "password", "local_bypass", "tmdb_api_key", "tvdb_api_key"}
// creates the admin profile the first time AMS runs, and signs in as it.
func (s *Server) setup(w http.ResponseWriter, r *http.Request) {
	if !auth.KnownServerHost(r, s.settings().HTTPSDomain) {
		writeError(w, http.StatusForbidden, "set up Arc using its IP address or local hostname")
		return
	}
	ctx := r.Context()
	var body struct {
		Name        string `json:"name"`
		Password    string `json:"password"`
		LocalBypass bool   `json:"local_bypass" api:"optional"`
		TMDBKey     string `json:"tmdb_api_key" api:"optional"`
		TVDBKey     string `json:"tvdb_api_key" api:"optional"`
		Region      string `json:"region" api:"optional"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	s.setupMu.Lock()
	defer s.setupMu.Unlock()
	if n, err := s.store.CountUsers(ctx); err != nil {
		s.fail(w, err)
		return
	} else if n > 0 {
		writeError(w, http.StatusConflict, "Arc is already set up")
		return
	}
	body.Name = strings.TrimSpace(body.Name)
	if body.Name == "" {
		writeError(w, http.StatusBadRequest, "enter your name")
		return
	}
	if len(body.Password) < auth.MinPasswordLength {
		writeError(w, http.StatusBadRequest, "the password needs at least 8 characters")
		return
	}
	before := s.settings()
	next := before
	// Choose the default only during first setup. A saved choice (including
	// Off) and the fallback for already configured servers remain authoritative.
	if saved, err := s.store.Setting(ctx, "empty_trash_enabled"); err != nil {
		s.fail(w, err)
		return
	} else if saved == "" {
		next.EmptyTrashEnabled = true
	}
	next.LocalBypass = body.LocalBypass
	if k := strings.TrimSpace(body.TMDBKey); k != "" {
		next.TMDBKey = k
	}
	if k := strings.TrimSpace(body.TVDBKey); k != "" {
		next.TVDBKey = k
	}
	if regionRe.MatchString(body.Region) {
		next.Region = body.Region
	}
	if err := s.applySettings(ctx, before, next); err != nil {
		if errors.Is(err, settings.ErrConcurrentChange) {
			writeError(w, http.StatusConflict, "settings changed while being checked; reload and try again")
			return
		}
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	hash, err := auth.Hash(body.Password)
	if err != nil {
		s.fail(w, err)
		return
	}
	u, err := s.store.CreateUser(ctx, body.Name, true, "violet", hash, "")
	if err != nil {
		s.fail(w, err)
		return
	}
	if _, err := s.startSession(w, r, u.ID, "password"); err != nil {
		s.fail(w, err)
		return
	}
	s.log.Info("Arc set up", "admin", u.Name)
	writeJSON(w, http.StatusCreated, toProfile(*u))
}

// login: POST /api/auth/login {"password"} signs in with the household password. A profile is
// picked next.
func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Password string `json:"password"`
		// An app signing in: its name, e.g. "Living Room Apple TV". It gets a token back.
		Device string `json:"device" api:"optional"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	key := "login:" + clientIP(r)
	if !s.limiter.Attempt(key) {
		s.log.Warn("sign-in blocked after too many attempts", "address", clientIP(r))
		writeError(w, http.StatusTooManyRequests, auth.ErrTooManyAttempts.Error())
		return
	}
	admin, err := s.store.AdminUser(r.Context())
	if err != nil {
		s.fail(w, err)
		return
	}
	if admin == nil || !auth.Check(admin.PasswordHash, body.Password) {
		s.log.Warn("sign-in failed: wrong password", "address", clientIP(r), "device", deviceName(r.UserAgent()))
		writeError(w, http.StatusUnauthorized, "that password isn't right")
		return
	}
	s.limiter.Succeed(key)
	s.log.Info("signed in with the password", "address", clientIP(r), "device", deviceName(r.UserAgent()))
	old, ok := s.readSession(w, r)
	if !ok {
		return
	}
	if old != nil && body.Device == "" {
		s.store.DeleteSession(r.Context(), old.TokenHash)
	}
	s.signIn(w, r, "", "password", strings.TrimSpace(body.Device))
}

// chooseProfile: POST /api/auth/profile {"id", "pin", "password"} switches to a profile. A PIN is
// needed if the profile has one. On the home network without the password, the admin profile needs
// its PIN or the password, so no one else in the house can change settings.
func (s *Server) chooseProfile(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var body struct {
		ID       string `json:"id"`
		PIN      string `json:"pin" api:"optional"`
		Password string `json:"password" api:"optional"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	se, ok := s.readSession(w, r)
	if !ok {
		return
	}
	if se == nil && !s.bypassApplies(r) {
		writeError(w, http.StatusUnauthorized, "sign in first")
		return
	}
	bound := se != nil && se.BoundProfileID != ""
	if bound && body.ID != se.BoundProfileID {
		writeError(w, http.StatusForbidden, "this device is linked to one profile")
		return
	}
	u, err := s.store.GetUser(ctx, body.ID)
	if err != nil {
		s.fail(w, err)
		return
	}
	if u == nil {
		writeError(w, http.StatusNotFound, "no such profile")
		return
	}
	if u.IsFriend || (se != nil && se.Via == "friend") {
		writeError(w, http.StatusForbidden, "friends sign in with their own name and password")
		return
	}
	key := "profile:" + clientIP(r) + ":" + u.ID
	if !s.limiter.Attempt(key) {
		writeError(w, http.StatusTooManyRequests, auth.ErrTooManyAttempts.Error())
		return
	}
	passwordSession := !bound && se != nil && se.Via == "password"
	switch {
	case u.HasPIN:
		if !auth.Check(u.PINHash, body.PIN) {
			s.log.Warn("profile sign-in failed: wrong PIN", "profile", u.Name, "address", clientIP(r))
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "wrong PIN", "needs": "pin"})
			return
		}
	case u.IsAdmin && !passwordSession:
		if !auth.Check(u.PasswordHash, body.Password) {
			if body.Password != "" {
				s.log.Warn("profile sign-in failed: wrong password", "profile", u.Name, "address", clientIP(r))
			}
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "enter the password", "needs": "password"})
			return
		}
		passwordSession = true
	}
	s.limiter.Succeed(key)

	switch {
	case bound:
		unlocked, err := s.store.UnlockBoundSession(ctx, se.TokenHash, u.ID, u.PINHash)
		if err != nil {
			s.fail(w, err)
			return
		}
		if !unlocked {
			writeError(w, http.StatusUnauthorized, "the profile or sign-in changed; try again")
			return
		}
	case se == nil || (passwordSession && se.Via != "password"):
		// No session yet, or the password was just given: start a fresh one.
		if se != nil {
			s.store.DeleteSession(ctx, se.TokenHash)
		}
		via := "local"
		if passwordSession {
			via = "password"
		}
		if _, err := s.startSession(w, r, u.ID, via); err != nil {
			s.fail(w, err)
			return
		}
	default:
		if err := s.store.SetSessionUser(ctx, se.TokenHash, u.ID); err != nil {
			s.fail(w, err)
			return
		}
	}
	writeJSON(w, http.StatusOK, toProfile(*u))
}

// leaveProfile: DELETE /api/auth/profile goes back to the profile picker.
func (s *Server) leaveProfile(w http.ResponseWriter, r *http.Request) {
	se, ok := s.readSession(w, r)
	if !ok {
		return
	}
	if se != nil {
		// A friend has only their own profile: leaving it signs them out.
		if se.Via == "friend" {
			s.logout(w, r)
			return
		}
		if err := s.store.SetSessionUser(r.Context(), se.TokenHash, ""); err != nil {
			s.fail(w, err)
			return
		}
	}
	w.WriteHeader(http.StatusNoContent)
}

// logout: POST /api/auth/logout signs this browser out.
func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	if token := requestToken(r); token != "" {
		s.store.DeleteSession(r.Context(), auth.HashToken(token))
	}
	http.SetCookie(w, &http.Cookie{Name: sessionCookie, Value: "", Path: "/", MaxAge: -1, HttpOnly: true,
		Secure: secureCookie(r), SameSite: http.SameSiteLaxMode})
	w.WriteHeader(http.StatusNoContent)
}

// changePassword: POST /api/auth/password {"current", "new"} (admin). Other browsers signed in with
// the old password are signed out.
func (s *Server) changePassword(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Current string `json:"current"`
		New     string `json:"new"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	admin := currentUser(r)
	key := "password:" + clientIP(r)
	if !s.limiter.Attempt(key) {
		writeError(w, http.StatusTooManyRequests, auth.ErrTooManyAttempts.Error())
		return
	}
	if !auth.Check(admin.PasswordHash, body.Current) {
		writeError(w, http.StatusUnauthorized, "the current password isn't right")
		return
	}
	s.limiter.Succeed(key)
	if len(body.New) < auth.MinPasswordLength {
		writeError(w, http.StatusBadRequest, "the new password needs at least 8 characters")
		return
	}
	hash, err := auth.Hash(body.New)
	if err != nil {
		s.fail(w, err)
		return
	}
	if err := s.store.UpdateUser(r.Context(), admin.ID, store.UserUpdate{PasswordHash: &hash}); err != nil {
		s.fail(w, err)
		return
	}
	keep := ""
	se, ok := s.readSession(w, r)
	if !ok {
		return
	}
	if se != nil {
		keep = se.TokenHash
	}
	if err := s.store.DeletePasswordSessions(r.Context(), keep); err != nil {
		s.fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// setOwnPIN: PUT /api/me/pin {"current", "pin"} sets, changes or (with an empty "pin") removes
// the signed-in profile's own PIN. A profile that already has a PIN must give it as "current".
// Friends sign in with their own password, so they have no PIN. The admin can still reset any
// profile's PIN from the profiles list.
func (s *Server) setOwnPIN(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Current string `json:"current" api:"optional"`
		PIN     string `json:"pin"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	u := currentUser(r)
	if u.IsFriend {
		writeError(w, http.StatusForbidden, "friends sign in with their own password")
		return
	}
	if body.PIN != "" && !auth.ValidPIN(body.PIN) {
		writeError(w, http.StatusBadRequest, "a PIN is four digits")
		return
	}
	if u.HasPIN {
		key := "own-pin:" + clientIP(r) + ":" + u.ID
		if !s.limiter.Attempt(key) {
			writeError(w, http.StatusTooManyRequests, auth.ErrTooManyAttempts.Error())
			return
		}
		if !auth.Check(u.PINHash, body.Current) {
			s.log.Warn("own PIN change refused: wrong current PIN", "profile", u.Name, "address", clientIP(r))
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "the current PIN isn't right", "needs": "pin"})
			return
		}
		s.limiter.Succeed(key)
	}
	hash := ""
	if body.PIN != "" {
		var err error
		if hash, err = auth.Hash(body.PIN); err != nil {
			s.fail(w, err)
			return
		}
	}
	if err := s.store.UpdateUser(r.Context(), u.ID, store.UserUpdate{PINHash: &hash}); err != nil {
		s.fail(w, err)
		return
	}
	s.log.Info("profile PIN changed by its owner", "profile", u.Name, "has_pin", hash != "")
	writeJSON(w, http.StatusOK, map[string]bool{"has_pin": hash != ""})
}

type managedProfileDTO struct {
	profileDTO
	// Pending or expired invite, in Unix seconds. Only exposed to the admin list.
	InviteExpiresAt int64 `json:"invite_expires_at,omitempty"`
}

// listProfiles: GET /api/profiles. Profiles.
func (s *Server) listProfiles(w http.ResponseWriter, r *http.Request) {
	users, err := s.store.ListUsers(r.Context())
	if err != nil {
		s.fail(w, err)
		return
	}
	out := make([]managedProfileDTO, 0, len(users))
	for _, u := range users {
		profile := managedProfileDTO{profileDTO: toProfile(u)}
		if u.IsFriend {
			profile.InviteExpiresAt = u.InviteExpiresAt
		}
		out = append(out, profile)
	}
	writeJSON(w, http.StatusOK, out)
}

type profileBody struct {
	AllowDownloads *bool   `json:"allow_downloads"`
	Name           *string `json:"name"`
	// Make a friend (with an invite link) rather than a household profile.
	Friend bool    `json:"friend" api:"optional"`
	Color  *string `json:"color"`
	// A four-digit PIN; "" removes it.
	PIN *string `json:"pin"`
	// Age limit: 0 (none), or the oldest age rating allowed.
	MaxAge *int `json:"max_age"`
	// The libraries the profile may see: a list of ids, or null for all of them. Leave the field
	// out to keep them as they are.
	LibraryIDs json.RawMessage `json:"library_ids" api:"optional"`
	// Labels whose titles the profile doesn't see.
	ExcludeLabels *[]string `json:"exclude_labels"`
}

// libraries reads library_ids from a profile body: whether it was sent, and the list (nil for all).
func (b *profileBody) libraries() (sent bool, ids []int64, err error) {
	if len(b.LibraryIDs) == 0 {
		return false, nil, nil
	}
	if string(b.LibraryIDs) == "null" {
		return true, nil, nil
	}
	ids = []int64{}
	if err := json.Unmarshal(b.LibraryIDs, &ids); err != nil {
		return true, nil, errors.New("library_ids is a list of library ids, or null for all")
	}
	return true, ids, nil
}

func (b *profileBody) validate() error {
	if b.Name != nil {
		n := strings.TrimSpace(*b.Name)
		if n == "" || len(n) > 40 {
			return errors.New("enter a name of up to 40 characters")
		}
		b.Name = &n
	}
	if b.Color != nil && !profileColors[*b.Color] {
		return errors.New("unknown colour")
	}
	if b.PIN != nil && *b.PIN != "" && !auth.ValidPIN(*b.PIN) {
		return errors.New("a PIN is four digits")
	}
	if b.MaxAge != nil && (*b.MaxAge < 0 || *b.MaxAge > 21) {
		return errors.New("max_age is 0 (no limit) or an age up to 21")
	}
	return nil
}

func (b *profileBody) pinHash() (*string, error) {
	if b.PIN == nil {
		return nil, nil
	}
	if *b.PIN == "" {
		empty := ""
		return &empty, nil
	}
	h, err := auth.Hash(*b.PIN)
	return &h, err
}

// createProfile: POST /api/profiles {"name", "color", "pin"} (admin)
func (s *Server) createProfile(w http.ResponseWriter, r *http.Request) {
	var b profileBody
	if err := json.NewDecoder(r.Body).Decode(&b); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	if b.Name == nil {
		writeError(w, http.StatusBadRequest, "enter a name")
		return
	}
	if err := b.validate(); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	_, ids, err := b.libraries()
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	color := "blue"
	if b.Color != nil {
		color = *b.Color
	}
	pin, err := b.pinHash()
	if err != nil {
		s.fail(w, err)
		return
	}
	pinHash := ""
	if pin != nil {
		pinHash = *pin
	}

	profile := store.User{Name: *b.Name, Color: color, PINHash: pinHash, LibraryIDs: ids, IsFriend: b.Friend}
	if b.MaxAge != nil {
		profile.MaxAge = *b.MaxAge
	}
	if b.ExcludeLabels != nil {
		profile.ExcludeLabels = cleanLabels(*b.ExcludeLabels)
	}
	if b.AllowDownloads != nil {
		profile.AllowDownloads = *b.AllowDownloads
	}
	token, inviteHash := "", ""
	var inviteExpires int64
	if b.Friend {
		token, inviteHash = auth.NewToken()
		inviteExpires = time.Now().Add(inviteLife).Unix()
	}
	u, err := s.store.CreateProfile(r.Context(), profile, inviteHash, inviteExpires)
	if errors.Is(err, store.ErrNameTaken) {
		writeError(w, http.StatusConflict, err.Error())
		return
	}
	if err != nil {
		s.fail(w, err)
		return
	}
	out := toProfile(*u)
	out.InviteToken = token
	writeJSON(w, http.StatusCreated, out)
}

// updateProfile: PATCH /api/profiles/{id} {"name", "color", "pin"} (admin)
func (s *Server) updateProfile(w http.ResponseWriter, r *http.Request) {
	u, err := s.store.GetUser(r.Context(), r.PathValue("id"))
	if err != nil {
		s.fail(w, err)
		return
	}
	if u == nil {
		writeError(w, http.StatusNotFound, "no such profile")
		return
	}
	var b profileBody
	if err := json.NewDecoder(r.Body).Decode(&b); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	if err := b.validate(); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	pin, err := b.pinHash()
	if err != nil {
		s.fail(w, err)
		return
	}
	if u.IsAdmin && b.MaxAge != nil && *b.MaxAge != 0 {
		writeError(w, http.StatusBadRequest, "the admin profile can't have an age limit")
		return
	}
	if u.IsAdmin && b.AllowDownloads != nil && !*b.AllowDownloads {
		writeError(w, 400, "the admin profile always allows downloads")
		return
	}
	up := store.UserUpdate{AllowDownloads: b.AllowDownloads, Name: b.Name, Color: b.Color, PINHash: pin, MaxAge: b.MaxAge}
	sent, ids, err := b.libraries()
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if sent && u.IsAdmin && ids != nil {
		writeError(w, http.StatusBadRequest, "the admin profile sees every library")
		return
	}
	if sent {
		up.LibraryIDs, up.AllLibraries = &ids, ids == nil
	}
	if b.ExcludeLabels != nil {
		if u.IsAdmin && len(*b.ExcludeLabels) > 0 {
			writeError(w, http.StatusBadRequest, "the admin profile sees every title")
			return
		}
		labels := cleanLabels(*b.ExcludeLabels)
		up.ExcludeLabels = &labels
	}
	err = s.store.UpdateUser(r.Context(), u.ID, up)
	if errors.Is(err, store.ErrNameTaken) {
		writeError(w, http.StatusConflict, err.Error())
		return
	}
	if err != nil {
		s.fail(w, err)
		return
	}
	u, err = s.store.GetUser(r.Context(), u.ID)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, toProfile(*u))
}

// deleteProfile: DELETE /api/profiles/{id} (admin; the admin profile can't be removed) deletes a
// profile and its watch history.
func (s *Server) deleteProfile(w http.ResponseWriter, r *http.Request) {
	u, err := s.store.GetUser(r.Context(), r.PathValue("id"))
	if err != nil {
		s.fail(w, err)
		return
	}
	if u == nil {
		writeError(w, http.StatusNotFound, "no such profile")
		return
	}
	if u.IsAdmin {
		writeError(w, http.StatusBadRequest, "the admin profile can't be removed")
		return
	}
	if err := s.store.DeleteUser(r.Context(), u.ID); err != nil {
		s.fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// clientIP is the request's address without the port (through a trusted proxy, the client's),
// for rate limiting, logs and the Dashboard.
func clientIP(r *http.Request) string { return auth.ClientIP(r) }

// settingsDTO is what the Settings page shows. API keys are only hinted at. The request is the
// admin's own, for the home network suggestion.
func (s *Server) settingsDTO(r *http.Request, st settings.Settings) map[string]any {
	ff := s.ffprobeStatus()
	automatic, bridge := auth.HomeNetworkInfo()
	return map[string]any{
		"tmdb_api_key": maskKey(st.TMDBKey),
		"server_name":  serverDisplayName(st.ServerName),
		"tvdb_api_key": maskKey(st.TVDBKey),
		"ffprobe_path": st.FFprobePath,
		"ffprobe":      ff,
		"local_bypass": st.LocalBypass,
		"hw_accel":     st.HWAccel,
		"hw_device":    st.HWDevice,
		"tone_mapping": st.ToneMap,
		// The password is never sent back; only whether there's an account.
		"opensubtitles_api_key":  maskKey(st.OpenSubtitlesKey),
		"opensubtitles_username": st.OpenSubtitlesUser,
		"port":                   st.Port,
		"allow_network":          st.AllowNetwork,
		"region":                 st.Region,
		"scan_automatic":         st.ScanAutomatic,
		"scan_partial":           st.ScanPartial,
		"scan_on_start":          st.ScanOnStart,
		"scan_interval_hours":    float64(st.ScanMinutes()) / 60,
		"scan_interval_minutes":  st.ScanMinutes(), "analysis_enabled": st.AnalysisEnabled, "metadata_refresh_enabled": st.MetadataRefreshEnabled, "auto_backups_enabled": st.AutoBackupsEnabled, "empty_trash_enabled": st.EmptyTrashEnabled, "database_upkeep_enabled": st.DatabaseUpkeepEnabled, "cache_cleanup_enabled": st.CacheCleanupEnabled, "preview_mode": st.PreviewMode, "detection_mode": st.DetectionMode,
		"maintenance_start":       st.MaintenanceStart,
		"maintenance_end":         st.MaintenanceEnd,
		"previews_at_night":       st.PreviewsAtNight,
		"omdb_api_key":            maskKey(st.OMDbKey),
		"preroll_paths":           st.PrerollPaths,
		"preroll_mode":            st.PrerollMode,
		"preroll_found":           len(prerollFiles(st.PrerollPaths)),
		"theintrodb_api_key":      maskKey(st.TheIntroDBKey),
		"detect_intros":           st.DetectIntros,
		"remote_kbps":             st.RemoteKbps,
		"upload_kbps":             st.UploadKbps,
		"public_url":              st.PublicURL,
		"remote_access":           st.RemoteAccess,
		"remote_port":             st.OutsidePort(),
		"upnp":                    st.UPnP,
		"https_mode":              st.HTTPSMode,
		"https_cert":              st.HTTPSCert,
		"https_key":               st.HTTPSKey,
		"https_domain":            st.HTTPSDomain,
		"home_networks":           st.HomeNetworks,
		"automatic_home_networks": automatic,
		"home_network_bridge":     bridge,
		"suggested_home_network":  auth.SuggestHomeNetwork(clientIP(r)),
		"trusted_proxies":         st.TrustedProxies,
		"transcode_dir":           st.TranscodeDir,
		"max_transcodes":          st.MaxTranscodes,
		"listen":                  st.ListenAddress(),
		"from_env":                settings.FromEnv(),
		"transcoder":              s.transcoderCaps(),
	}
}

// writableDir checks Arc can write in a folder (made if it isn't there yet).
func writableDir(dir string) error {
	if !filepath.IsAbs(dir) {
		return errors.New("choose a full path, such as D:\\Arc Transcode")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("can't use %s: %w", dir, err)
	}
	f, err := os.CreateTemp(dir, ".arc-check-*")
	if err != nil {
		return fmt.Errorf("Arc can't write in %s", dir)
	}
	f.Close()
	os.Remove(f.Name())
	return nil
}

func maskKey(k string) string {
	if k == "" {
		return ""
	}
	if len(k) <= 4 {
		return "••••"
	}
	return "••••" + k[len(k)-4:]
}

// getSettings: GET /api/settings. Server settings: API keys, ffprobe, sign-in at home, port,
// network, `maintenance_start`/`maintenance_end` (hours) and `previews_at_night`; remote access:
// `public_url` (optional HTTP(S) origin for reverse proxies; empty restores automatic detection),
// `remote_access`, `remote_port`, `upnp`, `https_mode` (`""`, `files`, `letsencrypt`),
// `https_cert`, `https_key`, `https_domain`; `home_networks` (e.g. `"100.64.0.0/10, 10.8.0.0/24"`);
// `transcode_dir` (a full path, `""` for the data folder), `max_transcodes` (0 for no limit).
//
// `suggested_home_network` is the /24 of the device asking, when it is on a private network Arc
// doesn't count as home (Settings offers to add it); `""` otherwise.
func (s *Server) getSettings(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.settingsDTO(r, s.settings()))
}

// updateSettings: PATCH /api/settings (admin) with any of "tmdb_api_key", "tvdb_api_key",
// "ffprobe_path", "local_bypass", "port", "allow_network". Keys are checked with the provider
// before being saved; a new port or network setting takes effect straight away.
// Global scanning: "scan_automatic", "scan_partial", "scan_on_start" (booleans), and
// "scan_interval_minutes" (0, 15, 30, 60, 120, 360, 720 or 1440), legacy
// "scan_interval_hours", processing modes (off/scheduled/added) and task enable switches.
// Changes apply without restarting.
func (s *Server) updateSettings(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ServerName             *string  `json:"server_name"`
		TMDBKey                *string  `json:"tmdb_api_key"`
		TVDBKey                *string  `json:"tvdb_api_key"`
		FFprobePath            *string  `json:"ffprobe_path"`
		LocalBypass            *bool    `json:"local_bypass"`
		HWAccel                *bool    `json:"hw_accel"`
		HWDevice               *string  `json:"hw_device"`
		ToneMap                *bool    `json:"tone_mapping"`
		OSKey                  *string  `json:"opensubtitles_api_key"`
		OSUser                 *string  `json:"opensubtitles_username"`
		OSPassword             *string  `json:"opensubtitles_password"`
		Port                   *int     `json:"port"`
		AllowNetwork           *bool    `json:"allow_network"`
		Region                 *string  `json:"region"`
		ScanAutomatic          *bool    `json:"scan_automatic"`
		ScanPartial            *bool    `json:"scan_partial"`
		ScanOnStart            *bool    `json:"scan_on_start"`
		ScanInterval           *float64 `json:"scan_interval_hours"`
		ScanMinutes            *int     `json:"scan_interval_minutes"`
		AnalysisEnabled        *bool    `json:"analysis_enabled"`
		MetadataRefreshEnabled *bool    `json:"metadata_refresh_enabled"`
		AutoBackupsEnabled     *bool    `json:"auto_backups_enabled"`
		EmptyTrashEnabled      *bool    `json:"empty_trash_enabled"`
		DatabaseUpkeepEnabled  *bool    `json:"database_upkeep_enabled"`
		CacheCleanupEnabled    *bool    `json:"cache_cleanup_enabled"`
		PreviewMode            *string  `json:"preview_mode"`
		DetectionMode          *string  `json:"detection_mode"`
		MaintStart             *int     `json:"maintenance_start"`
		MaintEnd               *int     `json:"maintenance_end"`
		PreviewsNight          *bool    `json:"previews_at_night"`
		OMDbKey                *string  `json:"omdb_api_key"`
		PrerollPaths           *string  `json:"preroll_paths"`
		PrerollMode            *string  `json:"preroll_mode"`
		TheIntroDBKey          *string  `json:"theintrodb_api_key"`
		DetectIntros           *bool    `json:"detect_intros"`
		RemoteKbps             *int     `json:"remote_kbps"`
		UploadKbps             *int     `json:"upload_kbps"`
		PublicURL              *string  `json:"public_url"`
		RemoteAccess           *bool    `json:"remote_access"`
		RemotePort             *int     `json:"remote_port"`
		UPnP                   *bool    `json:"upnp"`
		HTTPSMode              *string  `json:"https_mode"`
		HTTPSCert              *string  `json:"https_cert"`
		HTTPSKey               *string  `json:"https_key"`
		HTTPSDomain            *string  `json:"https_domain"`
		HomeNetworks           *string  `json:"home_networks"`
		TrustedProxies         *string  `json:"trusted_proxies"`
		TranscodeDir           *string  `json:"transcode_dir"`
		MaxTranscodes          *int     `json:"max_transcodes"`
	}
	var raw json.RawMessage
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&raw); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	for _, key := range []string{"public_url", "scan_automatic", "scan_partial", "scan_on_start", "scan_interval_hours", "scan_interval_minutes", "preview_mode", "detection_mode", "analysis_enabled", "metadata_refresh_enabled", "auto_backups_enabled", "empty_trash_enabled", "database_upkeep_enabled", "cache_cleanup_enabled"} {
		if v, ok := fields[key]; ok && string(v) == "null" {
			writeError(w, http.StatusBadRequest, key+" cannot be null")
			return
		}
	}
	if err := json.Unmarshal(raw, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	before := s.settings()
	next := before
	if value, present := fields["server_name"]; present && string(value) == "null" {
		writeError(w, 400, "server_name cannot be null")
		return
	}
	if body.ServerName != nil {
		name := strings.TrimSpace(*body.ServerName)
		if name == "" || utf8.RuneCountInString(name) > 80 || strings.IndexFunc(name, unicode.IsControl) >= 0 {
			writeError(w, 400, "server_name must be 1 to 80 characters without control characters")
			return
		}
		next.ServerName = name
	}
	if body.ScanAutomatic != nil {
		next.ScanAutomatic = *body.ScanAutomatic
	}
	if body.ScanPartial != nil {
		next.ScanPartial = *body.ScanPartial
	}
	if body.ScanOnStart != nil {
		next.ScanOnStart = *body.ScanOnStart
	}
	if body.ScanInterval != nil {
		minutes := *body.ScanInterval * 60
		if minutes != float64(int(minutes)) || !settings.ValidScanMinutes(int(minutes)) {
			writeError(w, 400, "unsupported scan interval")
			return
		}
		next.ScanIntervalMinutes = int(minutes)
		next.ScanIntervalHours = int(minutes) / 60
	}
	if body.ScanMinutes != nil {
		if !settings.ValidScanMinutes(*body.ScanMinutes) {
			writeError(w, 400, "scan interval must be 0, 15, 30, 60, 120, 360, 720 or 1440 minutes")
			return
		}
		next.ScanIntervalMinutes = *body.ScanMinutes
		next.ScanIntervalHours = *body.ScanMinutes / 60
	}
	for _, p := range []struct {
		src  *string
		dest *string
	}{{body.PreviewMode, &next.PreviewMode}, {body.DetectionMode, &next.DetectionMode}} {
		if p.src != nil {
			if !settings.ValidProcessingMode(*p.src) {
				writeError(w, 400, "processing mode must be off, scheduled or added")
				return
			}
			*p.dest = *p.src
		}
	}
	if body.AnalysisEnabled != nil {
		next.AnalysisEnabled = *body.AnalysisEnabled
	}
	if body.MetadataRefreshEnabled != nil {
		next.MetadataRefreshEnabled = *body.MetadataRefreshEnabled
	}
	if body.DatabaseUpkeepEnabled != nil {
		next.DatabaseUpkeepEnabled = *body.DatabaseUpkeepEnabled
	}
	if body.CacheCleanupEnabled != nil {
		next.CacheCleanupEnabled = *body.CacheCleanupEnabled
	}
	if body.EmptyTrashEnabled != nil {
		next.EmptyTrashEnabled = *body.EmptyTrashEnabled
	}
	if body.AutoBackupsEnabled != nil {
		next.AutoBackupsEnabled = *body.AutoBackupsEnabled
	}
	if body.TMDBKey != nil {
		next.TMDBKey = strings.TrimSpace(*body.TMDBKey)
	}
	if body.TVDBKey != nil {
		next.TVDBKey = strings.TrimSpace(*body.TVDBKey)
	}
	if body.FFprobePath != nil {
		next.FFprobePath = strings.TrimSpace(*body.FFprobePath)
	}
	if body.LocalBypass != nil {
		next.LocalBypass = *body.LocalBypass
	}
	if body.HWDevice != nil {
		// An ID from transcoder.devices, or "" for Auto. One that isn't found later means Auto.
		if len(*body.HWDevice) > 256 || strings.ContainsAny(*body.HWDevice, "\x00\n\r") {
			writeError(w, http.StatusBadRequest, "hw_device must be a device from the list, or empty for Auto")
			return
		}
		next.HWDevice = *body.HWDevice
	}
	if body.HWAccel != nil {
		next.HWAccel = *body.HWAccel
	}
	if body.ToneMap != nil {
		next.ToneMap = *body.ToneMap
	}
	if body.OSKey != nil {
		next.OpenSubtitlesKey = strings.TrimSpace(*body.OSKey)
	}
	if body.OSUser != nil {
		next.OpenSubtitlesUser = strings.TrimSpace(*body.OSUser)
		if next.OpenSubtitlesUser == "" {
			next.OpenSubtitlesPassword = ""
		}
	}
	if body.OSPassword != nil {
		next.OpenSubtitlesPassword = *body.OSPassword
	}
	if body.Port != nil {
		if *body.Port < 1024 || *body.Port > 65535 {
			writeError(w, http.StatusBadRequest, "choose a port between 1024 and 65535")
			return
		}
		next.Port = *body.Port
	}
	if body.AllowNetwork != nil {
		next.AllowNetwork = *body.AllowNetwork
	}
	if body.Region != nil {
		if !regionRe.MatchString(*body.Region) {
			writeError(w, http.StatusBadRequest, "region is a two-letter country code such as GB")
			return
		}
		next.Region = *body.Region
	}
	for _, h := range []*int{body.MaintStart, body.MaintEnd} {
		if h != nil && (*h < 0 || *h > 23) {
			writeError(w, http.StatusBadRequest, "maintenance hours are 0 to 23")
			return
		}
	}
	if body.MaintStart != nil {
		next.MaintenanceStart = *body.MaintStart
	}
	if body.MaintEnd != nil {
		next.MaintenanceEnd = *body.MaintEnd
	}
	if body.PreviewsNight != nil {
		next.PreviewsAtNight = *body.PreviewsNight
		if body.PreviewMode == nil {
			next.PreviewMode = "added"
			if *body.PreviewsNight {
				next.PreviewMode = "scheduled"
			}
		}
	}
	if body.PreviewMode != nil {
		next.PreviewsAtNight = next.PreviewMode == "scheduled"
	}
	if body.DetectionMode != nil {
		next.DetectIntros = next.DetectionMode != "off"
	}
	if body.TheIntroDBKey != nil {
		next.TheIntroDBKey = strings.TrimSpace(*body.TheIntroDBKey)
	}
	if body.DetectIntros != nil {
		next.DetectIntros = *body.DetectIntros
		if body.DetectionMode == nil {
			next.DetectionMode = "off"
			if *body.DetectIntros {
				next.DetectionMode = "scheduled"
			}
		}
	}
	for _, v := range []*int{body.RemoteKbps, body.UploadKbps} {
		if v != nil && (*v < 0 || *v > 1_000_000) {
			writeError(w, http.StatusBadRequest, "speeds are in kbps, 0 for no limit")
			return
		}
	}
	if body.RemoteKbps != nil {
		next.RemoteKbps = *body.RemoteKbps
	}
	if body.UploadKbps != nil {
		next.UploadKbps = *body.UploadKbps
	}
	if body.TranscodeDir != nil {
		dir := strings.TrimSpace(*body.TranscodeDir)
		if dir != "" {
			if err := writableDir(dir); err != nil {
				writeError(w, http.StatusBadRequest, err.Error())
				return
			}
		}
		next.TranscodeDir = dir
	}
	if body.MaxTranscodes != nil {
		if *body.MaxTranscodes < 0 || *body.MaxTranscodes > 50 {
			writeError(w, http.StatusBadRequest, "max_transcodes is 0 (no limit) to 50")
			return
		}
		next.MaxTranscodes = *body.MaxTranscodes
	}
	if body.HomeNetworks != nil {
		_, tidy, err := auth.ParseNetworks(*body.HomeNetworks)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		next.HomeNetworks = tidy
	}
	if body.TrustedProxies != nil {
		_, tidy, err := auth.ParseNetworks(*body.TrustedProxies)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		next.TrustedProxies = tidy
	}
	if body.PublicURL != nil {
		value, err := remote.NormalizePublicURL(*body.PublicURL)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		next.PublicURL = value
	}
	if body.RemoteAccess != nil {
		next.RemoteAccess = *body.RemoteAccess
	}
	if body.RemotePort != nil {
		if *body.RemotePort < 1 || *body.RemotePort > 65535 {
			writeError(w, http.StatusBadRequest, "choose an outside port between 1 and 65535")
			return
		}
		next.RemotePort = *body.RemotePort
		if next.RemotePort == next.Port {
			next.RemotePort = 0 // the same as Arc's port, following it if that changes
		}
	}
	if body.UPnP != nil {
		next.UPnP = *body.UPnP
	}
	if body.HTTPSMode != nil {
		next.HTTPSMode = *body.HTTPSMode
	}
	if body.HTTPSCert != nil {
		next.HTTPSCert = strings.TrimSpace(*body.HTTPSCert)
	}
	if body.HTTPSKey != nil {
		next.HTTPSKey = strings.TrimSpace(*body.HTTPSKey)
	}
	if body.HTTPSDomain != nil {
		next.HTTPSDomain = strings.ToLower(strings.TrimSpace(*body.HTTPSDomain))
	}
	if err := remote.Check(next.HTTPSMode, next.HTTPSCert, next.HTTPSKey, next.HTTPSDomain); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if body.PrerollPaths != nil {
		next.PrerollPaths = strings.TrimSpace(*body.PrerollPaths)
	}
	if body.PrerollMode != nil {
		if *body.PrerollMode != "all" && *body.PrerollMode != "random" {
			writeError(w, http.StatusBadRequest, `preroll_mode is "random" or "all"`)
			return
		}
		next.PrerollMode = *body.PrerollMode
	}
	if body.OMDbKey != nil {
		next.OMDbKey = strings.TrimSpace(*body.OMDbKey)
	}
	if err := s.applySettings(r.Context(), before, next); err != nil {
		if errors.Is(err, settings.ErrConcurrentChange) {
			writeError(w, http.StatusConflict, "settings changed while being checked; reload and try again")
			return
		}
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	s.logCommittedSettings(r, before, next)
	writeJSON(w, http.StatusOK, s.settingsDTO(r, s.settings()))
}
