//go:build linux

package srt

import (
	"io"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// A listener on every address must answer from the address the caller dialed. 127.0.0.2 is local, but the route
// back to the caller (127.0.0.1) has source 127.0.0.1: without the fix the caller's connected socket drops every
// answer, like a peer reaching a LAN address through a VPN tunnel.
func TestListenAnswersFromCalledAddress(t *testing.T) {
	for _, tc := range []struct{ listen, dial string }{
		{"0.0.0.0:6013", "127.0.0.2:6013"}, // IPv4 socket
		{":6014", "127.0.0.2:6014"},        // dual-stack socket, IPv4 peer
	} {
		t.Run(tc.listen, func(t *testing.T) {
			ln, err := Listen("srt", tc.listen, DefaultConfig())
			require.NoError(t, err)
			defer ln.Close()

			got := make(chan []byte, 1)
			go func() {
				conn, _, err := ln.Accept(func(req ConnRequest) ConnType { return PUBLISH })
				if err != nil {
					return
				}
				defer conn.Close()
				buf := make([]byte, 2048)
				n, err := conn.Read(buf)
				if err == nil || err == io.EOF {
					got <- buf[:n]
				}
			}()

			cfg := DefaultConfig()
			cfg.ConnectionTimeout = 2 * time.Second
			conn, err := Dial("srt", tc.dial, cfg)
			require.NoError(t, err)
			defer conn.Close()
			_, err = conn.Write([]byte("hola"))
			require.NoError(t, err)

			select {
			case b := <-got:
				require.Equal(t, "hola", string(b))
			case <-time.After(3 * time.Second):
				t.Fatal("no data reached the listener")
			}
		})
	}
}
