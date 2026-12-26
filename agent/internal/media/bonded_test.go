package media

import (
	"context"
	"encoding/binary"
	"fmt"
	"net"
	"sync"
	"testing"
	"time"

	srt "github.com/datarhei/gosrt"

	"nodo/agent/internal/addr"
	"nodo/agent/internal/bond/bondtest"
	"nodo/agent/internal/ts"
	"nodo/agent/uplink"
)

// counted is a run of TS packets that carry their number.
func counted(from uint32) []byte {
	b := make([]byte, srtPayload)
	for i := range srtPayload / ts.PacketSize {
		p := b[i*ts.PacketSize:]
		p[0], p[1], p[2], p[3] = 0x47, 0x01, 0x00, 0x10
		binary.BigEndian.PutUint32(p[4:], from+uint32(i))
	}
	return b
}

type arrivals struct {
	mu    sync.Mutex
	have  uint32 // the next number due
	lost  int
	back  int
	holes []string // packet and how many
}

func (a *arrivals) emit(b []byte) {
	a.mu.Lock()
	defer a.mu.Unlock()
	for i := 0; i+ts.PacketSize <= len(b); i += ts.PacketSize {
		if ts.PID(b[i:]) != 0x100 {
			continue
		}
		switch n := binary.BigEndian.Uint32(b[i+4:]); {
		case n < a.have:
			a.back++
		default:
			if n > a.have {
				a.holes = append(a.holes, fmt.Sprintf("%d+%d", a.have/7, (n-a.have)/7))
			}
			a.lost += int(n - a.have)
			a.have = n + 1
		}
	}
}

func (a *arrivals) read() (uint32, int, int) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.have, a.lost, a.back
}

func freeUDP(t *testing.T) string {
	t.Helper()
	c, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	return c.LocalAddr().String()
}

// A stream goes by Wi-Fi, mobile data and a satellite at once; two of them fail on the way and one loses packets. What
// comes out is whole and in order.
func TestAStreamByThreeLinksComesOutWhole(t *testing.T) {
	at := freeUDP(t)
	a, err := addr.Parse("srtla://" + at + "#latency=1600&passphrase=0123456789ab&streamid=movil")
	if err != nil {
		t.Fatal(err)
	}
	in, err := NewInput(a, Config{})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var got arrivals
	ran := make(chan error, 1)
	go func() { ran <- in.Run(ctx, got.emit) }()
	time.Sleep(200 * time.Millisecond)

	// None of them carries the 3.6 Mbit/s of the stream alone, except the satellite.
	wifi := &bondtest.Link{Delay: 10 * time.Millisecond, Mbps: 2, Queue: 300 * time.Millisecond}
	mobile := &bondtest.Link{Delay: 45 * time.Millisecond, Loss: 0.02, Mbps: 3, Queue: 500 * time.Millisecond}
	satellite := &bondtest.Link{Delay: 280 * time.Millisecond, Mbps: 8, Queue: 300 * time.Millisecond}
	s, err := bondtest.Start(ctx, uplink.Config{Server: at, Latency: 1600 * time.Millisecond}, wifi, mobile, satellite)
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(1200 * time.Millisecond) // all three are in
	cfg := srt.DefaultConfig()
	cfg.Latency, cfg.PayloadSize, cfg.StreamId, cfg.Passphrase = 1600*time.Millisecond, srtPayload, "movil", "0123456789ab"
	cfg.OverheadBW = 100 // the usual senders do not limit what they send again as this library does (25 %)
	conn, err := srt.Dial("srt", s.Addr(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()

	const every, total = 3 * time.Millisecond, 4000 // 3.5 Mbit/s for 12 s
	links := func() []string {
		st := in.(LinkReporter).LinkStats()
		if st == nil || len(st.Conns) != 1 {
			t.Fatalf("stats: %+v", st)
		}
		var out []string
		for _, l := range st.Conns[0].Links {
			out = append(out, fmt.Sprintf("%.1f Mbit/s %.0f%% active=%v", l.Mbps, l.Share, l.Active))
		}
		return out
	}
	began := time.Now()
	for i := range total {
		time.Sleep(time.Until(began.Add(time.Duration(i) * every)))
		switch i {
		case 1200:
			t.Log("three links:", links())
			wifi.Cut.Store(true)
		case 2600:
			t.Log("without the Wi-Fi:", links())
			wifi.Cut.Store(false)
			satellite.Cut.Store(true)
		}
		if _, err := conn.Write(counted(uint32(i) * 7)); err != nil {
			t.Fatalf("packet %d: %v", i, err)
		}
	}
	t.Log("without the satellite:", links())
	go func() { // the stream goes on: the loss of a last packet would never be noticed
		for i := total; ctx.Err() == nil; i++ {
			_, _ = conn.Write(counted(uint32(i) * 7))
			time.Sleep(every)
		}
	}()
	deadline := time.Now().Add(6 * time.Second)
	for {
		have, lost, back := got.read()
		if have >= total*7 {
			if lost != 0 || back != 0 {
				t.Errorf("%d packets lost, %d out of order: %v", lost, back, got.holes)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("got up to %d of %d, %d lost", have, total*7, lost)
		}
		time.Sleep(50 * time.Millisecond)
	}
	for name, l := range map[string]*bondtest.Link{"wifi": wifi, "mobile": mobile, "satellite": satellite} {
		t.Logf("%s: %d packets", name, l.Packets.Load())
		if l.Packets.Load() < 200 {
			t.Errorf("%s took only %d packets", name, l.Packets.Load())
		}
	}
	for _, l := range s.Status().Links {
		t.Logf("the sender says of %s: %s, %.0f ms, %.1f%% lost", l.Name, l.State, l.RTTMs, l.LossPct)
	}
	st := in.(LinkReporter).LinkStats()
	t.Logf("dropped %d, retransmitted %d, rtt %.0f", st.Dropped, st.Retransmitted, st.RTTMs)
	cancel()
	select {
	case err := <-ran:
		if err != nil {
			t.Errorf("Run: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the input did not stop")
	}
}

// A program that stops and starts again, or one that takes the place of another, does not wait for the links.
func TestTheNextStreamStartsAtOnce(t *testing.T) {
	at := freeUDP(t)
	a, err := addr.Parse("srtla://" + at + "#latency=300&streamid=movil")
	if err != nil {
		t.Fatal(err)
	}
	in, err := NewInput(a, Config{})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var got arrivals
	ran := make(chan struct{})
	go func() {
		defer close(ran)
		for ctx.Err() == nil { // as the service does
			_ = in.Run(ctx, got.emit)
			time.Sleep(300 * time.Millisecond)
		}
	}()
	time.Sleep(200 * time.Millisecond)
	s, err := bondtest.Start(ctx, uplink.Config{Server: at, Latency: 300 * time.Millisecond}, &bondtest.Link{Delay: 5 * time.Millisecond, Mbps: 20, Queue: 300 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(time.Second)
	cfg := srt.DefaultConfig()
	cfg.Latency, cfg.PayloadSize, cfg.StreamId = 300*time.Millisecond, srtPayload, "movil"
	cfg.ConnectionTimeout = 250 * time.Millisecond
	n := uint32(0)
	for turn := range 3 {
		asked := time.Now()
		conn, err := srt.Dial("srt", s.Addr(), cfg)
		for err != nil && time.Since(asked) < 5*time.Second { // this library asks once; the programs go on asking
			conn, err = srt.Dial("srt", s.Addr(), cfg)
		}
		if err != nil {
			t.Fatalf("stream %d: %v", turn, err)
		}
		if d := time.Since(asked); d > 1500*time.Millisecond {
			t.Errorf("stream %d waited %v", turn, d)
		}
		for range 100 {
			_, _ = conn.Write(counted(n))
			n += 7
			time.Sleep(3 * time.Millisecond)
		}
		time.Sleep(400 * time.Millisecond)
		conn.Close()
		if have, _, _ := got.read(); have < n-70 {
			t.Errorf("stream %d: got up to %d of %d", turn, have, n)
		}
	}
	cancel()
	<-ran
	time.Sleep(50 * time.Millisecond)
	c, err := net.ListenPacket("udp4", at)
	if err != nil {
		t.Fatalf("the port is still taken: %v", err)
	}
	c.Close()
}

func TestBondedAddresses(t *testing.T) {
	for raw, ok := range map[string]bool{
		"srtla://:5000": true, "srtla://0.0.0.0:5000#latency=3000&streamid=x": true, "srtla://:5000#mode=caller": false, "srtla://:0": false,
		"srtla://:5000#passphrase=short": false,
	} {
		a, err := addr.Parse(raw)
		if err != nil {
			t.Fatal(err)
		}
		in, err := NewInput(a, Config{})
		if (err == nil) != ok {
			t.Errorf("%s: %v", raw, err)
		}
		if raw == "srtla://:5000" && in.(*bondedInput).s.cfg.Latency != 2*time.Second {
			t.Errorf("latency %v", in.(*bondedInput).s.cfg.Latency)
		}
	}
}
