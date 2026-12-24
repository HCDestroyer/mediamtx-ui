//go:build !windows

package playout

import "os/exec"

func hideWindow(*exec.Cmd) {}
