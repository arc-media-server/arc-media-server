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

func TestFriendHandoffRequiresFriendCookieAndRedeemsOnlyOnce(t *testing.T) {
	s, household := securityServer(t)
	friend, err := s.store.CreateProfile(t.Context(), store.User{Name: "Guest", IsFriend: true}, "", 0)
	if err != nil {
		t.Fatal(err)
	}
	browser, browserHash := auth.NewToken()
	if err := s.store.CreateSession(t.Context(), browserHash, friend.ID, "friend", "fixture browser"); err != nil {
		t.Fatal(err)
	}
	householdToken, householdHash := auth.NewToken()
	if err := s.store.CreateSession(t.Context(), householdHash, household.ID, "password", "fixture browser"); err != nil {
		t.Fatal(err)
	}

	issue := func(scheme, token string, cookie bool) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodPost, scheme+"://arc.example/api/auth/friend-handoff", nil)
		if cookie {
			r.AddCookie(&http.Cookie{Name: sessionCookie, Value: token})
		} else {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		w := httptest.NewRecorder()
		s.signedIn(s.issueFriendHandoff)(w, r)
		return w
	}
	claim := func(scheme, code string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodPost, scheme+"://arc.example/api/auth/friend-handoff/claim",
			strings.NewReader(`{"code":"`+code+`","device":"Fixture phone"}`))
		w := httptest.NewRecorder()
		s.claimFriendHandoff(w, r)
		return w
	}
	prepare := func() string {
		t.Helper()
		w := issue("https", browser, true)
		var data friendHandoffDTO
		if err := json.Unmarshal(w.Body.Bytes(), &data); err != nil || w.Code != http.StatusOK ||
			data.Code == "" || data.ExpiresIn != 120 || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("unexpected prepare response: status %d, error %v", w.Code, err)
		}
		return data.Code
	}

	if got := issue("https", householdToken, true).Code; got != http.StatusForbidden {
		t.Fatalf("household issued a friend handoff: HTTP %d", got)
	}
	if got := issue("https", browser, false).Code; got != http.StatusForbidden {
		t.Fatalf("bearer issued a browser handoff: HTTP %d", got)
	}
	if got := issue("http", browser, true).Code; got != http.StatusBadRequest {
		t.Fatalf("HTTP issue status %d", got)
	}

	old, code := prepare(), prepare()
	if got := claim("https", old).Code; got != http.StatusNotFound {
		t.Fatalf("superseded code status %d", got)
	}
	if got := claim("http", code).Code; got != http.StatusBadRequest {
		t.Fatalf("HTTP claim status %d", got)
	}
	w := claim("https", code)
	var data struct{ Token string }
	if err := json.Unmarshal(w.Body.Bytes(), &data); err != nil || w.Code != http.StatusOK ||
		w.Header().Get("Cache-Control") != "no-store" || len(w.Result().Cookies()) != 0 || data.Token == "" {
		t.Fatalf("unexpected claim response: status %d, error %v", w.Code, err)
	}
	session, err := s.store.GetSession(t.Context(), auth.HashToken(data.Token))
	if err != nil || session == nil || session.UserID != friend.ID || session.Via != "friend" || session.Device != "Fixture phone" {
		t.Fatal("the token did not sign in the named device as the issuing friend")
	}
	if got := claim("https", code).Code; got != http.StatusNotFound {
		t.Fatalf("replayed code status %d", got)
	}
	pending := prepare()
	if err := s.store.DeleteSession(t.Context(), browserHash); err != nil {
		t.Fatal(err)
	}
	if got := claim("https", pending).Code; got != http.StatusNotFound {
		t.Fatalf("revoked browser code status %d", got)
	}
}

func TestFriendHandoffExpires(t *testing.T) {
	var handoffs friendHandoffs
	now := time.Now()
	code, ok := handoffs.issue("fixture browser", now)
	if !ok || handoffs.take(code, now.Add(friendHandoffLife)) != "" {
		t.Fatal("an expired handoff was accepted")
	}
}
