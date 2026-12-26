package uplink

import (
	"net"
	"slices"
	"testing"
)

func TestRealBySwitch(t *testing.T) {
	for _, x := range []struct {
		name    string
		gateway bool
		want    bool
	}{{"vEthernet (Proveedor A)", true, true}, {"vEthernet (WSL)", false, false}, {"Ethernet", true, false}, {"wg0", true, false}} {
		if got := realBySwitch(Iface{Name: x.name, Gateway: x.gateway}); got != x.want {
			t.Errorf("%s: %v", x.name, got)
		}
	}
}

func TestTheAddressesOfACard(t *testing.T) {
	var all []*net.IPNet
	for _, a := range []string{"192.168.100.50/24", "192.168.1.50/24", "192.168.1.51/24", "192.168.1.52/24"} {
		ip, n, _ := net.ParseCIDR(a)
		n.IP = ip
		all = append(all, n)
	}
	x := Iface{ID: "Ethernet", Name: "Ethernet", Gateway: true, Next: net.IPv4(192, 168, 1, 1).To4()}
	x.choose(all)
	o := x.Others()
	if x.IP.String() != "192.168.1.50" || len(o) != 2 || o[1].ID != "Ethernet 192.168.1.52" || o[1].IP.String() != "192.168.1.52" || !slices.Equal(x.Lost(), []string{"192.168.100.50"}) {
		t.Errorf("%+v %+v", x, o)
	}
	if near, ok := x.To(net.IPv4(192, 168, 100, 9)); !ok || near.IP.String() != "192.168.100.50" {
		t.Errorf("a server on its other network: %+v", near)
	}
	if _, ok := x.To(net.IPv4(8, 8, 8, 8)); ok {
		t.Error("a server that is far")
	}
	if _, ok := x.To(nil); ok {
		t.Error("a server with a name")
	}
	y := Iface{ID: "eth0"} // the router is not known
	y.choose(all)
	if y.IP.String() != "192.168.100.50" || len(y.Others()) != 0 {
		t.Errorf("%+v", y)
	}
}

func TestTheRouterOfThisComputer(t *testing.T) {
	all, err := Interfaces()
	if err != nil {
		t.Fatal(err)
	}
	for _, i := range all {
		t.Log(i.ID, i.Kind, i.Virtual, i.Gateway, i.Next, len(i.More))
	}
}
