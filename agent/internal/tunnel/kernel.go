package tunnel

import (
	"net"
	"net/netip"
	"time"

	"golang.zx2c4.com/wireguard/wgctrl/wgtypes"
)

// Kernel is the host side: the nodo-wg interface, the routes on it and what the host looks like. The real one
// talks to Linux through netlink and the WireGuard generic netlink family; tests use a fake.
type Kernel interface {
	// Available says why WireGuard cannot run here (no kernel module, not root, not Linux); nil when it can.
	Available() error
	// Up creates nodo-wg if needed and makes it match cfg exactly: key, port, peers, address and routes.
	Up(cfg DeviceConfig) error
	// Down deletes nodo-wg (its addresses and routes go with it); no error when it does not exist.
	Down() error
	// Stats reads the peers' counters, by public key.
	Stats() (map[string]PeerStats, error)
	// HostRoutes lists the IPv4 routes of the main table that are not on nodo-wg (connected subnets included).
	HostRoutes() ([]netip.Prefix, error)
	// LocalNetworks lists the IPv4 subnets of the host's real interfaces (no loopback, tunnel, container or
	// link-local ones): what a client offers its server and what a server lets its sites reach.
	LocalNetworks() ([]netip.Prefix, error)
	// DefaultSource is the source address of the default route: the best guess for the server's endpoint.
	DefaultSource() (netip.Addr, error)
	// UDPPortFree says whether a UDP port can be bound.
	UDPPortFree(port int) bool
	// Listen opens the TCP listener for the registrations.
	Listen(addr string) (net.Listener, error)
}

// DeviceConfig is the whole configuration of nodo-wg.
type DeviceConfig struct {
	PrivateKey wgtypes.Key
	ListenPort int // 0: the kernel picks
	Address    netip.Prefix
	Peers      []PeerConfig
	Routes     []netip.Prefix // through nodo-wg, besides the subnet of Address (connected)
}

// PeerConfig is one peer.
type PeerConfig struct {
	PublicKey  wgtypes.Key
	Endpoint   string // host:port, resolved when applied; empty for the server's sites (they dial in)
	AllowedIPs []netip.Prefix
	KeepAlive  time.Duration
}

// PeerStats are a peer's counters.
type PeerStats struct {
	Endpoint      string
	LastHandshake time.Time
	RxBytes       int64
	TxBytes       int64
}
