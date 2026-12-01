package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"ams/internal/auth"
	"ams/internal/store"
)

func TestProfileBoundDeviceAccess(t *testing.T) {
	s, viewer := securityServer(t)
	ctx := t.Context()
	admin, err := s.store.CreateUser(ctx, "Owner", true, "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	pinHash, err := auth.Hash("1234")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.store.UpdateUser(ctx, viewer.ID, store.UserUpdate{PINHash: &pinHash}); err != nil {
		t.Fatal(err)
	}
	other, err := s.store.CreateUser(ctx, "Another household profile", false, "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	friend, err := s.store.CreateProfile(ctx, store.User{Name: "A friend", IsFriend: true}, "", 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, session := range []struct{ token, profile, via string }{
		{"owner", admin.ID, "password"}, {"viewer", viewer.ID, "password"}, {"friend", friend.ID, "friend"},
	} {
		if err := s.store.CreateSession(ctx, auth.HashToken(session.token), session.profile, session.via, ""); err != nil {
			t.Fatal(err)
		}
	}
	handler := New(Deps{Store: s.store, Settings: s.settings, Log: s.log})
	call := func(method, path, bearer, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, "https://arc.example/api/v1"+path, strings.NewReader(body))
		req.RemoteAddr = "203.0.113.12:1234"
		if bearer != "" {
			req.Header.Set("Authorization", "Bearer "+bearer)
		}
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		return w
	}
	expect := func(w *httptest.ResponseRecorder, status int) {
		t.Helper()
		if w.Code != status {
			t.Fatalf("HTTP %d, want %d: %s", w.Code, status, w.Body.String())
		}
	}
	decode := func(w *httptest.ResponseRecorder, out any) {
		t.Helper()
		expect(w, http.StatusOK)
		if err := json.Unmarshal(w.Body.Bytes(), out); err != nil {
			t.Fatal(err)
		}
	}
	var link struct{ Code, Poll string }
	start := func() {
		t.Helper()
		decode(call("POST", "/auth/link", "", `{"device":"Family TV"}`), &link)
	}
	approve := func(bearer, id string) *httptest.ResponseRecorder {
		return call("POST", "/auth/link/approve-profile", bearer, `{"code":"`+link.Code+`","profile_id":"`+id+`"}`)
	}
	poll := func() string {
		t.Helper()
		var result struct{ Token string }
		decode(call("GET", "/auth/link/"+link.Poll, "", ""), &result)
		if result.Token == "" {
			t.Fatal("TV got an empty token")
		}
		return result.Token
	}
	status := func(token string) authStatusDTO {
		t.Helper()
		var state authStatusDTO
		decode(call("GET", "/auth/status", token, ""), &state)
		return state
	}

	start()
	expect(approve("viewer", viewer.ID), 403)
	expect(approve("friend", viewer.ID), 403)
	expect(approve("owner", ""), 400)
	expect(approve("owner", admin.ID), 404)
	expect(approve("owner", friend.ID), 404)
	expect(approve("owner", viewer.ID), 200)
	token := poll()
	expect(call("GET", "/auth/link/"+link.Poll, "", ""), 404)

	state := status(token)
	if !state.SignedIn || state.Profile != nil || state.PasswordSession || state.Bypass ||
		len(state.Profiles) != 1 || state.Profiles[0].ID != viewer.ID || !state.Profiles[0].HasPIN {
		t.Fatalf("locked scoped status: %+v", state)
	}
	expect(call("GET", "/libraries", token, ""), 401)
	expect(call("POST", "/auth/profile", token, `{"id":"`+admin.ID+`","pin":"1234"}`), 403)
	expect(call("POST", "/auth/profile", token, `{"id":"`+viewer.ID+`","pin":"0000"}`), 401)
	expect(call("POST", "/auth/profile", token, `{"id":"`+viewer.ID+`","pin":"1234"}`), 200)
	state = status(token)
	if state.Profile == nil || state.Profile.ID != viewer.ID || len(state.Profiles) != 1 {
		t.Fatalf("unlocked scoped status: %+v", state)
	}
	expect(call("GET", "/libraries", token, ""), 200)
	expect(call("GET", "/profiles", token, ""), 403)
	expect(call("GET", "/settings", token, ""), 403)
	expect(call("POST", "/auth/profile", token, `{"id":"`+other.ID+`"}`), 403)

	start()
	expect(call("POST", "/auth/link/approve", token, `{"code":"`+link.Code+`"}`), 403)
	expect(call("DELETE", "/auth/profile", token, ""), 204)
	expect(call("GET", "/libraries", token, ""), 401)
	devices, err := s.store.ListSessions(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var found bool
	for _, device := range devices {
		if device.TokenHash == auth.HashToken(token) {
			found = true
			if device.UserID != viewer.ID || device.UserName != viewer.Name {
				t.Fatalf("locked device lost its assignment: %+v", device)
			}
		}
	}
	if !found {
		t.Fatal("locked device missing from the device list")
	}
	expect(call("DELETE", "/devices/"+auth.HashToken(token), "owner", ""), 204)
	if state := status(token); state.SignedIn || len(state.Profiles) != 0 {
		t.Fatalf("revoked device status: %+v", state)
	}

	expect(approve("owner", other.ID), 200)
	unpinned := poll()
	if state := status(unpinned); state.Profile == nil || state.Profile.ID != other.ID {
		t.Fatalf("unpinned device status: %+v", state)
	}
	expect(call("DELETE", "/auth/profile", unpinned, ""), 204)
	expect(call("DELETE", "/profiles/"+other.ID, "owner", ""), 204)
	if state := status(unpinned); state.SignedIn {
		t.Fatalf("deleting a profile left its locked device signed in: %+v", state)
	}

	// Existing household and friend links still issue their established session types.
	for _, bearer := range []string{"owner", "friend"} {
		start()
		expect(call("POST", "/auth/link/approve", bearer, `{"code":"`+link.Code+`"}`), 200)
		state := status(poll())
		if bearer == "owner" && (!state.PasswordSession || state.Profile != nil || len(state.Profiles) != 2) {
			t.Fatalf("household link changed: %+v", state)
		}
		if bearer == "friend" && (!state.Friend || state.Profile == nil || state.Profile.ID != friend.ID || len(state.Profiles) != 0) {
			t.Fatalf("friend link changed: %+v", state)
		}
	}
}

func TestDeviceLinkApprovalIsSingleWinner(t *testing.T) {
	var links linkCodes
	code, _, ok := links.add("TV", "203.0.113.12")
	if !ok {
		t.Fatal("failed to create a link")
	}
	attempts := make(chan *linkRequest, 2)
	for range 2 {
		go func() { attempts <- links.reserve(code) }()
	}
	first, second := <-attempts, <-attempts
	if (first == nil) == (second == nil) {
		t.Fatal("expected exactly one reservation")
	}
	if first == nil {
		first = second
	}
	links.finish(first, "")
	retry := links.reserve(code)
	if retry == nil {
		t.Fatal("failed issuance should allow a retry")
	}
	links.finish(retry, "session")
	if links.reserve(code) != nil {
		t.Fatal("approved code accepted a second reservation")
	}
}
