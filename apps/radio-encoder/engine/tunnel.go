package engine

import (
	"context"
	"crypto/tls"
	"net"
	"net/http"
	"net/netip"
	"sync"
	"sync/atomic"
	"time"
)

// Tunnel is a private link to the servers (the booth's own WireGuard): the addresses it routes are reached
// through it, everything else directly. An output goes through the tunnel by pointing at the server's tunnel
// address.
type Tunnel interface {
	Routes(ip netip.Addr) bool
	DialTCP(ctx context.Context, addr netip.AddrPort) (net.Conn, error)
	DialUDP(addr netip.AddrPort) (net.Conn, error)
}

type tunnelBox struct{ t Tunnel }

var tunnel atomic.Pointer[tunnelBox]

// SetTunnel gives the engine the booth's tunnel, or takes it away (nil). Links already open keep their way until
// they reconnect.
func SetTunnel(t Tunnel) {
	if t == nil {
		tunnel.Store(nil)
		return
	}
	tunnel.Store(&tunnelBox{t})
}

// throughTunnel says whether host:port is reached through the tunnel, and its address there. A name is looked up
// only while there is a tunnel.
func throughTunnel(ctx context.Context, hostport string) (Tunnel, netip.AddrPort, bool) {
	box := tunnel.Load()
	if box == nil {
		return nil, netip.AddrPort{}, false
	}
	host, port, err := net.SplitHostPort(hostport)
	if err != nil {
		return nil, netip.AddrPort{}, false
	}
	pn, err := net.LookupPort("tcp", port)
	if err != nil {
		return nil, netip.AddrPort{}, false
	}
	ip, err := netip.ParseAddr(host)
	if err != nil {
		ips, lerr := net.DefaultResolver.LookupNetIP(ctx, "ip4", host)
		if lerr != nil || len(ips) == 0 {
			return nil, netip.AddrPort{}, false
		}
		ip = ips[0]
	}
	ip = ip.Unmap()
	if !box.t.Routes(ip) {
		return nil, netip.AddrPort{}, false
	}
	return box.t, netip.AddrPortFrom(ip, uint16(pn)), true
}

// dialTCP connects to host:port, through the tunnel when it routes the address.
func dialTCP(ctx context.Context, _, hostport string) (net.Conn, error) {
	if t, ap, ok := throughTunnel(ctx, hostport); ok {
		ctx, cancel := context.WithTimeout(ctx, dialTimeout)
		defer cancel()
		return t.DialTCP(ctx, ap)
	}
	d := net.Dialer{Timeout: dialTimeout}
	return d.DialContext(ctx, "tcp", hostport)
}

// httpClient asks the servers (titles, the probe), through the tunnel where it routes.
var httpClient = &http.Client{Transport: &http.Transport{
	DialContext:         dialTCP,
	TLSClientConfig:     &tls.Config{MinVersion: tls.VersionTLS12},
	MaxIdleConnsPerHost: 2,
	IdleConnTimeout:     30 * time.Second,
}}

// udpRelay lets gosrt, which sends from a real UDP socket, go through the tunnel: it listens on 127.0.0.1 and
// carries the datagrams of the first sender to the tunnel's socket and back.
type udpRelay struct {
	local  *net.UDPConn
	remote net.Conn
	peer   atomic.Pointer[net.UDPAddr]
	once   sync.Once
}

func newUDPRelay(remote net.Conn) (*udpRelay, error) {
	local, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		remote.Close()
		return nil, err
	}
	r := &udpRelay{local: local, remote: remote}
	go r.out()
	go r.in()
	return r, nil
}

// addr is where the SRT caller sends.
func (r *udpRelay) addr() string { return r.local.LocalAddr().String() }

func (r *udpRelay) out() {
	buf := make([]byte, 64<<10)
	for {
		n, from, err := r.local.ReadFromUDP(buf)
		if err != nil {
			r.Close()
			return
		}
		if p := r.peer.Load(); p == nil {
			r.peer.Store(from)
		} else if !p.IP.Equal(from.IP) || p.Port != from.Port {
			continue // only the caller this relay was made for
		}
		if _, err := r.remote.Write(buf[:n]); err != nil {
			r.Close()
			return
		}
	}
}

func (r *udpRelay) in() {
	buf := make([]byte, 64<<10)
	for {
		n, err := r.remote.Read(buf)
		if err != nil {
			r.Close()
			return
		}
		if p := r.peer.Load(); p != nil {
			_, _ = r.local.WriteToUDP(buf[:n], p)
		}
	}
}

func (r *udpRelay) Close() error {
	r.once.Do(func() {
		r.local.Close()
		r.remote.Close()
	})
	return nil
}
