package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"ams/internal/auth"
	"ams/internal/store"
)

func TestFriendInviteAppRedemptionRequiresHTTPSAndCreatesDeviceSession(t *testing.T) {
	s, _ := securityServer(t)
	token, hash := auth.NewToken()
	friend, err := s.store.CreateProfile(t.Context(), store.User{Name: "Guest", IsFriend: true}, hash, time.Now().Add(time.Hour).Unix())
	if err != nil {
		t.Fatal(err)
	}
	redeem := func(scheme string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodPost, scheme+"://arc.example/api/invites/"+token, strings.NewReader(`{"password":"fixture-password","device":"Fixture phone"}`))
		r.SetPathValue("token", token)
		w := httptest.NewRecorder()
		s.acceptInvite(w, r)
		return w
	}
	if w := redeem("http"); w.Code != http.StatusBadRequest {
		t.Fatalf("HTTP app redemption status = %d", w.Code)
	}
	w := redeem("https")
	if w.Code != http.StatusOK || len(w.Result().Cookies()) != 0 || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("unexpected HTTPS app response: status %d or incorrect cookie/cache headers", w.Code)
	}
	var response struct {
		Token string `json:"token"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil || response.Token == "" {
		t.Fatal("app redemption did not return a token")
	}
	session, err := s.store.GetSession(t.Context(), auth.HashToken(response.Token))
	if err != nil || session == nil || session.UserID != friend.ID || session.Via != "friend" || session.Device != "Fixture phone" {
		t.Fatal("the token did not open the named friend device session")
	}
	if w := redeem("https"); w.Code != http.StatusNotFound {
		t.Fatalf("reused app invite status = %d", w.Code)
	}
}
