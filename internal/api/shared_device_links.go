package api

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"ams/internal/auth"
	"ams/internal/remote"
	"ams/internal/store"
)

const sharedLinkLifetime = 2 * time.Minute

var (
	sharedCodePattern = regexp.MustCompile(`^(?:[2-9A-HJ-NP-Z]{8}|[0-9]{8})$`)
	sharedHexPattern  = regexp.MustCompile(`^[0-9a-f]{64}$`)
	sharedHostPattern = regexp.MustCompile(`^[a-z0-9.-]+\.[a-z][a-z0-9-]*$`)
	sharedLinkHTTP    = &http.Client{
		Timeout:       5 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
)

type sharedDeviceRequest struct {
	RequestID string `json:"request_id"`
	Device    string `json:"device"`
	PublicKey string `json:"public_key"`
}

type sharedLinkOffer struct {
	id, challenge, origin string
	request               sharedDeviceRequest
	approver, session     string
	scope, profileID      string
	expires               time.Time
}

type sharedLinkOffers struct {
	mu    sync.Mutex
	items map[string]sharedLinkOffer
}

func (o *sharedLinkOffers) add(offer sharedLinkOffer) bool {
	o.mu.Lock()
	defer o.mu.Unlock()
	for id, existing := range o.items {
		if !time.Now().Before(existing.expires) {
			delete(o.items, id)
		}
	}
	if len(o.items) >= 100 {
		return false
	}
	if o.items == nil {
		o.items = make(map[string]sharedLinkOffer)
	}
	o.items[offer.id] = offer
	return true
}

// get claims a live offer atomically when take is true. Verify proof before taking it.
func (o *sharedLinkOffers) get(id string, take bool) (sharedLinkOffer, bool) {
	o.mu.Lock()
	defer o.mu.Unlock()
	offer, ok := o.items[id]
	if !ok || !time.Now().Before(offer.expires) {
		return sharedLinkOffer{}, false
	}
	if take {
		delete(o.items, id)
	}
	return offer, true
}

func sharedLinkRandom() string {
	var buf [32]byte
	if _, err := rand.Read(buf[:]); err != nil {
		panic(err)
	}
	return hex.EncodeToString(buf[:])
}

func sharedDeviceKey(encoded string) (*ecdsa.PublicKey, []byte) {
	raw, err := hex.DecodeString(encoded)
	if err != nil || len(raw) != 65 || raw[0] != 4 || hex.EncodeToString(raw) != encoded {
		return nil, nil
	}
	x, y := elliptic.Unmarshal(elliptic.P256(), raw)
	if x == nil {
		return nil, nil
	}
	return &ecdsa.PublicKey{Curve: elliptic.P256(), X: x, Y: y}, raw
}

func (s *Server) sharedLinkOrigin() string {
	st := s.settings()
	origin, err := remote.NormalizePublicURL(st.PublicURL)
	u, parseErr := url.Parse(origin)
	if !st.RemoteAccess || err != nil || parseErr != nil || u.Scheme != "https" ||
		!sharedHostPattern.MatchString(u.Hostname()) {
		return ""
	}
	return origin
}

func (s *Server) sharedBroker(w http.ResponseWriter, r *http.Request, operation string, body, output any) bool {
	base, err := url.Parse(s.linkServiceURL)
	if err != nil || base.Host == "" || base.User != nil || base.RawQuery != "" || base.Fragment != "" ||
		(base.Path != "" && base.Path != "/") || (base.Scheme != "https" &&
		!(base.Scheme == "http" && (base.Hostname() == "127.0.0.1" || base.Hostname() == "::1"))) {
		writeError(w, http.StatusServiceUnavailable, "shared device linking is unavailable", "shared_link_unavailable")
		return false
	}
	raw, err := json.Marshal(body)
	if err != nil {
		s.fail(w, err)
		return false
	}
	base.Path = "/v1/pairings/" + operation
	req, err := http.NewRequestWithContext(r.Context(), http.MethodPost, base.String(), bytes.NewReader(raw))
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "shared device linking is unavailable", "shared_link_unavailable")
		return false
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := sharedLinkHTTP.Do(req)
	if err == nil {
		defer res.Body.Close()
		switch res.StatusCode {
		case http.StatusOK:
			if output == nil || json.NewDecoder(io.LimitReader(res.Body, 4096)).Decode(output) == nil {
				return true
			}
		case http.StatusNotFound:
			writeError(w, http.StatusNotFound, "that code is unavailable; ask the TV for a new one", "shared_link_expired")
			return false
		case http.StatusTooManyRequests:
			w.Header().Set("Retry-After", "60")
			writeError(w, http.StatusTooManyRequests, auth.ErrTooManyAttempts.Error(), "shared_link_rate_limited")
			return false
		}
	}
	writeError(w, http.StatusServiceUnavailable, "shared device linking is temporarily unavailable", "shared_link_unavailable")
	return false
}

func sharedLinkDecoder(w http.ResponseWriter, r *http.Request) *json.Decoder {
	w.Header().Set("Cache-Control", "no-store")
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	d.DisallowUnknownFields()
	return d
}

func completeSharedLinkDecode(w http.ResponseWriter, d *json.Decoder, err error) bool {
	if err != nil || d.Decode(&struct{}{}) != io.EOF {
		writeError(w, http.StatusBadRequest, "invalid linking request", "shared_link_invalid")
		return false
	}
	return true
}

func (s *Server) findSharedDevice(w http.ResponseWriter, r *http.Request, code string) (sharedDeviceRequest, bool) {
	var device sharedDeviceRequest
	if !sharedCodePattern.MatchString(code) {
		writeError(w, http.StatusBadRequest, "enter the eight-character device code", "shared_link_invalid")
		return device, false
	}
	if !s.sharedBroker(w, r, "lookup", map[string]string{"code": code}, &device) {
		return device, false
	}
	if pub, _ := sharedDeviceKey(device.PublicKey); pub == nil || !sharedHexPattern.MatchString(device.RequestID) ||
		device.Device == "" || len(device.Device) > 80 {
		writeError(w, http.StatusServiceUnavailable, "shared device linking is temporarily unavailable", "shared_link_unavailable")
		return device, false
	}
	return device, true
}

func sharedDeviceFingerprint(publicKey string) [32]byte {
	_, raw := sharedDeviceKey(publicKey)
	return sha256.Sum256(append([]byte("arc-device-verification-v1\n"), raw...))
}

func matchesNumericLinkCode(code string, sum [32]byte) bool {
	expected := fmt.Sprintf("%08d", (binary.BigEndian.Uint64(sum[:8])>>16)%100_000_000)
	return subtle.ConstantTimeCompare([]byte(code), []byte(expected)) == 1
}

func (s *Server) canApproveSharedLink(se *store.Session, u *store.User) bool {
	return se != nil && u != nil && se.UserID == u.ID && se.BoundProfileID == "" &&
		((se.Via == "friend" && u.IsFriend) || se.Via == "password" || u.IsAdmin)
}

// lookupSharedLink: POST /api/auth/link/shared/lookup {"code"} finds a pending shared TV code.
func (s *Server) lookupSharedLink(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Code string `json:"code"`
	}
	decoder := sharedLinkDecoder(w, r)
	decodeErr := decoder.Decode(&body)
	if !completeSharedLinkDecode(w, decoder, decodeErr) {
		return
	}
	se, ok := s.readSession(w, r)
	if !ok {
		return
	}
	if !s.canApproveSharedLink(se, currentUser(r)) {
		writeError(w, http.StatusForbidden, "this sign-in cannot link a device", "shared_link_forbidden")
		return
	}
	if s.sharedLinkOrigin() == "" {
		writeError(w, http.StatusConflict, "the server needs a public HTTPS address to link this TV", "shared_link_public_url")
		return
	}
	device, ok := s.findSharedDevice(w, r, body.Code)
	if ok {
		writeJSON(w, http.StatusOK, struct {
			Device     string `json:"device"`
			RequestID  string `json:"request_id"`
			SingleCode bool   `json:"single_code,omitempty"`
		}{device.Device, device.RequestID, s.linkNumericPilot && matchesNumericLinkCode(body.Code, sharedDeviceFingerprint(device.PublicKey))})
	}
}

// approveSharedLink: POST /api/auth/link/shared/approve approves the TV key and publishes a server offer.
func (s *Server) approveSharedLink(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Code         string `json:"code"`
		RequestID    string `json:"request_id"`
		Verification string `json:"verification"`
		Scope        string `json:"scope"`
		ProfileID    string `json:"profile_id" api:"optional"`
	}
	decoder := sharedLinkDecoder(w, r)
	decodeErr := decoder.Decode(&body)
	if !completeSharedLinkDecode(w, decoder, decodeErr) {
		return
	}
	se, ok := s.readSession(w, r)
	if !ok {
		return
	}
	u := currentUser(r)
	if !s.canApproveSharedLink(se, u) {
		writeError(w, http.StatusForbidden, "this sign-in cannot link a device", "shared_link_forbidden")
		return
	}
	valid := (body.Scope == "friend" && se.Via == "friend" && u.IsFriend && body.ProfileID == "") ||
		(body.Scope == "household" && !u.IsFriend && body.ProfileID == "") ||
		(body.Scope == "profile" && u.IsAdmin && body.ProfileID != "")
	if !valid {
		writeError(w, http.StatusForbidden, "this sign-in cannot grant the selected access", "shared_link_forbidden")
		return
	}
	origin := s.sharedLinkOrigin()
	if origin == "" {
		writeError(w, http.StatusConflict, "the server needs a public HTTPS address to link this TV", "shared_link_public_url")
		return
	}
	if body.Scope == "profile" {
		target, err := s.store.GetUser(r.Context(), body.ProfileID)
		if err != nil {
			s.fail(w, err)
			return
		}
		if target == nil || target.IsAdmin || target.IsFriend {
			writeError(w, http.StatusNotFound, "no such household profile", "shared_link_profile_missing")
			return
		}
	}
	key := "shared-link-approve:" + clientIP(r)
	if !s.limiter.Attempt(key) {
		writeError(w, http.StatusTooManyRequests, auth.ErrTooManyAttempts.Error(), "shared_link_rate_limited")
		return
	}
	device, ok := s.findSharedDevice(w, r, body.Code)
	if !ok {
		return
	}
	sum := sharedDeviceFingerprint(device.PublicKey)
	verification := strings.ToLower(strings.ReplaceAll(strings.ReplaceAll(body.Verification, "-", ""), " ", ""))
	verified := subtle.ConstantTimeCompare([]byte(verification), []byte(hex.EncodeToString(sum[:6]))) == 1
	if body.Verification == "" {
		verified = s.linkNumericPilot && matchesNumericLinkCode(body.Code, sum)
	}
	if body.RequestID != device.RequestID || !verified {
		writeError(w, http.StatusConflict, "the verification code does not match the TV", "shared_link_verification")
		return
	}
	offer := sharedLinkOffer{
		id: sharedLinkRandom(), challenge: sharedLinkRandom(), origin: origin, request: device,
		approver: se.UserID, session: se.TokenHash, scope: body.Scope, profileID: body.ProfileID,
		expires: time.Now().Add(sharedLinkLifetime),
	}
	if !s.sharedLinks.add(offer) {
		writeError(w, http.StatusTooManyRequests, "too many devices are waiting to link", "shared_link_rate_limited")
		return
	}
	payload := map[string]string{"code": body.Code, "request_id": device.RequestID, "origin": origin, "offer_id": offer.id}
	if !s.sharedBroker(w, r, "offer", payload, nil) {
		return
	}
	s.limiter.Succeed(key)
	writeJSON(w, http.StatusOK, map[string]string{"device": device.Device})
}

// sharedLinkChallenge: POST /api/auth/link/shared/challenge returns a challenge for a live offer.
func (s *Server) sharedLinkChallenge(w http.ResponseWriter, r *http.Request) {
	var body struct {
		OfferID string `json:"offer_id"`
	}
	decoder := sharedLinkDecoder(w, r)
	decodeErr := decoder.Decode(&body)
	if !completeSharedLinkDecode(w, decoder, decodeErr) {
		return
	}
	offer, ok := s.sharedLinks.get(body.OfferID, false)
	if !ok || offer.origin != s.sharedLinkOrigin() {
		writeError(w, http.StatusNotFound, "the device offer expired; get a new TV code", "shared_link_expired")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"challenge": offer.challenge})
}

// claimSharedLink: POST /api/auth/link/shared/claim issues a device session for valid TV proof.
type sharedLinkClaimAnswer struct {
	Token        string `json:"token"`
	ServerID     string `json:"server_id,omitempty"`
	LocalProxyIP string `json:"local_proxy_ip,omitempty"`
	LANTLSPin    string `json:"lan_tls_pin,omitempty"`
	LANTLSPort   int    `json:"lan_tls_port,omitempty"`
}

// This is a reachability hint for the app. It still verifies TLS and the server identity.
func sharedLinkProxyIP(r *http.Request) string {
	if r.TLS != nil {
		return ""
	}
	peer, err := netip.ParseAddrPort(r.RemoteAddr)
	if err != nil {
		return ""
	}
	ip := peer.Addr().Unmap()
	if ip.Is4() && ip.IsPrivate() {
		return ip.String()
	}
	return ""
}

func (s *Server) claimSharedLink(w http.ResponseWriter, r *http.Request) {
	var body struct {
		OfferID   string `json:"offer_id"`
		Signature string `json:"signature"`
	}
	decoder := sharedLinkDecoder(w, r)
	decodeErr := decoder.Decode(&body)
	if !completeSharedLinkDecode(w, decoder, decodeErr) {
		return
	}
	offer, ok := s.sharedLinks.get(body.OfferID, false)
	if !ok || offer.origin != s.sharedLinkOrigin() {
		writeError(w, http.StatusNotFound, "the device offer expired; get a new TV code", "shared_link_expired")
		return
	}
	public, _ := sharedDeviceKey(offer.request.PublicKey)
	signature, err := hex.DecodeString(body.Signature)
	message := strings.Join([]string{"arc-device-claim-v1", offer.origin, offer.request.RequestID, offer.id, offer.challenge}, "\n")
	sum := sha256.Sum256([]byte(message))
	if err != nil || len(signature) > 72 || public == nil || !ecdsa.VerifyASN1(public, sum[:], signature) {
		writeError(w, http.StatusForbidden, "device verification failed", "shared_link_verification")
		return
	}
	if _, ok := s.sharedLinks.get(offer.id, true); !ok {
		writeError(w, http.StatusNotFound, "the device offer expired; get a new TV code", "shared_link_expired")
		return
	}
	se, err := s.store.GetSession(r.Context(), offer.session)
	if err != nil {
		s.fail(w, err)
		return
	}
	u, err := s.store.GetUser(r.Context(), offer.approver)
	if err != nil {
		s.fail(w, err)
		return
	}
	if !s.canApproveSharedLink(se, u) || (offer.scope == "profile" && !u.IsAdmin) ||
		(offer.scope == "friend" && (!u.IsFriend || se.Via != "friend")) ||
		(offer.scope == "household" && u.IsFriend) {
		writeError(w, http.StatusForbidden, "the approval is no longer valid", "shared_link_forbidden")
		return
	}
	var token string
	switch offer.scope {
	case "profile":
		raw, hash := auth.NewToken()
		created, err := s.store.CreateBoundSession(r.Context(), hash, offer.profileID, r.UserAgent(), offer.request.Device)
		if err != nil {
			s.fail(w, err)
			return
		}
		if !created {
			writeError(w, http.StatusNotFound, "no such household profile", "shared_link_profile_missing")
			return
		}
		token = raw
	case "friend":
		token, err = s.deviceSession(r, u.ID, "friend", offer.request.Device)
	case "household":
		token, err = s.deviceSession(r, "", "password", offer.request.Device)
	}
	if err != nil {
		s.fail(w, err)
		return
	}
	s.log.Info("shared device linked", "scope", offer.scope)
	answer := sharedLinkClaimAnswer{Token: token}
	if id, err := s.store.Setting(r.Context(), "server_id"); err == nil && id != "" {
		answer.ServerID = id
		answer.LocalProxyIP = sharedLinkProxyIP(r)
		if s.linkLANPin != "" && s.linkLANPort != nil {
			if port := s.linkLANPort(); port > 0 && port <= 65535 {
				answer.LANTLSPin = s.linkLANPin
				answer.LANTLSPort = port
			}
		}
	}
	writeJSON(w, http.StatusOK, answer)
}
