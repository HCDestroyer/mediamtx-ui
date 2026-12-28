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
	r, err := bond.Listen("127.0.0.1:0", back.LocalAddr().(*net.UDPAddr), nil)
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

// A radio link loses some confirmations too, and each one says nothing of ten packets. That is not a full link: every
// one of many equal links is measured well, not most of them.
func TestALinkThatLosesSomeIsMeasuredWellEveryTime(t *testing.T) {
	const n, mbps = 12, 5.0
	got := make(chan float64, n)
	for range n {
		go func() {
			got <- func() float64 {
				back, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
				if err != nil {
					return -1
				}
				defer back.Close()
				r, err := bond.Listen("127.0.0.1:0", back.LocalAddr().(*net.UDPAddr), nil)
				if err != nil {
					return -1
				}
				ctx, cancel := context.WithCancel(context.Background())
				defer cancel()
				go func() { _ = r.Run(ctx) }()
				s, err := bondtest.Start(ctx, uplink.Config{Server: r.Addr().String()},
					&bondtest.Link{Delay: 45 * time.Millisecond, Loss: 0.02, Mbps: mbps, Queue: 800 * time.Millisecond})
				if err != nil {
					return -1
				}
				var c []uplink.Capacity
				for range 10 { // its first words may get lost too
					time.Sleep(time.Second)
					if c, err = s.Measure(ctx, 7*time.Second); err != uplink.ErrNoLinks {
						break
					}
				}
				if err != nil || len(c) != 1 {
					return -1
				}
				return c[0].Mbps
			}()
		}()
	}
	for range n {
		if v := <-got; v < mbps*0.75 {
			t.Errorf("%.1f Mbit/s of %.0f", v, mbps)
		}
	}
}

// A server in the same network was measured as if it gave nothing: the way was too good.
func TestALinkWithoutLimitIsMeasured(t *testing.T) {
	back, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer back.Close()
	r, err := bond.Listen("127.0.0.1:0", back.LocalAddr().(*net.UDPAddr), nil)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { _ = r.Run(ctx) }()
	s, err := bondtest.Start(ctx, uplink.Config{Server: r.Addr().String()}, &bondtest.Link{Delay: time.Millisecond}, &bondtest.Link{})
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(1800 * time.Millisecond)
	got, err := s.Measure(ctx, 4*time.Second)
	if err != nil || len(got) != 2 {
		t.Fatal(got, err)
	}
	for _, c := range got {
		t.Logf("%s: %.1f Mbit/s", c.Name, c.Mbps)
		if c.Mbps < 15 || c.Mbps > 130 { // as much as is looked for, or what a busy computer lets
			t.Errorf("%s: %.1f Mbit/s", c.Name, c.Mbps)
		}
	}
}
