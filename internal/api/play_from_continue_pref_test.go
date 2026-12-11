package api

import "testing"

// Old profiles default to opening details. Opting in survives unrelated preference updates.
func TestPlayFromContinuePref(t *testing.T) {
	s, u := securityServer(t)
	p, err := s.loadPrefsFor(t.Context(), u.ID)
	if err != nil || p.PlayFromContinue {
		t.Fatalf("default %v %v, want off", p.PlayFromContinue, err)
	}
	if code := setRemoteQuality(t, s, u, `{"play_from_continue":true}`); code != 200 {
		t.Fatalf("on: got %d", code)
	}
	if p, _ = s.loadPrefsFor(t.Context(), u.ID); !p.PlayFromContinue {
		t.Fatal("not saved")
	}
	if code := setRemoteQuality(t, s, u, `{"auto_skip":true}`); code != 200 {
		t.Fatal(code)
	}
	if p, _ = s.loadPrefsFor(t.Context(), u.ID); !p.PlayFromContinue {
		t.Fatal("lost by another change")
	}
	if code := setRemoteQuality(t, s, u, `{"play_from_continue":false}`); code != 200 {
		t.Fatal(code)
	}
	if p, _ = s.loadPrefsFor(t.Context(), u.ID); p.PlayFromContinue {
		t.Fatal("not turned off")
	}
}
