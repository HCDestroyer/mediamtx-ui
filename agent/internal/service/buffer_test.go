package service

import (
	"context"
	"strconv"
	"testing"
	"time"

	"nodo/agent/internal/media"
	"nodo/agent/internal/testutil"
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
