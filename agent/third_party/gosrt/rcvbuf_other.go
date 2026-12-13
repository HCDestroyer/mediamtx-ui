//go:build !linux && !windows

package srt

import "syscall"

const socketReadBuffer = 4 << 20

// setReadBuffer asks for a larger receive buffer than the default; the system may cap it. Errors are ignored.
func setReadBuffer(fd uintptr) {
	_ = syscall.SetsockoptInt(int(fd), syscall.SOL_SOCKET, syscall.SO_RCVBUF, socketReadBuffer)
}
