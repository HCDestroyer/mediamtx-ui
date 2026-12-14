//go:build linux

package media

import (
	"context"
	"net"
	"syscall"
)

// setMulticast sets the TTL and the outgoing interface of a multicast sender.
func setMulticast(conn *net.UDPConn, ttl int, ifi *net.Interface) error {
	raw, err := conn.SyscallConn()
	if err != nil {
		return err
	}
	var serr error
	err = raw.Control(func(fd uintptr) {
		serr = syscall.SetsockoptInt(int(fd), syscall.IPPROTO_IP, syscall.IP_MULTICAST_TTL, ttl)
		if serr != nil || ifi == nil {
			return
		}
		// By interface index (ip_mreqn), not by one of its addresses: an interface with no IPv4 address (a capture or
		// distribution port) would otherwise be ignored and the stream would leave through the default route.
		serr = syscall.SetsockoptIPMreqn(int(fd), syscall.IPPROTO_IP, syscall.IP_MULTICAST_IF, &syscall.IPMreqn{Ifindex: int32(ifi.Index)})
	})
	if err != nil {
		return err
	}
	return serr
}

// listenMulticast joins a multicast group on an interface and returns the socket. The join is made by interface index
// (ip_mreqn), so the interface does not need an IPv4 address: a capture port with no IP works. Several readers may
// share the same group and port (SO_REUSEADDR).
func listenMulticast(ifi *net.Interface, local *net.UDPAddr) (*net.UDPConn, error) {
	var serr error
	lc := net.ListenConfig{Control: func(_, _ string, c syscall.RawConn) error {
		if err := c.Control(func(fd uintptr) {
			serr = syscall.SetsockoptInt(int(fd), syscall.SOL_SOCKET, syscall.SO_REUSEADDR, 1)
		}); err != nil {
			return err
		}
		return serr
	}}
	pc, err := lc.ListenPacket(context.Background(), "udp4", local.String())
	if err != nil {
		return nil, err
	}
	conn := pc.(*net.UDPConn)
	raw, err := conn.SyscallConn()
	if err != nil {
		conn.Close()
		return nil, err
	}
	var jerr error
	if err := raw.Control(func(fd uintptr) {
		// By default Linux hands a socket the datagrams of EVERY group any socket on the host has joined (when the
		// port matches). With a hundred services on the same port that multiplies the traffic by the number of
		// services. IP_MULTICAST_ALL=0 limits each socket to the groups it joined itself.
		const ipMulticastAll = 49
		_ = syscall.SetsockoptInt(int(fd), syscall.IPPROTO_IP, ipMulticastAll, 0)
		var mreq syscall.IPMreqn
		copy(mreq.Multiaddr[:], local.IP.To4())
		if ifi != nil {
			mreq.Ifindex = int32(ifi.Index)
		}
		jerr = syscall.SetsockoptIPMreqn(int(fd), syscall.IPPROTO_IP, syscall.IP_ADD_MEMBERSHIP, &mreq)
	}); err != nil {
		conn.Close()
		return nil, err
	}
	if jerr != nil {
		conn.Close()
		return nil, jerr
	}
	return conn, nil
}

// setReadBuffer asks for a large receive buffer. SO_RCVBUFFORCE (needs root, which the agent normally has) ignores
// net.core.rmem_max, which is only 208 KB by default and makes a busy host drop datagrams.
func setReadBuffer(conn *net.UDPConn, size int) {
	if raw, err := conn.SyscallConn(); err == nil {
		forced := false
		_ = raw.Control(func(fd uintptr) {
			forced = syscall.SetsockoptInt(int(fd), syscall.SOL_SOCKET, syscall.SO_RCVBUFFORCE, size) == nil
		})
		if forced {
			return
		}
	}
	_ = conn.SetReadBuffer(size)
}

// setWriteBuffer asks for a large send buffer. SO_SNDBUFFORCE (needs root) ignores net.core.wmem_max, which is only
// 208 KB by default: with a hundred multicast outputs a burst or a busy CPU fills it and the kernel drops datagrams
// (UdpSndbufErrors), which the modulators show as pixelation.
func setWriteBuffer(conn *net.UDPConn, size int) {
	if raw, err := conn.SyscallConn(); err == nil {
		forced := false
		_ = raw.Control(func(fd uintptr) {
			forced = syscall.SetsockoptInt(int(fd), syscall.SOL_SOCKET, syscall.SO_SNDBUFFORCE, size) == nil
		})
		if forced {
			return
		}
	}
	_ = conn.SetWriteBuffer(size)
}

// setTOS sets the IP type-of-service byte (DSCP in its top six bits) of everything the socket sends.
func setTOS(conn *net.UDPConn, tos int) error {
	raw, err := conn.SyscallConn()
	if err != nil {
		return err
	}
	var serr error
	if err := raw.Control(func(fd uintptr) {
		serr = syscall.SetsockoptInt(int(fd), syscall.IPPROTO_IP, syscall.IP_TOS, tos)
	}); err != nil {
		return err
	}
	return serr
}

// getTOS reads the type-of-service byte back; used by tests.
func getTOS(conn *net.UDPConn) (int, error) {
	raw, err := conn.SyscallConn()
	if err != nil {
		return 0, err
	}
	var v int
	var serr error
	if err := raw.Control(func(fd uintptr) {
		v, serr = syscall.GetsockoptInt(int(fd), syscall.IPPROTO_IP, syscall.IP_TOS)
	}); err != nil {
		return 0, err
	}
	return v, serr
}
