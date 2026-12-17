//go:build linux

package srt

import "syscall"

// socketReadBuffer is the receive buffer every SRT socket asks for. The kernel default (net.core.rmem_default,
// about 208 KB) overflows in bursts on a host with many connections, and every overflowed packet costs a NAK and a
// retransmission. It is a limit, not memory taken up front: a socket uses it only while packets pile up.
const socketReadBuffer = 4 << 20

// setReadBuffer asks for socketReadBuffer. SO_RCVBUFFORCE (needs root, which Nodo normally has) ignores
// net.core.rmem_max; without root SO_RCVBUF gets as much as rmem_max allows. Best effort: errors are ignored.
func setReadBuffer(fd uintptr) {
	if syscall.SetsockoptInt(int(fd), syscall.SOL_SOCKET, syscall.SO_RCVBUFFORCE, socketReadBuffer) != nil {
		_ = syscall.SetsockoptInt(int(fd), syscall.SOL_SOCKET, syscall.SO_RCVBUF, socketReadBuffer)
	}
}
