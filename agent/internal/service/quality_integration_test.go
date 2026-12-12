package service

import (
	"context"
	"net"
	"strings"
	"testing"
	"time"

	"nodo/agent/internal/media"
	"nodo/agent/internal/testutil"
	"nodo/agent/internal/ts"
)

// startLossySender replays data like startSender but silently drops one datagram in every dropEvery, which breaks
// the continuity counters of every PID the way a lossy path does. The input keeps "working": data keeps arriving.
func startLossySender(t *testing.T, data []byte, port, kbps, dropEvery int) *sender {
	t.Helper()
	conn, err := net.DialUDP("udp4", nil, &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: port})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	s := &sender{stop: cancel, done: make(chan struct{})}
	go func() {
		defer close(s.done)
		defer conn.Close()
		const dgram = 7 * ts.PacketSize
		interval := time.Duration(float64(dgram*8) / float64(kbps*1000) * float64(time.Second))
		next, n := time.Now(), 0
		for {
			for off := 0; off+dgram <= len(data); off += dgram {
				if ctx.Err() != nil {
					return
				}
				if n++; n%dropEvery != 0 {
					_, _ = conn.Write(data[off : off+dgram])
				}
				next = next.Add(interval)
				time.Sleep(time.Until(next))
			}
		}
	}()
	return s
}

func qualityService(in1, in2, out int) Service {
	s := testService(in1, in2, out)
	s.QualityFailover = true
	s.Inputs[0].TimeoutSec, s.Inputs[1].TimeoutSec = 5, 5
	s.Backup.ReturnDelaySec = 1
	return s
}

func activeSwitches(rt *Runtime) int {
	n := 0
	for _, e := range rt.Status().Events {
		if strings.Contains(e.Message, "Entrada activa") {
			n++
		}
	}
	return n
}

func hasEvent(rt *Runtime, sub string) bool {
	for _, e := range rt.Status().Events {
		if strings.Contains(e.Message, sub) {
			return true
		}
	}
	return false
}

// An input that keeps delivering a broken stream is abandoned for a clean backup, and taken back once it is clean.
func TestQualityFailoverLeavesABrokenInputAndReturns(t *testing.T) {
	if testing.Short() {
		t.Skip("real-time test")
	}
	src := testutil.MakeTS(t, 1331, []string{"eng", "spa"}, 30) // long, so the loop point (a PCR jump) is rare
	in1, in2, out := freePort(t), freePort(t), freePort(t)
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	col := startCollector(t, ctx, out)
	rt, err := Start(ctx, qualityService(in1, in2, out), media.Config{}, quiet)
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Stop()
	time.Sleep(200 * time.Millisecond)

	bad := startLossySender(t, src, in1, 1500, 4)
	good := startSender(t, src, in2, 1500)
	defer good.Stop()

	waitFor(t, "the broken preferred input is abandoned", 40*time.Second, func() bool { return rt.Status().ActiveInput == 1 })
	if !hasEvent(rt, "calidad degradada") {
		t.Fatalf("the reason must be in the history: %+v", rt.Status().Events)
	}
	st := rt.Status()
	if q := st.Inputs[0].Quality; q == nil || q.State != "degraded" || q.Reason == "" {
		t.Fatalf("status of the broken input: %+v", q)
	}
	if q := st.Inputs[1].Quality; q == nil || q.State != "ok" {
		t.Fatalf("status of the clean input: %+v", q)
	}
	_, _, before := col.snapshot()
	waitFor(t, "the backup keeps flowing", 8*time.Second, func() bool { _, _, n := col.snapshot(); return n > before+300 })

	// the preferred input is repaired
	bad.Stop()
	fixed := startSender(t, src, in1, 1500)
	defer fixed.Stop()
	defer func() {
		if t.Failed() {
			for _, e := range rt.Status().Events {
				t.Log(e.Message)
			}
			t.Logf("%+v %+v", rt.Status().Inputs[0].Quality, rt.Status().Inputs[1].Quality)
		}
	}()
	waitFor(t, "the repaired input is taken back", 60*time.Second, func() bool { return rt.Status().ActiveInput == 0 })
	if !hasEvent(rt, "la calidad se recuperó") {
		t.Fatalf("recovery must be in the history: %+v", rt.Status().Events)
	}
}

// When every input is broken the service stays where it is instead of hopping between them.
func TestQualityFailoverDoesNotFlapBetweenTwoBadInputs(t *testing.T) {
	if testing.Short() {
		t.Skip("real-time test")
	}
	src := testutil.MakeTS(t, 1331, []string{"eng", "spa"}, 30) // long, so the loop point (a PCR jump) is rare
	in1, in2, out := freePort(t), freePort(t), freePort(t)
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	rt, err := Start(ctx, qualityService(in1, in2, out), media.Config{}, quiet)
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Stop()
	time.Sleep(200 * time.Millisecond)
	a := startLossySender(t, src, in1, 1500, 4)
	defer a.Stop()
	b := startLossySender(t, src, in2, 1500, 3)
	defer b.Stop()
	waitFor(t, "both inputs are judged", 30*time.Second, func() bool {
		st := rt.Status()
		return st.Inputs[0].Quality != nil && st.Inputs[0].Quality.State == "degraded" && st.Inputs[1].Quality != nil && st.Inputs[1].Quality.State == "degraded"
	})
	settled := activeSwitches(rt)
	time.Sleep(20 * time.Second)
	if n := activeSwitches(rt); n != settled {
		t.Fatalf("the service switched %d time(s) between two degraded inputs", n-settled)
	}
	if rt.Status().State != "running" || rt.Status().ActiveInput < 0 {
		t.Fatalf("the service must keep an input: %+v", rt.Status().ActiveInput)
	}
}

// A service without the option ignores quality entirely, whatever the stream looks like.
func TestQualityFailoverIsOffByDefault(t *testing.T) {
	if testing.Short() {
		t.Skip("real-time test")
	}
	src := testutil.MakeTS(t, 1331, []string{"eng", "spa"}, 30) // long, so the loop point (a PCR jump) is rare
	in1, in2, out := freePort(t), freePort(t), freePort(t)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	svc := qualityService(in1, in2, out)
	svc.QualityFailover = false
	rt, err := Start(ctx, svc, media.Config{}, quiet)
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Stop()
	time.Sleep(200 * time.Millisecond)
	a := startLossySender(t, src, in1, 1500, 4)
	defer a.Stop()
	b := startSender(t, src, in2, 1500)
	defer b.Stop()
	waitFor(t, "input 1 active", 10*time.Second, func() bool { return rt.Status().ActiveInput == 0 })
	time.Sleep(15 * time.Second)
	if rt.Status().ActiveInput != 0 || rt.Status().Inputs[0].Quality != nil {
		t.Fatalf("quality must not matter when the option is off: active=%d q=%+v", rt.Status().ActiveInput, rt.Status().Inputs[0].Quality)
	}
}
