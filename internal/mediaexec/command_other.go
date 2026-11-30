//go:build !windows

package mediaexec

import "os/exec"

func configure(_ *exec.Cmd) {}
