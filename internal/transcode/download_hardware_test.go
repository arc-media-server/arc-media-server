package transcode

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestDownloadHardwareUsesSelectedDeviceAndPresetLimit(t *testing.T) {
	m := New(filepath.Join(t.TempDir(), "transcode"), nil, nil, slog.New(slog.DiscardHandler))
	m.caps = Capabilities{Checked: true, Devices: []HardwareDevice{
		{ID: "first", Encoder: "h264_nvenc"},
		{ID: "second", Encoder: "h264_vaapi", Device: "/dev/dri/renderD129", Driver: "iHD", LowPower: true},
	}}
	m.UseDevice("second")
	_, device, release, err := m.AcquireDownloadHardware(t.Context())
	if err != nil || device.Encoder != "h264_vaapi" || device.Device != "/dev/dri/renderD129" || device.Driver != "iHD" || !device.LowPower {
		t.Fatalf("download device: %+v, %v", device, err)
	}
	defer release()
	input, video := device.DownloadVideoArgs(SoftwareVideoFilters(720, true, true), 4000)
	if !slices.Equal(input, []string{"-vaapi_device", "/dev/dri/renderD129"}) {
		t.Fatalf("unexpected input arguments %q", input)
	}
	if video[0] != "-vf" || !strings.HasSuffix(video[1], FastToneMapFilter+",format=nv12,hwupload") ||
		!slices.Contains(video, "h264_vaapi") || !slices.Contains(video, "4000k") ||
		!slices.Contains(video, "-low_power") {
		t.Fatalf("offline upload chain, encoder or ceiling missing from %q", video)
	}
}

func TestHardwarePlaybackTakesEncoderFromDownload(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix process fixture")
	}
	bin := filepath.Join(t.TempDir(), "fake-ffmpeg")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\nexec /bin/sleep 60\n"), 0700); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(t.TempDir(), "transcode")
	m := New(dir, func() string { return bin }, nil, slog.New(slog.DiscardHandler))
	m.Configure(dir, 1)
	m.caps.HWEncoder = "h264_nvenc"
	m.caps.Checked = true
	defer m.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	download, device, release, err := m.AcquireDownloadHardware(ctx)
	if err != nil || device.Encoder != "h264_nvenc" {
		t.Fatalf("acquiring download encoder: %+v %v", device, err)
	}
	defer release()
	type result struct {
		session *Session
		err     error
	}
	play := make(chan result, 1)
	go func() {
		s, err := m.Start(Options{Path: "fixture", HWEncoder: "h264_nvenc", AudioStream: -1, BurnSubtitle: -1})
		play <- result{s, err}
	}()
	select {
	case <-download.Done():
		if ctx.Err() != nil {
			t.Fatal("timed out waiting for playback to request the encoder")
		}
	case early := <-play:
		t.Fatalf("playback returned before requesting the encoder: %+v", early)
	}
	select {
	case early := <-play:
		t.Fatalf("playback returned before download finished releasing its encoder: %+v", early)
	default:
	}
	release()
	select {
	case got := <-play:
		if got.err != nil || got.session == nil {
			t.Fatalf("playback did not start after releasing download: %+v", got)
		}
		if _, _, _, err := m.AcquireDownloadHardware(ctx); !errors.Is(err, ErrDownloadHardwareBusy) {
			t.Fatalf("background was admitted during live hardware conversion: %v", err)
		}
		m.Stop(got.session.ID)
		select {
		case <-got.session.done:
		case <-ctx.Done():
			t.Fatal("playback conversion did not stop")
		}
	case <-ctx.Done():
		t.Fatal("playback waited after the download had released the encoder")
	}
	if _, device, done, err := m.AcquireDownloadHardware(ctx); err != nil || device.Encoder == "" {
		t.Fatalf("background never regained access to the encoder: %v", err)
	} else {
		done()
	}
}
