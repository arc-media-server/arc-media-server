package transcode

import (
	"context"
	"errors"
	"os/exec"
	"strings"
	"sync"
)

var ErrDownloadHardwareBusy = errors.New("hardware encoder reserved for another conversion")

type downloadHardwareLease struct {
	cancel context.CancelFunc
	done   chan struct{}
}

// AcquireDownloadHardware reserves the tested device currently selected for playback.
// A zero device means no hardware is available. Live encodes get first use of the device.
// The caller releases only after its FFmpeg process and progress reader have joined.
func (m *Manager) AcquireDownloadHardware(ctx context.Context) (context.Context, HardwareDevice, func(), error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return ctx, HardwareDevice{}, nil, err
	}
	if m.closed {
		return ctx, HardwareDevice{}, nil, context.Canceled
	}
	caps := m.caps
	if caps.HWEncoder == "" {
		return ctx, HardwareDevice{}, nil, nil
	}
	if m.downloadHardware != nil {
		select {
		case <-m.downloadHardware.done:
			m.downloadHardware = nil
		default:
			return ctx, HardwareDevice{}, nil, ErrDownloadHardwareBusy
		}
	}
	if m.hardwarePlayback > 0 {
		return ctx, HardwareDevice{}, nil, ErrDownloadHardwareBusy
	}
	device := HardwareDevice{Encoder: caps.HWEncoder, Device: caps.HWDevice, Driver: caps.HWDriver, LowPower: caps.HWLowPower}
	leaseCtx, cancel := context.WithCancel(ctx)
	lease := &downloadHardwareLease{cancel: cancel, done: make(chan struct{})}
	m.downloadHardware = lease
	var once sync.Once
	return leaseCtx, device, func() {
		once.Do(func() {
			cancel()
			close(lease.done)
		})
	}, nil
}

// Hold admission until the download releases its encoder. Its release never takes m.mu.
func (m *Manager) yieldDownloadHardwareLocked() {
	if lease := m.downloadHardware; lease != nil {
		lease.cancel()
		<-lease.done
		m.downloadHardware = nil
	}
}

func hardwareDeviceArgs(encoder, device string) []string {
	switch {
	case encoder == "h264_vaapi":
		if device == "" {
			device = "/dev/dri/renderD128"
		}
		return []string{"-vaapi_device", device}
	case encoder == "h264_qsv" && device != "":
		return []string{"-qsv_device", device}
	}
	return nil
}

func hardwareUploadFilters(encoder string) []string {
	if encoder == "h264_vaapi" {
		return []string{"format=nv12", "hwupload"}
	}
	return nil
}

// DownloadVideoArgs uses the tested encoder with an offline preset's bitrate ceiling.
// Downloads decode and filter in software, including HDR mapping, before uploading frames.
func (d HardwareDevice) DownloadVideoArgs(filters []string, maxKbps int) (input, video []string) {
	input = hardwareDeviceArgs(d.Encoder, d.Device)
	if upload := hardwareUploadFilters(d.Encoder); len(upload) > 0 {
		filters = append(filters, upload...)
	}
	if len(filters) > 0 {
		video = []string{"-vf", strings.Join(filters, ",")}
	}
	return input, append(video, hardwareEncoderArgs(d.Encoder, d.LowPower, maxKbps*2/3, maxKbps, false)...)
}

// ConfigureCommand applies the driver that passed detection for this device.
func (d HardwareDevice) ConfigureCommand(cmd *exec.Cmd) {
	if d.Driver != "" {
		cmd.Env = withVADriver(cmd.Environ(), d.Driver)
	}
}
