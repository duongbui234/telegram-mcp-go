package app

import (
	"os/exec"
	"syscall"

	"golang.org/x/sys/windows"
)

// The background service has no console, so a console child would open its own window.
func hideWindow(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NO_WINDOW}
}
