//go:build linux

package srt

import (
	"net"
	"net/netip"
	"sync"
	"unsafe"

	"golang.org/x/sys/unix"
)

// srcTracker makes a listener bound to every address (0.0.0.0 or ::) answer each peer from the address that peer
// called. Without it the kernel picks the source by route, which on a host with several addresses (a VPN tunnel,
// a second LAN) can be another one: a caller's connected socket then drops every answer and the handshake never
// completes. It learns, per peer, the destination address of what that peer sends (IP_PKTINFO / IPV6_PKTINFO) and
// sets it as the source of what goes back.
type srcTracker struct {
	inet6 bool // the socket is AF_INET6 (dual stack): IPv4 peers arrive as ::ffff:a.b.c.d

	mu sync.RWMutex
	m  map[netip.AddrPort]netip.Addr // peer -> local address it called

	oob []byte // receive buffer for control messages; used only by the reading goroutine
	snd []byte // send buffer for the control message; used under the listener's sndMutex
}

// srcTrackerMax bounds the map: peers are few, but a scan must not grow it. When full it starts over, and every
// active peer is learned again from its next packet.
const srcTrackerMax = 4096

func newSrcTracker(pc *net.UDPConn) *srcTracker {
	la, ok := pc.LocalAddr().(*net.UDPAddr)
	if !ok || !la.IP.IsUnspecified() {
		return nil // bound to one address: the kernel already answers from it
	}
	rc, err := pc.SyscallConn()
	if err != nil {
		return nil
	}
	t := &srcTracker{m: make(map[netip.AddrPort]netip.Addr)}
	var opErr error
	err = rc.Control(func(fd uintptr) {
		var domain int
		domain, opErr = unix.GetsockoptInt(int(fd), unix.SOL_SOCKET, unix.SO_DOMAIN)
		if opErr != nil {
			return
		}
		t.inet6 = domain == unix.AF_INET6
		if t.inet6 {
			// Also reported for IPv4 peers of a dual-stack socket, as a mapped address.
			opErr = unix.SetsockoptInt(int(fd), unix.IPPROTO_IPV6, unix.IPV6_RECVPKTINFO, 1)
		} else {
			opErr = unix.SetsockoptInt(int(fd), unix.IPPROTO_IP, unix.IP_PKTINFO, 1)
		}
	})
	if err != nil || opErr != nil {
		return nil
	}
	t.oob = make([]byte, unix.CmsgSpace(unix.SizeofInet6Pktinfo)+unix.CmsgSpace(unix.SizeofInet4Pktinfo))
	t.snd = make([]byte, unix.CmsgSpace(unix.SizeofInet6Pktinfo))
	return t
}

// read reads one datagram and learns which local address its sender called.
func (t *srcTracker) read(pc *net.UDPConn, b []byte) (int, net.Addr, error) {
	n, oobn, _, from, err := pc.ReadMsgUDPAddrPort(b, t.oob)
	if err != nil {
		return 0, nil, err
	}
	if local, ok := localFromOOB(t.oob[:oobn]); ok {
		t.learn(from, local)
	}
	return n, net.UDPAddrFromAddrPort(from), nil
}

func (t *srcTracker) learn(peer netip.AddrPort, local netip.Addr) {
	t.mu.RLock()
	cur, ok := t.m[peer]
	t.mu.RUnlock()
	if ok && cur == local {
		return
	}
	t.mu.Lock()
	if len(t.m) >= srcTrackerMax {
		clear(t.m)
	}
	t.m[peer] = local
	t.mu.Unlock()
}

// write sends b to addr from the address addr called, when it is known; otherwise like WriteTo. The caller holds
// the listener's sndMutex (t.snd is shared).
func (t *srcTracker) write(pc *net.UDPConn, b []byte, addr net.Addr) {
	ua, ok := addr.(*net.UDPAddr)
	if !ok {
		pc.WriteTo(b, addr)
		return
	}
	peer := ua.AddrPort()
	t.mu.RLock()
	local, ok := t.m[peer]
	t.mu.RUnlock()
	if !ok {
		pc.WriteTo(b, addr)
		return
	}
	oob := t.snd[:0]
	if local.Unmap().Is4() {
		// IP_PKTINFO also applies to an IPv4 peer of a dual-stack socket (the kernel sends it on the IPv4 path).
		oob = t.snd[:unix.CmsgSpace(unix.SizeofInet4Pktinfo)]
		clear(oob)
		h := (*unix.Cmsghdr)(unsafe.Pointer(&oob[0]))
		h.Level, h.Type = unix.IPPROTO_IP, unix.IP_PKTINFO
		h.SetLen(unix.CmsgLen(unix.SizeofInet4Pktinfo))
		pi := (*unix.Inet4Pktinfo)(unsafe.Pointer(&oob[unix.CmsgLen(0)]))
		pi.Spec_dst = local.Unmap().As4()
	} else {
		oob = t.snd[:unix.CmsgSpace(unix.SizeofInet6Pktinfo)]
		clear(oob)
		h := (*unix.Cmsghdr)(unsafe.Pointer(&oob[0]))
		h.Level, h.Type = unix.IPPROTO_IPV6, unix.IPV6_PKTINFO
		h.SetLen(unix.CmsgLen(unix.SizeofInet6Pktinfo))
		pi := (*unix.Inet6Pktinfo)(unsafe.Pointer(&oob[unix.CmsgLen(0)]))
		pi.Addr = local.As16()
	}
	if _, _, err := pc.WriteMsgUDPAddrPort(b, oob, peer); err != nil {
		// The address may be gone (an interface went down): forget it and let the kernel choose.
		t.mu.Lock()
		delete(t.m, peer)
		t.mu.Unlock()
		pc.WriteTo(b, addr)
	}
}

// localFromOOB returns the local address a datagram was sent to, from its IP_PKTINFO or IPV6_PKTINFO message.
func localFromOOB(oob []byte) (netip.Addr, bool) {
	for len(oob) > 0 {
		h, data, rest, err := unix.ParseOneSocketControlMessage(oob)
		if err != nil {
			return netip.Addr{}, false
		}
		oob = rest
		switch {
		case h.Level == unix.IPPROTO_IP && h.Type == unix.IP_PKTINFO && len(data) >= unix.SizeofInet4Pktinfo:
			pi := (*unix.Inet4Pktinfo)(unsafe.Pointer(&data[0]))
			if a := netip.AddrFrom4(pi.Spec_dst); a.IsValid() && !a.IsUnspecified() {
				return a, true
			}
		case h.Level == unix.IPPROTO_IPV6 && h.Type == unix.IPV6_PKTINFO && len(data) >= unix.SizeofInet6Pktinfo:
			pi := (*unix.Inet6Pktinfo)(unsafe.Pointer(&data[0]))
			a := netip.AddrFrom16(pi.Addr)
			if a.Unmap().IsMulticast() || a.IsUnspecified() {
				return netip.Addr{}, false // not a local unicast address: cannot be a source
			}
			return a, true
		}
	}
	return netip.Addr{}, false
}
