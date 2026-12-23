//go:build windows

package engine

import (
	"os/exec"
	"syscall"
)

// hideWindow keeps FFmpeg from opening a console window when the booth runs as a windowed app.
func hideWindow(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000} // CREATE_NO_WINDOW
}
