package uplink

import (
	"net"

	"golang.org/x/sys/unix"
)

// bindTo keeps a socket on an interface. Since Linux 5.7 it needs no special permission.
func bindTo(fd, index int) error {
	i, err := net.InterfaceByIndex(index)
	if err != nil {
		return err
	}
	return unix.BindToDevice(fd, i.Name)
}
