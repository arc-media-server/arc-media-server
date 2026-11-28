package downloads

import (
	"bufio"
	"errors"
	"io"
	"os/exec"
	"strconv"
	"strings"
	"sync/atomic"

	"ams/internal/store"
)

// ProgressPercent is read only after the API checks ownership and visibility.
func (m *Manager) ProgressPercent(d *store.Download) *int {
	if d.Mode != "converted" {
		return nil
	}
	switch d.State {
	case "ready":
		return new(100)
	case "preparing":
		if active, ok := m.progress.Load(d.Revision); ok {
			return new(int(active.(*atomic.Int64).Load()))
		}
	}
	return nil
}

func (m *Manager) encode(revision string, durationMS int64, cmd *exec.Cmd) error {
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	progress := &atomic.Int64{}
	m.progress.Store(revision, progress)
	readErr := readProgress(stdout, durationMS, progress)
	if readErr != nil {
		_ = cmd.Process.Kill()
	}
	err = cmd.Wait()
	if err != nil || readErr != nil {
		return errors.Join(err, readErr)
	}
	// Keep 99 visible while Arc verifies and publishes the finished file.
	progress.Store(99)
	return nil
}

// FFmpeg reports encoded media time in microseconds. Ignore timestamps that move
// backwards and reserve 100 for an available download.
func readProgress(output io.Reader, durationMS int64, progress *atomic.Int64) error {
	scanner := bufio.NewScanner(output)
	for scanner.Scan() {
		raw, ok := strings.CutPrefix(scanner.Text(), "out_time_us=")
		if !ok {
			continue
		}
		us, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || us <= 0 {
			continue
		}
		percent := int64(min(99, float64(us)/(10*float64(durationMS))))
		if percent > progress.Load() {
			progress.Store(percent)
		}
	}
	return scanner.Err()
}
