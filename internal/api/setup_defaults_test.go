package api

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"ams/internal/settings"
	"ams/internal/store"
)

func TestSetupAutomaticTrashDefault(t *testing.T) {
	for _, tc := range []struct {
		name, saved string
		configured  bool
		want        bool
	}{
		{name: "new server", want: true},
		{name: "saved off", saved: "0"},
		{name: "saved on", saved: "1", want: true},
		{name: "configured server without saved choice", configured: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := t.Context()
			st, err := store.Open(ctx, filepath.Join(t.TempDir(), "setup.db"), store.Options{})
			if err != nil {
				t.Fatal(err)
			}
			defer st.Close()
			if tc.saved != "" {
				if err := st.SetSetting(ctx, "empty_trash_enabled", tc.saved); err != nil {
					t.Fatal(err)
				}
			}
			if tc.configured {
				if _, err := st.CreateUser(ctx, "Owner", true, "blue", "", ""); err != nil {
					t.Fatal(err)
				}
			}
			current, err := settings.Load(ctx, st)
			if err != nil {
				t.Fatal(err)
			}
			s := &Server{
				store:    st,
				settings: func() settings.Settings { return current },
				applySettings: func(ctx context.Context, _, next settings.Settings) error {
					if err := settings.Save(ctx, st, next); err != nil {
						return err
					}
					current = next
					return nil
				},
				log: slog.New(slog.DiscardHandler),
			}
			r := httptest.NewRequest(http.MethodPost, "http://localhost/api/auth/setup",
				strings.NewReader(`{"name":"Owner","password":"setup-fixture-password"}`)).WithContext(ctx)
			w := httptest.NewRecorder()
			s.setup(w, r)
			status := http.StatusCreated
			if tc.configured {
				status = http.StatusConflict
			}
			if w.Code != status {
				t.Fatalf("setup returned %d, want %d: %s", w.Code, status, w.Body.String())
			}
			reloaded, err := settings.Load(ctx, st)
			if err != nil || reloaded.EmptyTrashEnabled != tc.want || current.EmptyTrashEnabled != tc.want {
				t.Fatalf("automatic trash: live=%v saved=%v want=%v err=%v", current.EmptyTrashEnabled, reloaded.EmptyTrashEnabled, tc.want, err)
			}
		})
	}
}
