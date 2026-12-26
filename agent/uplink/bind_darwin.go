package uplink

import "golang.org/x/sys/unix"

// bindTo keeps a socket on an interface.
func bindTo(fd, index int) error {
	return unix.SetsockoptInt(fd, unix.IPPROTO_IP, unix.IP_BOUND_IF, index)
}
