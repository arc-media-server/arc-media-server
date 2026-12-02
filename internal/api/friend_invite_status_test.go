package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"ams/internal/auth"
	"ams/internal/store"
)

func TestFriendInviteExpiryIsAvailableInManagedProfiles(t *testing.T) {
	s, _ := securityServer(t)
	token, hash := auth.NewToken()
	expires := time.Now().Add(-time.Minute).Unix()
	friend, err := s.store.CreateProfile(t.Context(), store.User{Name: "Guest", IsFriend: true}, hash, expires)
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest(http.MethodGet, "/api/profiles", nil)
	w := httptest.NewRecorder()
	s.listProfiles(w, r)
	var profiles []map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &profiles); err != nil || w.Code != http.StatusOK {
		t.Fatalf("profiles status = %d, error %v", w.Code, err)
	}
	seen := false
	for _, p := range profiles {
		if p["id"] != friend.ID {
			if _, ok := p["invite_expires_at"]; ok {
				t.Fatal("a household profile returned an invite deadline")
			}
			continue
		}
		seen = true
		if p["invite_expires_at"] != float64(expires) || p["invite_token"] != nil || p["invite_hash"] != nil {
			t.Fatal("the list should contain only the friend’s invite deadline")
		}
	}
	if !seen {
		t.Fatal("the friend is missing from the list")
	}

	r = httptest.NewRequest(http.MethodGet, "/api/invites/fixture", nil)
	r.SetPathValue("token", token)
	w = httptest.NewRecorder()
	s.getInvite(w, r)
	if w.Code != http.StatusNotFound {
		t.Fatalf("expired invite lookup status = %d", w.Code)
	}
}
