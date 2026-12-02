package api

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"ams/internal/auth"
	"ams/internal/settings"
)

func TestSharedDeviceOfferRejectsRevokedApproval(t *testing.T) {
	s, viewer := securityServer(t)
	s.settings = func() settings.Settings {
		return settings.Settings{RemoteAccess: true, PublicURL: "https://arc.example.test"}
	}
	admin, err := s.store.CreateUser(t.Context(), "Owner", true, "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	_, adminSession := auth.NewToken()
	if err := s.store.CreateSession(t.Context(), adminSession, admin.ID, "password", ""); err != nil {
		t.Fatal(err)
	}
	secret, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	pub := make([]byte, 65)
	pub[0] = 4
	secret.X.FillBytes(pub[1:33])
	secret.Y.FillBytes(pub[33:])
	offer := sharedLinkOffer{
		id: sharedLinkRandom(), challenge: sharedLinkRandom(), origin: s.sharedLinkOrigin(),
		request:  sharedDeviceRequest{RequestID: sharedLinkRandom(), Device: "Fixture TV", PublicKey: hex.EncodeToString(pub)},
		approver: admin.ID, session: adminSession, scope: "profile", profileID: viewer.ID,
		expires: time.Now().Add(time.Minute),
	}
	if !s.sharedLinks.add(offer) {
		t.Fatal("could not add fixture offer")
	}
	if err := s.store.DeleteSession(t.Context(), adminSession); err != nil {
		t.Fatal(err)
	}
	message := strings.Join([]string{"arc-device-claim-v1", offer.origin, offer.request.RequestID, offer.id, offer.challenge}, "\n")
	digest := sha256.Sum256([]byte(message))
	sig, err := ecdsa.SignASN1(rand.Reader, secret, digest[:])
	if err != nil {
		t.Fatal(err)
	}
	body := fmt.Sprintf(`{"offer_id":%q,"signature":%q}`, offer.id, hex.EncodeToString(sig))
	for _, expected := range []int{http.StatusForbidden, http.StatusNotFound} {
		req := httptest.NewRequest(http.MethodPost, "https://arc.example.test/api/v1/auth/link/shared/claim", strings.NewReader(body))
		res := httptest.NewRecorder()
		s.claimSharedLink(res, req)
		if res.Code != expected {
			t.Fatalf("got %d, want %d: %s", res.Code, expected, res.Body.String())
		}
	}
	sessions, err := s.store.ListSessions(t.Context())
	if err != nil || len(sessions) != 0 {
		t.Fatalf("claim after revocation left %d sessions, err=%v", len(sessions), err)
	}
}

func TestSharedLinkProxyIP(t *testing.T) {
	for _, tc := range []struct {
		address string
		want    string
	}{
		{"192.168.1.4:1234", "192.168.1.4"},
		{"[::ffff:10.5.1.4]:1234", "10.5.1.4"},
		{"127.0.0.1:1234", ""},
		{"203.0.113.4:1234", ""},
		{"host.example:1234", ""},
	} {
		r := httptest.NewRequest(http.MethodPost, "http://arc.example.test", nil)
		r.RemoteAddr = tc.address
		r.Header.Set("X-Forwarded-For", "192.168.1.9")
		if got := sharedLinkProxyIP(r); got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.address, got, tc.want)
		}
	}
	r := httptest.NewRequest(http.MethodPost, "https://arc.example.test", nil)
	r.RemoteAddr = "192.168.1.4:1234"
	if got := sharedLinkProxyIP(r); got != "" {
		t.Errorf("direct TLS request reported a reverse proxy: %s", got)
	}
}
