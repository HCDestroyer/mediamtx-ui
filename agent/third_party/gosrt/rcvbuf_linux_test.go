//go:build linux

package srt

import (
	"os"
	"testing"

	"github.com/stretchr/testify/require"
	"golang.org/x/sys/unix"
)

// Listener and caller sockets get the larger receive buffer (Linux reports twice what was set).
func TestSocketsAskForALargeReadBuffer(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("SO_RCVBUFFORCE needs root; without it the size is capped by net.core.rmem_max")
	}
	ln, err := Listen("srt", "127.0.0.1:6015", DefaultConfig())
	require.NoError(t, err)
	defer ln.Close()

	rc, err := ln.(*listener).pc.SyscallConn()
	require.NoError(t, err)
	var size int
	require.NoError(t, rc.Control(func(fd uintptr) {
		size, err = unix.GetsockoptInt(int(fd), unix.SOL_SOCKET, unix.SO_RCVBUF)
	}))
	require.NoError(t, err)
	require.GreaterOrEqual(t, size, socketReadBuffer)
}
