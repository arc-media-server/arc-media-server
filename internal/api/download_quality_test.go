package api

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"ams/internal/probe"
	"ams/internal/store"
)

func TestConvertedDownloadPresets(t *testing.T) {
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("FFmpeg is required")
	}
	ffprobe, err := exec.LookPath("ffprobe")
	if err != nil {
		t.Skip("ffprobe is required")
	}
	x := downloadTransferFixture(t, false)
	root := t.TempDir()
	x.m.ConfigureBundles(root, "", nil, nil)
	inspect := probe.New(ffprobe).Probe
	verifying, resume := make(chan struct{}), make(chan struct{})
	x.m.ConfigureConversion(func() string { return ffmpeg }, func(ctx context.Context, path string) (*probe.Result, error) {
		if filepath.Base(path) == "media.mp4" {
			select {
			case verifying <- struct{}{}:
			case <-ctx.Done():
				return nil, ctx.Err()
			}
			select {
			case <-resume:
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}
		return inspect(ctx, path)
	}, nil)
	prepareCtx, stop := context.WithCancel(t.Context())
	var workers sync.WaitGroup
	defer func() {
		stop()
		workers.Wait()
	}()
	source, err := x.s.store.DownloadSource(t.Context(), x.d)
	if err != nil {
		t.Fatal(err)
	}
	input := filepath.Join(t.TempDir(), "source.mkv")
	clip := exec.CommandContext(t.Context(), ffmpeg, "-v", "error",
		"-f", "lavfi", "-i", "testsrc2=size=1920x1080:rate=4:duration=2",
		"-f", "lavfi", "-i", "sine=frequency=440:duration=2",
		"-map", "0:v", "-map", "1:a", "-map", "1:a", "-c:v", "libx264", "-threads", "2",
		"-preset", "ultrafast", "-c:a", "aac", "-metadata:s:a:0", "language=eng",
		"-metadata:s:a:1", "language=fra", "-disposition:a:0", "0", "-disposition:a:1", "default", input)
	if out, err := clip.CombinedOutput(); err != nil {
		t.Fatalf("create source clip: %v %s", err, out)
	}
	info, err := os.Stat(input)
	if err != nil {
		t.Fatal(err)
	}
	file := store.MediaFile{LibraryID: source.LibraryID, Path: input, Size: info.Size(), ModTime: info.ModTime().Unix()}
	file.ID, err = x.s.store.SaveFile(t.Context(), &file, 1, 1)
	if err != nil {
		t.Fatal(err)
	}
	if err = x.s.store.SetFileItems(t.Context(), file.ID, []string{x.d.ItemID}, 0); err != nil {
		t.Fatal(err)
	}
	request := func(method, path, body string, status int) []byte {
		t.Helper()
		req, err := http.NewRequestWithContext(t.Context(), method, x.server.URL+"/api/v1"+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+x.token)
		req.Header.Set("Content-Type", "application/json")
		res, err := x.server.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		data, err := io.ReadAll(res.Body)
		if err != nil || res.StatusCode != status {
			t.Fatalf("%s %s: status %d, body %s, read error %v", method, path, res.StatusCode, data, err)
		}
		return data
	}
	var caps serverCapabilities
	if err := json.Unmarshal(request("GET", "/capabilities", "", 200), &caps); err != nil {
		t.Fatal(err)
	}
	if !caps.Features["downloads_converted"].Available || len(caps.DownloadQualities) != 3 {
		t.Fatalf("missing download qualities: %+v", caps)
	}
	body := func(quality, key string) string {
		return fmt.Sprintf(`{"item_id":%q,"file_id":%d,"mode":"converted","quality":%q,"idempotency_key":%q}`, x.d.ItemID, file.ID, quality, key)
	}
	request("POST", "/downloads", body("4k", "unsupported"), 422)
	for _, q := range caps.DownloadQualities {
		var d store.Download
		if err := json.Unmarshal(request("POST", "/downloads", body(q.ID, q.ID), 201), &d); err != nil {
			t.Fatal(err)
		}
		if d.Mode != "converted" || d.Quality != q.ID || d.Size != 0 || d.State != "preparing" || d.ProgressPercent != nil {
			t.Fatalf("unexpected preparing descriptor: %+v", d)
		}
		if got := request("POST", "/downloads", body(q.ID, q.ID), 200); !bytes.Contains(got, []byte(d.ID)) {
			t.Fatalf("idempotent request changed identity: %s", got)
		}
		other := "480p"
		if other == q.ID {
			other = "1080p"
		}
		request("POST", "/downloads", body(other, q.ID), 409)
		dl, err := x.s.store.Download(t.Context(), x.d.UserID, x.d.SessionHash, d.ID)
		if err != nil {
			t.Fatal(err)
		}
		done := make(chan error, 1)
		workers.Go(func() { done <- x.m.Prepare(prepareCtx, dl) })
		select {
		case <-verifying:
		case err := <-done:
			t.Fatalf("conversion exited before verifying: %v", err)
		case <-t.Context().Done():
			t.Fatal("conversion did not reach verification")
		}
		path := "/downloads/" + d.ID
		var active store.Download
		if err := json.Unmarshal(request("GET", path, "", 200), &active); err != nil {
			t.Fatal(err)
		}
		if active.State != "preparing" || active.ProgressPercent == nil || *active.ProgressPercent != 99 {
			t.Fatalf("expected 99%% during verification: %+v", active)
		}
		if q.ID == "1080p" {
			var list struct {
				Items []store.Download
			}
			if err := json.Unmarshal(request("GET", "/downloads", "", 200), &list); err != nil {
				t.Fatal(err)
			}
			found := false
			for _, record := range list.Items {
				if record.ID == x.d.ID && record.ProgressPercent != nil {
					t.Fatal("original download reported conversion progress")
				}
				if record.ID == d.ID && record.ProgressPercent != nil && *record.ProgressPercent == 99 {
					found = true
				}
			}
			if !found {
				t.Fatal("active conversion missing from the list or missing its percentage")
			}
		}
		request("GET", path+"/manifest", "", 409)
		resume <- struct{}{}
		if err = <-done; err != nil {
			t.Fatal(err)
		}
		d = store.Download{}
		if err = json.Unmarshal(request("GET", path, "", 200), &d); err != nil {
			t.Fatal(err)
		}
		if d.State != "ready" || d.Size <= 0 || d.ProgressPercent == nil || *d.ProgressPercent != 100 {
			t.Fatalf("conversion did not publish: %+v", d)
		}
		var manifest downloadManifest
		if err = json.Unmarshal(request("GET", path+"/manifest", "", 200), &manifest); err != nil {
			t.Fatal(err)
		}
		if manifest.Quality != q.ID || manifest.Mode != "converted" || len(manifest.Assets) != 1 {
			t.Fatalf("unexpected manifest: %+v", manifest)
		}
		streams := manifest.Item.Streams
		if len(streams) != 2 || streams[0].Codec != "h264" || streams[0].Height != q.MaxHeight ||
			streams[1].Codec != "aac" || streams[1].Channels != 2 || streams[1].Language != "fra" {
			t.Fatalf("incorrect output streams for %s: %+v", q.ID, streams)
		}
		asset := manifest.Assets[0]
		media := request("GET", strings.TrimPrefix(asset.URL, "/api/v1"), "", 200)
		hash := sha256.Sum256(media)
		if asset.MediaType != "video/mp4" || int64(len(media)) != d.Size || d.Size != asset.Size ||
			d.SHA256 != asset.SHA256 || d.SHA256 != hex.EncodeToString(hash[:]) {
			t.Fatal("converted media did not match descriptor and manifest")
		}
		assetPath := "/assets/" + asset.ID
		converted := *x
		converted.d = dl
		r, chunk := converted.request(t, "GET", assetPath, "bytes=16-31", "")
		if r.StatusCode != 206 || !bytes.Equal(chunk, media[16:32]) || !strings.Contains(r.Header.Get("Content-Disposition"), ".mp4") {
			t.Fatalf("converted range mismatch: %d %v", r.StatusCode, r.Header)
		}
		// A missing derivative must never fall back to serving the original.
		if err = os.RemoveAll(filepath.Join(root, d.ID)); err != nil {
			t.Fatal(err)
		}
		request("GET", path+"/manifest", "", 409)
		request("HEAD", path+assetPath, "", 409)
		request("DELETE", path, "", 204)
	}
}
