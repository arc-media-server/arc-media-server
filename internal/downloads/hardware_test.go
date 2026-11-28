package downloads

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"ams/internal/store"
	"ams/internal/transcode"
)

func TestDownloadGPUFailureRetriesOnCPUWithCleanOutput(t *testing.T) {
	m := New(nil, slog.New(slog.DiscardHandler))
	out := filepath.Join(t.TempDir(), "media.mp4")
	released := false
	m.ConfigureHardware(func(ctx context.Context) (context.Context, transcode.HardwareDevice, func(), error) {
		return ctx, transcode.HardwareDevice{Encoder: "h264_nvenc"}, func() { released = true }, nil
	})
	var attempts []string
	err := m.encodeWithHardware(t.Context(), &store.Download{Revision: "fixture"}, out,
		func(ctx context.Context, device transcode.HardwareDevice) error {
			attempts = append(attempts, device.Encoder)
			if device.Encoder != "" {
				if err := os.WriteFile(out, []byte("partial hardware output"), 0600); err != nil {
					t.Fatal(err)
				}
				return errors.New("hardware unavailable for this source")
			}
			if _, err := os.Stat(out); !errors.Is(err, os.ErrNotExist) || !released {
				t.Fatalf("CPU retry used a retained output or lease: %v %v", err, released)
			}
			return nil
		})
	if err != nil || !reflect.DeepEqual(attempts, []string{"h264_nvenc", ""}) {
		t.Fatalf("encode attempts %v, error %v", attempts, err)
	}
}

func TestDownloadGPUPreemptionWaitsThenRestartsGPU(t *testing.T) {
	m := New(nil, slog.New(slog.DiscardHandler))
	out := filepath.Join(t.TempDir(), "media.mp4")
	var preempt context.CancelFunc
	var reservations, encodes, releases int
	m.ConfigureHardware(func(ctx context.Context) (context.Context, transcode.HardwareDevice, func(), error) {
		reservations++
		if reservations == 2 {
			return ctx, transcode.HardwareDevice{}, nil, transcode.ErrDownloadHardwareBusy
		}
		lease, cancel := context.WithCancel(ctx)
		preempt = cancel
		return lease, transcode.HardwareDevice{Encoder: "h264_nvenc"}, func() { cancel(); releases++ }, nil
	})
	err := m.encodeWithHardware(t.Context(), &store.Download{Revision: "fixture"}, out,
		func(ctx context.Context, device transcode.HardwareDevice) error {
			encodes++
			if device.Encoder != "h264_nvenc" {
				t.Fatal("preemption should wait for the GPU instead of using CPU")
			}
			if encodes == 1 {
				preempt()
				return ctx.Err()
			}
			return nil
		})
	if err != nil || encodes != 2 || reservations != 3 || releases != 2 {
		t.Fatalf("encodes=%d reservations=%d releases=%d error=%v", encodes, reservations, releases, err)
	}
}

func TestDownloadGPUCancellationDoesNotRetry(t *testing.T) {
	m := New(nil, slog.New(slog.DiscardHandler))
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	var attempts int
	released := false
	m.ConfigureHardware(func(parent context.Context) (context.Context, transcode.HardwareDevice, func(), error) {
		lease, stop := context.WithCancel(parent)
		return lease, transcode.HardwareDevice{Encoder: "h264_nvenc"}, func() { stop(); released = true }, nil
	})
	err := m.encodeWithHardware(ctx, &store.Download{Revision: "fixture"}, filepath.Join(t.TempDir(), "media.mp4"),
		func(encodeCtx context.Context, device transcode.HardwareDevice) error {
			attempts++
			cancel()
			return encodeCtx.Err()
		})
	if !errors.Is(err, context.Canceled) || attempts != 1 || !released {
		t.Fatalf("cancellation should release and stop: attempts=%d released=%v error=%v", attempts, released, err)
	}
}
