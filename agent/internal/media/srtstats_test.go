package media

import (
	"encoding/json"
	"net"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/datarhei/gosrt"
)

// fakeConn is a connection whose statistics a test controls.
type fakeConn struct {
	srt.Conn // nil: only the methods below are used
	mu       sync.Mutex
	st       srt.Statistics
	addr     net.Addr
}

func (f *fakeConn) Stats(s *srt.Statistics) {
	f.mu.Lock()
	*s = f.st
	f.mu.Unlock()
}
func (f *fakeConn) RemoteAddr() net.Addr { return f.addr }
func (f *fakeConn) StreamId() string     { return "secret-stream-id" }

func newFake(i int) *fakeConn {
	return &fakeConn{addr: &net.UDPAddr{IP: net.IPv4(10, 0, byte(i/250), byte(i%250)), Port: 4000 + i}}
}

func (f *fakeConn) advance(recv, lost, retrans, dropped uint64, rtt, mbps float64) {
	f.mu.Lock()
	a := &f.st.Accumulated
	a.PktRecv += recv
	a.PktRecvLoss += lost
	a.PktRecvRetrans += retrans
	a.PktRecvDrop += dropped
	f.st.Instantaneous.MsRTT = rtt
	f.st.Instantaneous.MbpsRecvRate = mbps
	f.st.Instantaneous.MbpsLinkCapacity = 100
	f.st.Instantaneous.MsRecvTsbPdDelay = 120
	f.mu.Unlock()
}

func TestWindowsShowTheRecentPastNotTheTotals(t *testing.T) {
	var st peerState
	var s srt.Statistics
	st.record(&s) // baseline
	// 4 minutes of a clean link (1000 pkt/s), then 10 seconds with 5 % loss and some drops.
	for i := 0; i < 240; i++ {
		s.Accumulated.PktRecv += 1000
		st.record(&s)
	}
	for i := 0; i < 10; i++ {
		s.Accumulated.PktRecv += 1000
		s.Accumulated.PktRecvLoss += 50
		s.Accumulated.PktRecvRetrans += 45
		s.Accumulated.PktRecvDrop += 5
		st.record(&s)
	}
	w10 := st.counts(10, false).window()
	w60 := st.counts(60, false).window()
	if w10.LossPct < 4.9 || w10.LossPct > 5.1 || w10.DroppedPkts != 50 || w10.RetransPct < 4.4 || w10.RetransPct > 4.6 {
		t.Fatalf("10 s window: %+v", w10)
	}
	if w60.LossPct < 0.8 || w60.LossPct > 0.9 || w60.DroppedPkts != 50 {
		t.Fatalf("60 s window must dilute the burst: %+v", w60)
	}
	// The cumulative figure the old field reports would be 500/250000 = 0.2 %, which hides the burst.
	if st.n != 250 {
		t.Fatalf("samples: %d", st.n)
	}
}

func TestCounterResetDoesNotSpike(t *testing.T) {
	var st peerState
	var s srt.Statistics
	s.Accumulated.PktRecv = 5000
	st.record(&s)
	s.Accumulated.PktRecv = 6000
	st.record(&s)
	s.Accumulated = srt.StatisticsAccumulated{PktRecv: 10} // the counters restarted
	st.record(&s)
	s.Accumulated.PktRecv = 1010
	st.record(&s)
	c := st.counts(10, false)
	if c.pkts != 2000 || c.lost != 0 {
		t.Fatalf("after a reset: %+v", c)
	}
}

func TestRingIsBounded(t *testing.T) {
	var st peerState
	var s srt.Statistics
	for i := 0; i < ringSeconds*3; i++ {
		s.Accumulated.PktRecv += 10
		st.record(&s)
	}
	if st.n != ringSeconds || len(st.history(false)) != maxHistory {
		t.Fatalf("n=%d history=%d", st.n, len(st.history(false)))
	}
}

func TestHistoryBucketsAreAlignedToTheNewestSample(t *testing.T) {
	var st peerState
	var s srt.Statistics
	st.record(&s)
	for i := 0; i < 12; i++ { // 2 full buckets and a partial one
		s.Accumulated.PktRecv += 100
		if i >= 10 {
			s.Accumulated.PktRecvDrop++
		}
		s.Instantaneous.MbpsRecvRate = 4
		st.record(&s)
	}
	h := st.history(false)
	if len(h) != 3 {
		t.Fatalf("%d buckets", len(h))
	}
	if h[2].Dropped != 2 || h[0].Dropped != 0 || h[1].Dropped != 0 || h[2].Mbps != 4 {
		t.Fatalf("%+v", h)
	}
}

func hist(n int, f func(i int) HistPoint) []HistPoint {
	out := make([]HistPoint, n)
	for i := range out {
		out[i] = f(i)
	}
	return out
}

func codes(fs []Finding) string {
	var c []string
	for _, f := range fs {
		c = append(c, f.Code+":"+f.Severity)
	}
	return strings.Join(c, ",")
}

func TestDiagnoseThresholds(t *testing.T) {
	clean := hist(12, func(int) HistPoint { return HistPoint{Mbps: 5, RTTMs: 20} })
	cases := []struct {
		name string
		p    PeerInfo
		want string
	}{
		{"healthy", PeerInfo{RTTMs: 20, LatencyMs: 120, Mbps: 5, CapacityMbps: 100, History: clean}, "healthy:info"},
		{"no data yet", PeerInfo{}, "healthy:info"},
		{"latency exactly 4x rtt is fine", PeerInfo{RTTMs: 30, LatencyMs: 120}, "healthy:info"},
		{"latency below 4x rtt", PeerInfo{RTTMs: 30, LatencyMs: 119}, "latency-low:warn"},
		{"bandwidth at 80 percent is fine", PeerInfo{Mbps: 80, CapacityMbps: 100}, "healthy:info"},
		{"bandwidth tight", PeerInfo{Mbps: 81, CapacityMbps: 100}, "bandwidth-tight:warn"},
		{"bandwidth saturated", PeerInfo{Mbps: 96, CapacityMbps: 100}, "bandwidth-tight:bad"},
		{"drops in two buckets are not continuous", PeerInfo{History: hist(12, func(i int) HistPoint {
			return HistPoint{Dropped: uint64(i % 6 / 5)} // buckets 5 and 11
		})}, "healthy:info"},
		{"drops continuous", PeerInfo{History: hist(12, func(i int) HistPoint { return HistPoint{Dropped: uint64(i % 2)} })}, "drops-continuous:bad"},
		{"old drops outside the last minute are ignored", PeerInfo{History: append(
			hist(10, func(int) HistPoint { return HistPoint{Dropped: 5} }),
			hist(12, func(int) HistPoint { return HistPoint{} })...)}, "healthy:info"},
		{"loss burst recovered by ARQ", PeerInfo{History: hist(12, func(i int) HistPoint {
			if i == 4 {
				return HistPoint{LossPct: 3}
			}
			return HistPoint{}
		})}, "loss-burst:info"},
		{"loss with drops is not a harmless burst", PeerInfo{History: hist(12, func(i int) HistPoint {
			if i == 4 {
				return HistPoint{LossPct: 3, Dropped: 2}
			}
			return HistPoint{}
		})}, "healthy:info"},
		{"rtt unstable", PeerInfo{RTTMs: 40, RTTJitterMs: 25}, "rtt-unstable:warn"},
		{"small jitter on a fast link is fine", PeerInfo{RTTMs: 3, RTTJitterMs: 6}, "healthy:info"},
		{"worst first", PeerInfo{RTTMs: 30, LatencyMs: 60, Mbps: 99, CapacityMbps: 100}, "bandwidth-tight:bad,latency-low:warn"},
	}
	for _, c := range cases {
		if got := codes(Diagnose(c.p)); got != c.want {
			t.Errorf("%s: got %s, want %s", c.name, got, c.want)
		}
	}
	f := Diagnose(PeerInfo{RTTMs: 30, LatencyMs: 60})[0]
	if f.Params["minMs"] != 120 || f.Params["latencyMs"] != 60 {
		t.Fatalf("params: %+v", f.Params)
	}
}

func TestPeerSetSamplesAndStopsItsGoroutine(t *testing.T) {
	before := runtime.NumGoroutine()
	var p peerSet
	c := newFake(1)
	p.add(c)
	c.advance(0, 0, 0, 0, 20, 5)
	p.sampleAll() // baseline
	for i := 0; i < 15; i++ {
		c.advance(1000, 10, 9, 1, 20, 5)
		p.sampleAll()
	}
	l := p.stats(false)
	if l == nil || len(l.Conns) != 1 {
		t.Fatalf("%+v", l)
	}
	pi := l.Conns[0]
	if pi.Win10 == nil || pi.Win10.Pkts != 10000 || pi.Win10.DroppedPkts != 10 || pi.Win60.Pkts != 15000 {
		t.Fatalf("windows: %+v %+v", pi.Win10, pi.Win60)
	}
	if pi.LatencyMs != 120 || pi.CapacityMbps != 100 || len(pi.History) != 3 {
		t.Fatalf("peer: %+v", pi)
	}
	if l.Win10 == nil || l.LatencyMs != 120 || len(l.Findings) == 0 {
		t.Fatalf("link: %+v", l)
	}
	if b, _ := json.Marshal(l); strings.Contains(string(b), "secret-stream-id") {
		t.Fatalf("stream id leaked: %s", b)
	}
	p.remove(c)
	if p.stop != nil || len(p.state) != 0 {
		t.Fatal("the sampler must stop with the last connection")
	}
	deadline := time.Now().Add(2 * time.Second)
	for runtime.NumGoroutine() > before && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if n := runtime.NumGoroutine(); n > before {
		t.Fatalf("goroutine leak: %d -> %d", before, n)
	}
}

func TestSamplerTickerRuns(t *testing.T) {
	var p peerSet
	c := newFake(2)
	p.add(c)
	defer p.remove(c)
	deadline := time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		c.advance(100, 0, 0, 0, 10, 1)
		p.mu.Lock()
		n := p.state[c].n
		p.mu.Unlock()
		if n >= 2 {
			return
		}
		time.Sleep(200 * time.Millisecond)
	}
	t.Fatal("the ticker never sampled")
}

func TestManyPeersStayCheap(t *testing.T) {
	var p peerSet
	const n = 500
	conns := make([]*fakeConn, n)
	for i := range conns {
		conns[i] = newFake(i)
		p.add(conns[i])
	}
	defer func() {
		for _, c := range conns {
			p.remove(c)
		}
	}()
	for round := 0; round < 60; round++ {
		for _, c := range conns {
			c.advance(1000, 2, 2, 0, 20, 5)
		}
		p.sampleAll()
	}
	start := time.Now()
	for i := 0; i < 10; i++ {
		p.sampleAll()
	}
	perTick := time.Since(start) / 10
	start = time.Now()
	l := p.stats(false)
	statsCost := time.Since(start)
	if len(l.Conns) != n {
		t.Fatalf("%d conns", len(l.Conns))
	}
	if perTick > 100*time.Millisecond || statsCost > 500*time.Millisecond {
		t.Fatalf("500 peers: sample tick %v, stats %v", perTick, statsCost)
	}
	t.Logf("500 peers: sample tick %v, stats %v", perTick, statsCost)
	if b, _ := json.Marshal(l); len(b) > 8<<20 {
		t.Fatalf("response is %d bytes", len(b))
	}
}

func BenchmarkSampleAll100Peers(b *testing.B) {
	var p peerSet
	for i := 0; i < 100; i++ {
		p.add(newFake(i))
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		p.sampleAll()
	}
}

// The total of missing packets goes up and down with those that come late: only what stays missing counts.
func TestLatePacketsDoNotAddUpAsLoss(t *testing.T) {
	var st peerState
	for i := uint64(0); i <= 60; i++ {
		s := &srt.Statistics{}
		s.Accumulated.PktRecv = 1000 * i
		s.Accumulated.PktRecvLoss = 5 * (i % 2) // five on their way at every other reading
		if i > 30 {
			s.Accumulated.PktRecvLoss += 100
		}
		st.record(s)
	}
	if c := st.counts(60, false); c.lost != 105 {
		t.Fatalf("%d lost, want the 100 that never came and the 5 of the mark", c.lost)
	}
}
