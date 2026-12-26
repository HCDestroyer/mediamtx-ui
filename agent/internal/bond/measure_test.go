package bond_test

import (
	"context"
	"net"
	"testing"
	"time"

	"nodo/agent/internal/bond"
	"nodo/agent/internal/bond/bondtest"
	"nodo/agent/uplink"
)

// Before streaming, the links are filled for a while: what each one gives comes out close to what it carries, whatever
// its delay, its loss and how much it queues. Nothing of it stays behind.
func TestTheLinksAreMeasured(t *testing.T) {
	back, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)}) // where the SRT listener would be
	if err != nil {
		t.Fatal(err)
	}
	defer back.Close()
	r, err := bond.Listen("127.0.0.1:0", back.LocalAddr().(*net.UDPAddr))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { _ = r.Run(ctx) }()
	links := []*bondtest.Link{
		{Delay: 10 * time.Millisecond, Mbps: 2, Queue: 300 * time.Millisecond},
		{Delay: 45 * time.Millisecond, Loss: 0.02, Mbps: 5, Queue: 800 * time.Millisecond},
		{Delay: 300 * time.Millisecond, Mbps: 10, Queue: 200 * time.Millisecond},
		{Delay: 5 * time.Millisecond, Mbps: 30, Queue: 50 * time.Millisecond},
	}
	s, err := bondtest.Start(ctx, uplink.Config{Server: r.Addr().String()}, links...)
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(1800 * time.Millisecond)
	got, err := s.Measure(ctx, 7*time.Second)
	if err != nil || len(got) != len(links) {
		t.Fatal(got, err)
	}
	for i, c := range got {
		t.Logf("%s: %.1f of %.0f Mbit/s", c.Name, c.Mbps, links[i].Mbps)
		if c.Mbps < links[i].Mbps*0.55 || c.Mbps > links[i].Mbps*1.15 {
			t.Errorf("%s: %.1f Mbit/s of %.0f", c.Name, c.Mbps, links[i].Mbps)
		}
	}
	if st := s.Status(); st.Measuring || st.Source {
		t.Errorf("%+v", st)
	}
}
