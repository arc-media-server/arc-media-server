package api

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"ams/internal/auth"
)

func TestDownloadActivityIsAdminOnlyAndTracksCurrentRange(t *testing.T) {
	x := downloadTransferFixture(t, false)
	ctx := t.Context()
	admin, err := x.s.store.CreateUser(ctx, "Inspector", true, "blue", "", "")
	if err != nil {
		t.Fatal(err)
	}
	adminToken := "download-activity-inspector"
	if err := x.s.store.CreateSession(ctx, auth.HashToken(adminToken), admin.ID, "password", ""); err != nil {
		t.Fatal(err)
	}
	if err := x.s.store.SetSessionDevice(ctx, x.d.SessionHash, "Arc Android"); err != nil {
		t.Fatal(err)
	}
	request := func(token string, status int) []downloadActivityDTO {
		t.Helper()
		req, err := http.NewRequestWithContext(ctx, "GET", x.server.URL+"/api/v1/download-activity", nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+token)
		res, err := x.server.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		data, err := io.ReadAll(res.Body)
		if err != nil || res.StatusCode != status {
			t.Fatalf("download activity: %d %s %v", res.StatusCode, data, err)
		}
		if status != 200 {
			return nil
		}
		for _, private := range []string{x.d.SessionHash, x.d.SourcePath} {
			if strings.Contains(string(data), private) {
				t.Fatal("download activity exposed source or session provenance")
			}
		}
		var rows []downloadActivityDTO
		if err := json.Unmarshal(data, &rows); err != nil {
			t.Fatal(err)
		}
		return rows
	}
	request(x.token, 403)
	if got := request(adminToken, 200); len(got) != 0 {
		t.Fatalf("ready file appeared as active: %+v", got)
	}

	report, done, ok := x.m.BeginTransfer(x.d, 300)
	if !ok {
		t.Fatal("could not admit fixture transfer")
	}
	defer done()
	report(100)
	rows := request(adminToken, 200)
	if len(rows) != 1 {
		t.Fatalf("expected one active transfer, got %+v", rows)
	}
	row := rows[0]
	if row.ID != x.d.ID || row.Item.Title != "Fixture" || row.Profile.Name == "" || row.Device != "Arc Android" ||
		row.State != "transferring" || row.TransferBytes != 300 || row.SentBytes == nil || *row.SentBytes != 100 {
		t.Fatalf("unexpected active download: %+v", row)
	}
	done()
	_, releaseAsset, ok := x.m.BeginTransfer(x.d, 0)
	if !ok {
		t.Fatal("could not admit fixture asset")
	}
	defer releaseAsset()
	if got := request(adminToken, 200); len(got) != 0 {
		t.Fatalf("completed transfer or caption appeared as active: %+v", got)
	}
}
