package host

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDefaultRoutesFromProc(t *testing.T) {
	root := t.TempDir()
	_ = os.MkdirAll(filepath.Join(root, "proc/net"), 0o755)
	// eth0 via 192.168.1.1 metric 100, eth1 via 10.20.0.1 metric 200, a LAN route and a down default.
	table := "Iface\tDestination\tGateway \tFlags\tRefCnt\tUse\tMetric\tMask\t\tMTU\tWindow\tIRTT\n" +
		"eth1\t00000000\t0100140A\t0003\t0\t0\t200\t00000000\t0\t0\t0\n" +
		"eth0\t00000000\t0101A8C0\t0003\t0\t0\t100\t00000000\t0\t0\t0\n" +
		"eth0\t0001A8C0\t00000000\t0001\t0\t0\t100\t00FFFFFF\t0\t0\t0\n" +
		"eth2\t00000000\t0102A8C0\t0002\t0\t0\t300\t00000000\t0\t0\t0\n"
	_ = os.WriteFile(filepath.Join(root, "proc/net/route"), []byte(table), 0o644)
	got := readDefaultRoutes(root)
	if len(got) != 2 || got[0] != (Route{"eth0", "192.168.1.1", 100}) || got[1] != (Route{"eth1", "10.20.0.1", 200}) {
		t.Fatalf("%+v", got)
	}
}

func TestSourceRulesAndTheAdvice(t *testing.T) {
	rules := parseSourceRules([]byte(`[{"priority":0,"src":"all","table":"local"},{"priority":1001,"src":"10.20.0.5","table":"101"},{"priority":32766,"src":"all","table":"main"}]`))
	if len(rules) != 1 || rules[0] != (SourceRule{"10.20.0.5", "101"}) {
		t.Fatalf("%+v", rules)
	}
	v := View{}
	v.Interfaces = []Interface{{Name: "eth0", Addrs: []string{"192.168.1.10/24"}}, {Name: "eth1", Addrs: []string{"10.20.0.5/24", "fe80::1/64"}}}
	v.Exits = Exits{Defaults: []Route{{"eth0", "192.168.1.1", 100}, {"eth1", "10.20.0.1", 200}}, RulesKnown: true}
	if n := uncoveredExits(v); n != 2 {
		t.Fatalf("no rules: %d", n)
	}
	v.Exits.Rules = rules
	if n := uncoveredExits(v); n != 1 {
		t.Fatalf("one covered: %d", n)
	}
	v.Exits.RulesKnown = false
	if n := uncoveredExits(v); n != 0 {
		t.Fatal("unknown rules: no claim")
	}
	v.Exits = Exits{Defaults: []Route{{"eth0", "192.168.1.1", 100}}, RulesKnown: true}
	if n := uncoveredExits(v); n != 0 {
		t.Fatal("one exit needs nothing")
	}
}
