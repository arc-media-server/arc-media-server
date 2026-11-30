package mediaexec

import (
	"os/exec"
	"syscall"

	"golang.org/x/sys/windows"
)

func configure(command *exec.Cmd) {
	// A desktop server has no console for its child tools to inherit.
	command.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NO_WINDOW}
}
