package uplink

import "testing"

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
