package uplink

import (
	"context"
	"math/bits"
	"net"
	"syscall"

	"golang.org/x/sys/windows"
)

// errPortUnreachable is what Windows says on a socket when nobody listens at the other end.
const errPortUnreachable = windows.WSAECONNRESET

// By is the way out by an interface: its address, and the interface itself, which the routes would otherwise choose.
func By(ip net.IP, index int) func(context.Context, *net.UDPAddr) (net.Conn, error) {
	return dialer(ip, func(fd uintptr) error {
		const ipUnicastIf = 31 // takes the index in network order
		return windows.SetsockoptInt(windows.Handle(fd), windows.IPPROTO_IP, ipUnicastIf, int(int32(bits.ReverseBytes32(uint32(index)))))
	})
}

func dialer(ip net.IP, opt func(uintptr) error) func(context.Context, *net.UDPAddr) (net.Conn, error) {
	return func(ctx context.Context, to *net.UDPAddr) (net.Conn, error) {
		d := net.Dialer{LocalAddr: &net.UDPAddr{IP: ip}, Control: func(_, _ string, c syscall.RawConn) (err error) {
			if e := c.Control(func(fd uintptr) { err = opt(fd) }); e != nil {
				return e
			}
			return err
		}}
		return d.DialContext(ctx, "udp4", to.String())
	}
}
