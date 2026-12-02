package store

import (
	"testing"
	"time"
)

func TestAcceptInviteChecksCurrentTokenAndEndsOldSessions(t *testing.T) {
	s := openTest(t)
	ctx := t.Context()
	expires := time.Now().Add(time.Hour).Unix()
	friend, err := s.CreateProfile(ctx, User{Name: "Friend", IsFriend: true, PasswordHash: "old-password"}, "old-invite", expires)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.CreateSession(ctx, "old-session", friend.ID, "friend", "fixture"); err != nil {
		t.Fatal(err)
	}
	if err := s.SetInvite(ctx, friend.ID, "expired-invite", time.Now().Add(-time.Hour).Unix()); err != nil {
		t.Fatal(err)
	}
	if accepted, err := s.AcceptInvite(ctx, friend.ID, "expired-invite", "wrong-password"); err != nil || accepted {
		t.Fatalf("expired invite accepted=%v err=%v", accepted, err)
	}
	if err := s.SetInvite(ctx, friend.ID, "new-invite", expires); err != nil {
		t.Fatal(err)
	}
	if accepted, err := s.AcceptInvite(ctx, friend.ID, "old-invite", "wrong-password"); err != nil || accepted {
		t.Fatalf("replaced invite accepted=%v err=%v", accepted, err)
	}
	if session, err := s.GetSession(ctx, "old-session"); err != nil || session == nil {
		t.Fatalf("old session lost after rejected invite, err=%v", err)
	}
	if accepted, err := s.AcceptInvite(ctx, friend.ID, "new-invite", "new-password"); err != nil || !accepted {
		t.Fatalf("new invite accepted=%v err=%v", accepted, err)
	}
	if accepted, err := s.AcceptInvite(ctx, friend.ID, "new-invite", "replayed-password"); err != nil || accepted {
		t.Fatalf("used invite accepted=%v err=%v", accepted, err)
	}
	if session, err := s.GetSession(ctx, "old-session"); err != nil || session != nil {
		t.Fatalf("old session retained after successful invite, err=%v", err)
	}
	if saved, err := s.GetUser(ctx, friend.ID); err != nil || saved == nil || saved.PasswordHash != "new-password" {
		t.Fatalf("password did not match accepted invite, err=%v", err)
	}
}
