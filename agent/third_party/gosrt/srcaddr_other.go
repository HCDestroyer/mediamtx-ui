//go:build !linux

package srt

import "net"

// srcTracker answers each peer from the address it called; only on Linux. Elsewhere the kernel picks the source.
type srcTracker struct{}

func newSrcTracker(*net.UDPConn) *srcTracker { return nil }

func (*srcTracker) read(pc *net.UDPConn, b []byte) (int, net.Addr, error) { return pc.ReadFrom(b) }

func (*srcTracker) write(pc *net.UDPConn, b []byte, addr net.Addr) { pc.WriteTo(b, addr) }
