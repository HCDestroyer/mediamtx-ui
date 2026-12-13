//go:build !linux

package tunnel

import (
	"errors"
	"net"
	"net/netip"
)

var errNotLinux = errors.New("WireGuard tunnels need Linux")

// System is the host's kernel; outside Linux there is none.
type System struct{}

func (System) Available() error                       { return errNotLinux }
func (System) Up(DeviceConfig) error                  { return errNotLinux }
func (System) Down() error                            { return nil }
func (System) Stats() (map[string]PeerStats, error)   { return nil, errNotLinux }
func (System) HostRoutes() ([]netip.Prefix, error)    { return nil, errNotLinux }
func (System) LocalNetworks() ([]netip.Prefix, error) { return nil, errNotLinux }
func (System) DefaultSource() (netip.Addr, error)     { return netip.Addr{}, errNotLinux }
func (System) UDPPortFree(int) bool                   { return false }
func (System) Listen(string) (net.Listener, error)    { return nil, errNotLinux }
