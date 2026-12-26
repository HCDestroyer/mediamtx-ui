//go:build !windows

package uplink

import (
	"context"
	"net"
	"syscall"
)

// errPortUnreachable: elsewhere it is ECONNREFUSED.
const errPortUnreachable = syscall.ECONNREFUSED

// By is the way out by an interface: its address, and the interface itself, which the routes would otherwise choose.
func By(ip net.IP, index int) func(context.Context, *net.UDPAddr) (net.Conn, error) {
	return func(ctx context.Context, to *net.UDPAddr) (net.Conn, error) {
		d := net.Dialer{LocalAddr: &net.UDPAddr{IP: ip}, Control: func(_, _ string, c syscall.RawConn) (err error) {
			if e := c.Control(func(fd uintptr) { err = bindTo(int(fd), index) }); e != nil {
				return e
			}
			return err
		}}
		return d.DialContext(ctx, "udp4", to.String())
	}
}
