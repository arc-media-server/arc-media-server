package downloads

import (
	"context"
	"errors"
	"os"
	"time"

	"ams/internal/store"
	"ams/internal/transcode"
)

func (m *Manager) encodeWithHardware(ctx context.Context, d *store.Download, out string, encode func(context.Context, transcode.HardwareDevice) error) error {
	for m.conversion.hardware != nil {
		encodeCtx, device, release, err := m.conversion.hardware(ctx)
		if errors.Is(err, transcode.ErrDownloadHardwareBusy) {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(250 * time.Millisecond):
				continue
			}
		}
		if err != nil {
			return err
		}
		if device.Encoder == "" {
			break
		}
		m.log.Debug("download hardware encoding started", "download_id", d.ID, "encoder", device.Encoder)
		err = encode(encodeCtx, device)
		yielded := encodeCtx.Err() != nil
		release()
		if err == nil {
			return nil
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		var failure conversionFailure
		if errors.As(err, &failure) {
			return err
		}
		// Start the next encode from the beginning with an empty destination.
		if err := os.Remove(out); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		m.progress.Delete(d.Revision)
		if yielded {
			// Foreground playback owns the encoder. Keep the job preparing and retry after it.
			m.log.Debug("download hardware encoding yielded to playback", "download_id", d.ID)
			continue
		}
		m.log.Warn("download hardware encoding failed; retrying on CPU", "download_id", d.ID, "encoder", device.Encoder)
		break
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return encode(ctx, transcode.HardwareDevice{})
}
