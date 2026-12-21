package service

import (
	"context"
	"sort"
	"strconv"
	"testing"
	"time"

	"nodo/agent/internal/media"
	"nodo/agent/internal/testutil"
	"nodo/agent/internal/ts"
)

// longestSilence returns the longest time the output went without a video packet while the source was cut for
// stall seconds in the middle of the run.
func longestSilence(t *testing.T, bufferMs int, stall time.Duration) (time.Duration, *Runtime) {
	t.Helper()
	src := testutil.MakeTS(t, 1331, []string{"eng", "spa"}, 2)
	in, out := freePort(t), freePort(t)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	t.Cleanup(cancel)
	col := startCollector(t, ctx, out)
	svc := testService(in, in, out)
	svc.Inputs = svc.Inputs[:1]
	svc.Inputs[0].URL = "udp://127.0.0.1:" + strconv.Itoa(in)
	svc.Inputs[0].TimeoutSec = 30 // the stall must not trigger a failover or hide the effect
	svc.BufferMs = bufferMs
	rt, err := Start(ctx, svc, media.Config{}, quiet)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(rt.Stop)
	time.Sleep(200 * time.Millisecond)
	s := startSender(t, src, in, 1500)
	videoPackets := func() uint64 {
		col.mu.Lock()
		defer col.mu.Unlock()
		return col.pids[256]
	}
	waitFor(t, "video flows", 15*time.Second, func() bool { return videoPackets() > 500 })
	time.Sleep(time.Duration(bufferMs)*time.Millisecond + 4*time.Second) // let the buffer and its rate settle
	s.Stop()
	cut := time.Now()
	var restarted *sender
	var worst time.Duration
	last, lastAt := videoPackets(), time.Now()
	for time.Since(cut) < stall+4*time.Second {
		if restarted == nil && time.Since(cut) >= stall {
			restarted = startSender(t, src, in, 1500)
		}
		time.Sleep(20 * time.Millisecond)
		if n := videoPackets(); n != last {
			last, lastAt = n, time.Now()
		} else if d := time.Since(lastAt); d > worst {
			worst = d
		}
	}
	if restarted != nil {
		restarted.Stop()
	}
	return worst, rt
}

func TestBufferHidesAStallFromTheOutput(t *testing.T) {
	if testing.Short() {
		t.Skip("real-time test")
	}
	plain, _ := longestSilence(t, 0, 1500*time.Millisecond)
	if plain < time.Second {
		t.Fatalf("control: without a buffer the output must go quiet, silence was %v", plain)
	}
	buffered, rt := longestSilence(t, 3000, 1500*time.Millisecond)
	if buffered > 500*time.Millisecond {
		t.Fatalf("with a 3 s buffer a 1.5 s stall must not reach the output, silence was %v", buffered)
	}
	st := rt.Status()
	if st.Buffer == nil || st.Buffer.TargetMs != 3000 {
		t.Fatalf("the status must report the buffer: %+v", st.Buffer)
	}
	if st.Buffer.Underruns != 0 {
		t.Fatalf("underruns: %d", st.Buffer.Underruns)
	}
}

func TestBufferValidation(t *testing.T) {
	s := testService(1, 2, 3)
	for _, ms := range []int{100, 499, 30001, -5} {
		s.BufferMs = ms
		if s.Validate(media.Config{}) == nil {
			t.Errorf("bufferMs %d must be refused", ms)
		}
	}
	for _, ms := range []int{0, 500, 4000, 30000} {
		s.BufferMs = ms
		if err := s.Validate(media.Config{}); err != nil {
			t.Errorf("bufferMs %d: %v", ms, err)
		}
	}
}

// A buffered service must still fail over to its backup, whose own buffer is already full, with the structure intact.
func TestBufferedFailoverUsesTheBackupBuffer(t *testing.T) {
	if testing.Short() {
		t.Skip("real-time test")
	}
	srcA := testutil.MakeTS(t, 1331, []string{"eng", "spa"}, 2)
	srcB := testutil.MakeTS(t, 2000, []string{"spa", "eng"}, 2)
	in1, in2, out := freePort(t), freePort(t), freePort(t)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	col := startCollector(t, ctx, out)
	svc := testService(in1, in2, out)
	svc.BufferMs = 1000
	rt, err := Start(ctx, svc, media.Config{}, quiet)
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Stop()
	time.Sleep(200 * time.Millisecond)
	a := startSender(t, srcA, in1, 1500)
	b := startSender(t, srcB, in2, 1500)
	defer b.Stop()
	waitFor(t, "input 1 plays through the buffer", 15*time.Second, func() bool {
		p, _, n := col.snapshot()
		return rt.Status().ActiveInput == 0 && p != nil && len(p.Streams) == 3 && n > 800
	})
	a.Stop()
	waitFor(t, "failover to input 2", 15*time.Second, func() bool { return rt.Status().ActiveInput == 1 })
	_, _, before := col.snapshot()
	waitFor(t, "input 2 plays", 8*time.Second, func() bool { _, _, n := col.snapshot(); return n > before+500 })
	p, ccErrors, _ := col.snapshot()
	if len(p.Streams) != 3 || p.Streams[0].PID != 256 {
		t.Fatalf("structure after failover: %+v", p.Streams)
	}
	if ccErrors != 0 {
		t.Fatalf("%d continuity errors across the switch", ccErrors)
	}
}

// rateWindows samples the output packet count every 500 ms and returns the bitrate (kbps) of each window.
func rateWindows(t *testing.T, bufferMs, cbrKbps int, stallAt, stall, total time.Duration) []float64 {
	t.Helper()
	src := testutil.MakeTS(t, 1331, []string{"eng", "spa"}, 2)
	in, out := freePort(t), freePort(t)
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	col := startCollector(t, ctx, out)
	svc := testService(in, in, out)
	svc.Inputs = svc.Inputs[:1]
	svc.Inputs[0].URL = "udp://127.0.0.1:" + strconv.Itoa(in)
	svc.Inputs[0].TimeoutSec = 30
	svc.BufferMs = bufferMs
	svc.Profile.CBRKbps = cbrKbps
	if cbrKbps == 0 {
		// The test measures what the buffer and the stabilizer deliver. A UDP output paces by the stream's own
		// clock by default, and this source is a 2 s file looped several times faster than its clock, so its PCR
		// jumps back every 0.35 s: the pacer then swings the rate by a factor of four for ten seconds, which says
		// nothing about the buffer. With a constant bitrate the stabilizer sets the pace itself, so only here.
		svc.Outputs[0].URL += "#no_sync"
	}
	rt, err := Start(ctx, svc, media.Config{}, quiet)
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Stop()
	time.Sleep(200 * time.Millisecond)
	s := startSender(t, src, in, 1500)
	start := time.Now()
	var rates []float64
	_, _, prev := col.snapshot()
	stopped, restarted := false, false
	for time.Since(start) < total {
		time.Sleep(500 * time.Millisecond)
		el := time.Since(start)
		if !stopped && el >= stallAt {
			s.Stop()
			stopped = true
		}
		if stopped && !restarted && el >= stallAt+stall {
			s = startSender(t, src, in, 1500)
			restarted = true
		}
		_, _, n := col.snapshot()
		if el > 6*time.Second { // skip start-up
			rates = append(rates, float64(n-prev)*ts.PacketSize*8/1000/0.5)
		}
		prev = n
	}
	s.Stop()
	return rates
}

func spread(r []float64) (min, max float64) {
	min, max = r[0], r[0]
	for _, v := range r {
		if v < min {
			min = v
		}
		if v > max {
			max = v
		}
	}
	return
}

func TestBufferedConstantBitrateStaysConstantThroughAStall(t *testing.T) {
	if testing.Short() {
		t.Skip("real-time test")
	}
	r := rateWindows(t, 3000, 3000, 14*time.Second, 1500*time.Millisecond, 24*time.Second)
	lo, hi := spread(r)
	t.Logf("CBR 3000 kbps, buffered, stall 1.5 s: min %.0f max %.0f kbps over %d windows", lo, hi, len(r))
	if lo < 3000*0.9 || hi > 3000*1.1 {
		t.Fatalf("the output rate moved outside ±10%% of the constant bitrate: %.0f..%.0f", lo, hi)
	}
}

func TestBufferedRateWithoutCBRStaysCloseToTheSource(t *testing.T) {
	if testing.Short() {
		t.Skip("real-time test")
	}
	r := rateWindows(t, 3000, 0, 14*time.Second, 1500*time.Millisecond, 26*time.Second)
	lo, hi := spread(r)
	t.Logf("no CBR, buffered, stall 1.5 s: min %.0f max %.0f kbps over %d windows", lo, hi, len(r))
	sorted := append([]float64(nil), r...)
	sort.Float64s(sorted)
	median := sorted[len(sorted)/2]
	// Without a PCR clock the buffer plays at the rate it measured, and after a stall that rate reads 6 to 10 % low for
	// about ten seconds (the seconds around the outage count as whole ones, see the board: playout.measure), so the
	// windows after the stall sit up to about 17 % under the median on a loaded machine. The bound is wide enough for
	// that and still far from what a stall that reaches the output does (a window at 0, or at half the rate).
	if lo < median*0.75 || hi > median*1.25 {
		t.Fatalf("the output rate left ±25%% of its median %.0f: %.0f..%.0f", median, lo, hi)
	}
}

func TestAutoCBRAssignsAndPadsToTheMeasuredRate(t *testing.T) {
	if testing.Short() {
		t.Skip("real-time test")
	}
	src := testutil.MakeTS(t, 1331, []string{"eng", "spa"}, 2)
	in, out := freePort(t), freePort(t)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	col := startCollector(t, ctx, out)
	svc := testService(in, in, out)
	svc.Inputs = svc.Inputs[:1]
	svc.Inputs[0].URL = "udp://127.0.0.1:" + strconv.Itoa(in)
	svc.Profile.CBRAuto = true
	if err := svc.Validate(media.Config{}); err != nil {
		t.Fatal(err)
	}
	rt, err := Start(ctx, svc, media.Config{}, quiet)
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Stop()
	time.Sleep(200 * time.Millisecond)
	s := startSender(t, src, in, 1500)
	defer s.Stop()
	if st := rt.Status(); !st.CBRAuto || st.CBRKbps != 0 {
		t.Fatalf("before measuring: %+v", st)
	}
	waitFor(t, "a rate is assigned", 30*time.Second, func() bool { return rt.Status().CBRKbps > 0 })
	kbps := rt.Status().CBRKbps
	if kbps < 1500 || kbps > 2300 {
		t.Fatalf("assigned %d kbps for a stream of about 1500", kbps)
	}
	_, _, n0 := col.snapshot()
	time.Sleep(4 * time.Second)
	_, _, n1 := col.snapshot()
	got := float64(n1-n0) * ts.PacketSize * 8 / 1000 / 4
	if got < float64(kbps)*0.93 || got > float64(kbps)*1.07 {
		t.Fatalf("the output runs at %.0f kbps, expected the assigned %d", got, kbps)
	}
}

func TestCBRAutoAndManualAreExclusive(t *testing.T) {
	s := testService(1, 2, 3)
	s.Profile.CBRAuto, s.Profile.CBRKbps = true, 3000
	if s.Validate(media.Config{}) == nil {
		t.Fatal("both set must be refused")
	}
}
