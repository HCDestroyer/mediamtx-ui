package uplink

import (
	"net"
	"sort"
	"strings"
)

// Kinds of interface, for the icon and the name people see.
const (
	KindWifi   = "wifi"
	KindCable  = "cable"
	KindMobile = "mobile" // a modem, or a phone sharing its data by USB
	KindOther  = "other"
)

// Iface is a network interface that may lead to the server.
type Iface struct {
	ID      string // the system's name: it stays the same between restarts
	Name    string // for people: the name the user gave it, or the adapter's
	Kind    string
	IP      net.IP
	Index   int
	Virtual bool      // of another program (a VPN, a virtual machine): not a way of its own
	Gateway bool      // it has a way out to other networks
	Next    net.IP    // the router that the system uses by it, when it is known
	More    []Address // the other addresses it has

	nets []*net.IPNet
}

// Address is one more address of an interface.
type Address struct {
	IP net.IP
	// Way says whether what leaves with it arrives anywhere: the system uses one router per interface, so the addresses
	// that another router gave go nowhere.
	Way bool
}

// Others are its other addresses that may be used at the same time. They leave by the same router: it is worth it only when
// that router takes each address to a provider of its own.
func (i Iface) Others() []Iface {
	var out []Iface
	for _, a := range i.More {
		if a.Way {
			x := i
			x.ID, x.Name, x.IP, x.More = i.ID+" "+a.IP.String(), i.Name+", "+a.IP.String(), a.IP, nil
			out = append(out, x)
		}
	}
	return out
}

// Lost are its addresses that another router gave.
func (i Iface) Lost() []string {
	var out []string
	for _, a := range i.More {
		if !a.Way {
			out = append(out, a.IP.String())
		}
	}
	return out
}

// To is the interface with the address that shares a network with the server, if it has one: a server at the other end of a
// cable is reached with no router at all.
func (i Iface) To(server net.IP) (Iface, bool) {
	for _, n := range i.nets {
		if server != nil && n.Contains(server) {
			i.IP = n.IP.To4()
			return i, true
		}
	}
	return i, false
}

// choose takes the address that goes with the router in use, or the first one when that is not known.
func (i *Iface) choose(all []*net.IPNet) {
	i.nets = all
	at := 0
	for k, n := range all {
		if i.Next != nil && n.Contains(i.Next) {
			at = k
			break
		}
	}
	i.IP = all[at].IP.To4()
	for k, n := range all {
		if k != at {
			i.More = append(i.More, Address{IP: n.IP.To4(), Way: i.Next != nil && n.Contains(i.Next)})
		}
	}
}

// Path is the way out by it.
func (i Iface) Path(use string) Path {
	return Path{ID: i.ID, Name: i.Name, Kind: i.Kind, Use: use, Dial: By(i.IP, i.Index), Key: i.IP.String()}
}

// Interfaces lists the interfaces that are up and have an IPv4 address, the ones of use first.
func Interfaces() ([]Iface, error) {
	all, err := net.Interfaces()
	if err != nil {
		return nil, err
	}
	more := details()
	var out []Iface
	for _, i := range all {
		if i.Flags&net.FlagUp == 0 || i.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, err := i.Addrs()
		if err != nil {
			continue
		}
		var own []*net.IPNet
		for _, a := range addrs {
			if n, ok := a.(*net.IPNet); ok && n.IP.To4() != nil && n.IP.IsGlobalUnicast() {
				own = append(own, n)
			}
		}
		if len(own) == 0 {
			continue
		}
		x := Iface{ID: i.Name, Name: i.Name, Kind: KindOther, Index: i.Index}
		more(&x)
		x.choose(own)
		x.Virtual = (x.Virtual || virtualName(x.ID) || virtualName(x.Name)) && !realBySwitch(x)
		out = append(out, x)
	}
	rank := func(x Iface) int {
		switch {
		case x.Virtual:
			return 2
		case !x.Gateway:
			return 1
		}
		return 0
	}
	sort.SliceStable(out, func(a, b int) bool { return rank(out[a]) < rank(out[b]) })
	return out, nil
}

// realBySwitch says whether a network of Windows' own switch goes out: that is how it gives one card several VLAN, each with
// its provider. Those of WSL and of the virtual machines have no gateway.
func realBySwitch(x Iface) bool {
	return x.Gateway && strings.HasPrefix(strings.ToLower(x.Name), "vethernet")
}

// virtualName tells the adapters of virtual machines, containers and VPNs.
func virtualName(n string) bool {
	n = strings.ToLower(n)
	for _, p := range []string{"docker", "veth", "br-", "virbr", "vmnet", "wg", "tun", "tap", "tailscale", "zt", "cni", "flannel", "utun"} {
		if strings.HasPrefix(n, p) {
			return true
		}
	}
	for _, p := range []string{"vethernet", "virtualbox", "vmware", "hyper-v", "wireguard", "tailscale", "openvpn", "zerotier", "wintun", "tap-windows"} {
		if strings.Contains(n, p) {
			return true
		}
	}
	return false
}
