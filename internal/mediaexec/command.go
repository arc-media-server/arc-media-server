// Package mediaexec starts FFmpeg and related media commands.
package mediaexec

import (
	"context"
	"os/exec"
)

func CommandContext(ctx context.Context, name string, args ...string) *exec.Cmd {
	command := exec.CommandContext(ctx, name, args...)
	configure(command)
	return command
}
