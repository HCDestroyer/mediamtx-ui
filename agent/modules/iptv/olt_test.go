package iptv

import (
	"net/netip"
	"reflect"
	"testing"

	"nodo/agent/internal/module"
)

func TestIPRanges(t *testing.T) {
	var ips []netip.Addr
	for _, s := range []string{"239.10.0.3", "239.10.0.1", "239.10.0.2", "239.10.0.7", "239.10.0.2", "239.10.1.0", "239.10.0.255"} {
		ips = append(ips, netip.MustParseAddr(s))
	}
	want := []string{"239.10.0.1-239.10.0.3", "239.10.0.7", "239.10.0.255-239.10.1.0"}
	if got := ipRanges(ips); !reflect.DeepEqual(got, want) {
		t.Fatalf("%v", got)
	}
	if got := ipRanges(nil); len(got) != 0 {
		t.Fatalf("%v", got)
	}
}

func TestPackageGroups(t *testing.T) {
	m, _ := newModule(t)
	sub := seed(t, m, 1) // package Hogar: canal-local, noticias, oculto
	sub.Screens = 3      // this one pays for three
	if _, err := m.store.UpdateSubscriber(sub); err != nil {
		t.Fatal(err)
	}
	m.groupsFn = func() []module.Group {
		return []module.Group{
			{Channel: "canal-local", IP: "239.10.0.1", Port: 1234, RTP: true},
			{Channel: "oculto", IP: "239.10.0.5", Port: 1234},
			{Channel: "otro", IP: "239.10.0.9", Port: 1234},
		}
	}
	pkgs, _ := m.store.Packages()
	got, err := m.packageGroups(pkgs[0])
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Groups) != 1 || got.Groups[0].Name != "Canal Local HD" || !got.Groups[0].RTP || got.Groups[0].StreamID == 0 {
		t.Fatalf("%+v", got.Groups)
	}
	if !reflect.DeepEqual(got.Ranges, []string{"239.10.0.1"}) || !reflect.DeepEqual(got.Missing, []string{"Noticias 24"}) {
		t.Fatalf("%+v %+v", got.Ranges, got.Missing)
	}
	if got.MaxGroups != 1 || len(got.Exceptions) != 1 || got.Exceptions[0].Username != "abonado-1" || got.Exceptions[0].Screens != 3 {
		t.Fatalf("max %d %+v", got.MaxGroups, got.Exceptions)
	}
}
