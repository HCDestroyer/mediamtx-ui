//go:build linux

package tunnel

import (
	"errors"
	"fmt"
	"net"
	"net/netip"
	"os"
	"strings"

	"github.com/vishvananda/netlink"
	"golang.org/x/sys/unix"
	"golang.zx2c4.com/wireguard/wgctrl"
	"golang.zx2c4.com/wireguard/wgctrl/wgtypes"
)

// System is the host's kernel, through netlink. It only ever creates, changes or deletes the interface named
// Interface and the routes on it.
type System struct{}

// Available checks for the WireGuard module (loaded, or loadable by creating the interface) and for the rights.
func (System) Available() error {
	if os.Geteuid() != 0 {
		return errors.New("the agent does not run as root, so it cannot create network interfaces")
	}
	if _, err := netlink.LinkByName(Interface); err == nil {
		return nil
	}
	if _, err := os.Stat("/sys/module/wireguard"); err == nil {
		return nil
	}
	// Creating a WireGuard link loads the module when it is installed.
	probe := &netlink.Wireguard{LinkAttrs: netlink.LinkAttrs{Name: "nodo-wgprobe"}}
	if err := netlink.LinkAdd(probe); err != nil {
		return fmt.Errorf("this kernel has no WireGuard (install the wireguard package or a kernel 5.6 or newer): %v", err)
	}
	_ = netlink.LinkDel(probe)
	return nil
}

func (System) Up(cfg DeviceConfig) error {
	link, err := netlink.LinkByName(Interface)
	if err != nil {
		var nf netlink.LinkNotFoundError
		if !errors.As(err, &nf) {
			return err
		}
		if err := netlink.LinkAdd(&netlink.Wireguard{LinkAttrs: netlink.LinkAttrs{Name: Interface, MTU: MTU}}); err != nil {
			return fmt.Errorf("cannot create %s: %w", Interface, err)
		}
		if link, err = netlink.LinkByName(Interface); err != nil {
			return err
		}
	}
	if link.Type() != "wireguard" {
		return fmt.Errorf("%s exists but is not a WireGuard interface; it was not created by Nodo, so it is left alone", Interface)
	}

	wc, err := wgctrl.New()
	if err != nil {
		return err
	}
	defer wc.Close()
	// Change only what differs: replacing every peer would drop the sessions and learned endpoints of all sites,
	// and nothing reaches any of them until each one shakes hands again (up to ~15 s). The private key and port are
	// left alone by the kernel when they are the same.
	var current []wgtypes.Key
	if dev, err := wc.Device(Interface); err == nil {
		for _, p := range dev.Peers {
			current = append(current, p.PublicKey)
		}
	}
	peers, err := peerChanges(current, cfg.Peers)
	if err != nil {
		return err
	}
	wcfg := wgtypes.Config{PrivateKey: &cfg.PrivateKey, Peers: peers}
	if cfg.ListenPort != 0 {
		port := cfg.ListenPort
		wcfg.ListenPort = &port
	}
	if err := wc.ConfigureDevice(Interface, wcfg); err != nil {
		return fmt.Errorf("cannot configure %s: %w", Interface, err)
	}

	if link.Attrs().MTU != MTU {
		_ = netlink.LinkSetMTU(link, MTU)
	}
	addrs, err := netlink.AddrList(link, netlink.FAMILY_V4)
	if err != nil {
		return err
	}
	want := prefixNet(cfg.Address)
	for _, a := range addrs {
		if a.IPNet.String() != want.String() {
			_ = netlink.AddrDel(link, &a)
		}
	}
	if err := netlink.AddrReplace(link, &netlink.Addr{IPNet: &want}); err != nil {
		return fmt.Errorf("cannot set the address of %s: %w", Interface, err)
	}
	if err := netlink.LinkSetUp(link); err != nil {
		return err
	}

	// Routes: exactly cfg.Routes on nodo-wg, besides the kernel's connected route.
	wanted := map[string]netip.Prefix{}
	for _, r := range cfg.Routes {
		wanted[r.String()] = r
	}
	routes, err := netlink.RouteList(link, netlink.FAMILY_V4)
	if err != nil {
		return err
	}
	for _, r := range routes {
		if r.Protocol == unix.RTPROT_KERNEL || r.Dst == nil {
			continue
		}
		if _, ok := wanted[r.Dst.String()]; !ok {
			_ = netlink.RouteDel(&r)
		}
	}
	for _, p := range wanted {
		dst := prefixNet(p)
		if err := netlink.RouteReplace(&netlink.Route{LinkIndex: link.Attrs().Index, Dst: &dst, Scope: netlink.SCOPE_LINK}); err != nil {
			return fmt.Errorf("cannot add the route to %s: %w", p, err)
		}
	}
	return nil
}

// peerChanges is the peer part of a device update: every wanted peer is set (its allowed IPs replaced, its
// session and endpoint kept) and every other current peer is removed.
func peerChanges(current []wgtypes.Key, want []PeerConfig) ([]wgtypes.PeerConfig, error) {
	keep := map[wgtypes.Key]bool{}
	var out []wgtypes.PeerConfig
	for _, p := range want {
		keep[p.PublicKey] = true
		pc := wgtypes.PeerConfig{PublicKey: p.PublicKey, ReplaceAllowedIPs: true}
		for _, a := range p.AllowedIPs {
			pc.AllowedIPs = append(pc.AllowedIPs, prefixNet(a))
		}
		if p.Endpoint != "" {
			ua, err := net.ResolveUDPAddr("udp4", p.Endpoint)
			if err != nil {
				return nil, fmt.Errorf("cannot resolve the server address %s: %w", p.Endpoint, err)
			}
			pc.Endpoint = ua
		}
		if p.KeepAlive > 0 {
			ka := p.KeepAlive
			pc.PersistentKeepaliveInterval = &ka
		}
		out = append(out, pc)
	}
	for _, k := range current {
		if !keep[k] {
			out = append(out, wgtypes.PeerConfig{PublicKey: k, Remove: true})
		}
	}
	return out, nil
}

func (System) Down() error {
	link, err := netlink.LinkByName(Interface)
	if err != nil {
		return nil
	}
	if link.Type() != "wireguard" {
		return nil
	}
	return netlink.LinkDel(link)
}

func (System) Stats() (map[string]PeerStats, error) {
	wc, err := wgctrl.New()
	if err != nil {
		return nil, err
	}
	defer wc.Close()
	dev, err := wc.Device(Interface)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("%s does not exist", Interface)
		}
		return nil, err
	}
	out := map[string]PeerStats{}
	for _, p := range dev.Peers {
		ps := PeerStats{LastHandshake: p.LastHandshakeTime, RxBytes: p.ReceiveBytes, TxBytes: p.TransmitBytes}
		if p.Endpoint != nil {
			ps.Endpoint = p.Endpoint.String()
		}
		out[p.PublicKey.String()] = ps
	}
	return out, nil
}

func (System) HostRoutes() ([]netip.Prefix, error) {
	routes, err := netlink.RouteList(nil, netlink.FAMILY_V4)
	if err != nil {
		return nil, err
	}
	own := -1
	if l, err := netlink.LinkByName(Interface); err == nil {
		own = l.Attrs().Index
	}
	var out []netip.Prefix
	for _, r := range routes {
		if r.Dst == nil || r.LinkIndex == own {
			continue
		}
		if p, ok := netToPrefix(r.Dst); ok {
			out = append(out, p)
		}
	}
	return out, nil
}

// skipped interface names: containers, bridges of virtual machines, tunnels and VPNs.
var skipPrefixes = []string{"lo", "docker", "br-", "veth", "virbr", "cni", "flannel", "cali", "tun", "tap", "wg", "nodo-wg", "zt", "tailscale", "ppp"}

func (System) LocalNetworks() ([]netip.Prefix, error) {
	links, err := netlink.LinkList()
	if err != nil {
		return nil, err
	}
	seen := map[netip.Prefix]bool{}
	var out []netip.Prefix
	for _, l := range links {
		name := l.Attrs().Name
		if skipName(name) || l.Attrs().Flags&net.FlagUp == 0 || l.Type() == "wireguard" {
			continue
		}
		addrs, err := netlink.AddrList(l, netlink.FAMILY_V4)
		if err != nil {
			continue
		}
		for _, a := range addrs {
			p, ok := netToPrefix(a.IPNet)
			if !ok || p.Bits() == 32 || p.Addr().IsLinkLocalUnicast() || p.Addr().IsLoopback() {
				continue
			}
			p = p.Masked()
			if !seen[p] {
				seen[p] = true
				out = append(out, p)
			}
		}
	}
	return out, nil
}

func skipName(name string) bool {
	for _, p := range skipPrefixes {
		if strings.HasPrefix(name, p) {
			return true
		}
	}
	return false
}

func (System) DefaultSource() (netip.Addr, error) {
	routes, err := netlink.RouteGet(net.IPv4(198, 51, 100, 1)) // any public address: only the route is looked up
	if err != nil {
		return netip.Addr{}, err
	}
	for _, r := range routes {
		if ip, ok := netip.AddrFromSlice(r.Src); ok && ip.Unmap().Is4() {
			return ip.Unmap(), nil
		}
	}
	return netip.Addr{}, errors.New("no default route")
}

func (System) UDPPortFree(port int) bool {
	c, err := net.ListenUDP("udp", &net.UDPAddr{Port: port})
	if err != nil {
		return false
	}
	_ = c.Close()
	return true
}

func (System) Listen(addr string) (net.Listener, error) { return net.Listen("tcp4", addr) }

func prefixNet(p netip.Prefix) net.IPNet {
	return net.IPNet{IP: net.IP(p.Addr().AsSlice()), Mask: net.CIDRMask(p.Bits(), 32)}
}

func netToPrefix(n *net.IPNet) (netip.Prefix, bool) {
	ip, ok := netip.AddrFromSlice(n.IP)
	if !ok {
		return netip.Prefix{}, false
	}
	ip = ip.Unmap()
	if !ip.Is4() {
		return netip.Prefix{}, false
	}
	bits, size := n.Mask.Size()
	if size != 32 {
		return netip.Prefix{}, false
	}
	return netip.PrefixFrom(ip, bits), true
}
