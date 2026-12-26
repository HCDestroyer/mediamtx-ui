package service

import (
	"context"
	"fmt"
	"net"
	"runtime"
	"sync"
	"testing"
	"time"

	"nodo/agent/internal/testutil"
)

// ear listens to an output and remembers the longest silence.
type ear struct {
	mu   sync.Mutex
	last time.Time
	gap  time.Duration
}

func listen(t *testing.T, port int) *ear {
	t.Helper()
	c, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: port})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	e := &ear{}
	go func() {
		buf := make([]byte, 2048)
		for {
			if _, err := c.Read(buf); err != nil {
				return
			}
			e.mu.Lock()
			if now := time.Now(); e.last.IsZero() {
				e.last = now
			} else {
				e.gap, e.last = max(e.gap, now.Sub(e.last)), now
			}
			e.mu.Unlock()
		}
	}()
	return e
}

// silence is the longest one since it was last asked, the present one included.
func (e *ear) silence() time.Duration {
	e.mu.Lock()
	defer e.mu.Unlock()
	g := max(e.gap, time.Since(e.last))
	e.gap = 0
	return g
}

func udpIn(port int) Input { return Input{URL: fmt.Sprintf("udp://127.0.0.1:%d", port), TimeoutSec: 1} }

type stage struct {
	t     *testing.T
	m     *Manager
	svc   Service
	first *Runtime
}

func onStage(t *testing.T, svc Service) *stage {
	t.Helper()
	m, _ := newManager(t)
	if _, err := m.Create(svc); err != nil {
		t.Fatal(err)
	}
	return &stage{t: t, m: m, svc: svc, first: m.items[svc.ID].rt}
}

func (s *stage) inputs(ins ...Input) {
	s.t.Helper()
	s.svc.Inputs = ins
	s.update()
}

func (s *stage) update() {
	s.t.Helper()
	if _, err := s.m.Update(s.svc); err != nil {
		s.t.Fatal(err)
	}
	if s.m.items[s.svc.ID].rt != s.first {
		s.t.Fatal("the channel started again")
	}
}

func (s *stage) plays(i int, within time.Duration) {
	s.t.Helper()
	waitFor(s.t, fmt.Sprintf("input %d on the air", i+1), within, func() bool { return s.first.Status().ActiveInput == i })
}

func source(t *testing.T, base, port int) *sender {
	t.Helper()
	s := startSender(t, endless(testutil.MakeTS(t, base, []string{"spa", "eng"}, 2)), port, 1500)
	t.Cleanup(s.Stop)
	return s
}

// The backups can be changed in any way without the one on the air noticing.
func TestChangingABackupIsNotNoticed(t *testing.T) {
	for _, pass := range []bool{false, true} {
		t.Run(fmt.Sprintf("passthrough=%v", pass), func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			a, b, c, out := freePort(t), freePort(t), freePort(t), freePort(t)
			program := uint16(100)
			if pass {
				program = 0
			}
			col := startCollectorFor(t, ctx, out, program)
			source(t, 1331, a)
			source(t, 2000, b)
			svc := testService(a, b, out)
			svc.Passthrough = pass
			s := onStage(t, svc)
			s.plays(0, 5*time.Second)
			col.flows(t, "the output")
			_, before, _ := col.snapshot()
			in := s.first.Status().Inputs[0].Program

			s.inputs(udpIn(a), udpIn(c)) // another backup
			s.inputs(udpIn(a), udpIn(c), udpIn(b))
			slow := udpIn(b)
			slow.TimeoutSec = 4
			s.inputs(udpIn(a), slow)
			s.svc.Backup.Mode = ModeManual // so that the order does not move it
			s.inputs(slow, udpIn(a))
			s.plays(1, time.Second)
			s.inputs(udpIn(a))
			s.plays(0, time.Second)
			col.flows(t, "the output, after it all")
			if _, errs, _ := col.snapshot(); errs != before {
				t.Errorf("%d continuity errors", errs-before)
			}
			if st := s.first.Status(); st.Inputs[0].Program != in || len(st.Inputs) != 1 {
				t.Error("the input on the air was opened again")
			}
		})
	}
}

// The one on the air is replaced: it stays until the new one is ready.
func TestReplacingTheInputOnTheAirLeavesNoSilence(t *testing.T) {
	for _, tc := range []struct {
		name   string
		buffer int
		pass   bool
	}{{"plain", 0, false}, {"buffered", 1000, false}, {"passthrough", 0, true}} {
		t.Run(tc.name, func(t *testing.T) {
			a, b, out := freePort(t), freePort(t), freePort(t)
			e := listen(t, out)
			source(t, 1331, a)
			svc := testService(a, a, out)
			svc.Inputs, svc.BufferMs, svc.Passthrough = svc.Inputs[:1], tc.buffer, tc.pass
			s := onStage(t, svc)
			s.plays(0, 5*time.Second)
			time.Sleep(1500 * time.Millisecond)
			e.silence()
			before := runtime.NumGoroutine()

			s.inputs(udpIn(b))
			time.Sleep(1200 * time.Millisecond) // nothing there yet
			if st := s.first.Status(); st.ActiveInput != -1 || len(st.Inputs) != 1 {
				t.Errorf("while it waits: %d of %d", st.ActiveInput, len(st.Inputs))
			}
			source(t, 2000, b)
			s.plays(0, 6*time.Second)
			time.Sleep(500 * time.Millisecond)
			if g := e.silence(); g > 400*time.Millisecond {
				t.Errorf("%v of silence", g)
			}
			waitFor(t, "the old one to be gone", 3*time.Second, func() bool { return runtime.NumGoroutine() <= before+2 })
			if p := s.first.Status().Inputs[0].Program; p == nil || p.Streams[0].PID != 2000 {
				t.Errorf("it plays %+v", p)
			}
		})
	}
}

func TestTheInputOnTheAirIsTakenOut(t *testing.T) {
	a, b, out := freePort(t), freePort(t), freePort(t)
	e := listen(t, out)
	source(t, 1331, a)
	source(t, 2000, b)
	s := onStage(t, testService(a, b, out))
	s.plays(0, 5*time.Second)
	waitFor(t, "the backup", 4*time.Second, func() bool { return s.first.Status().Inputs[1].Program != nil })
	time.Sleep(time.Second) // a channel that has just started has a pause of its own
	e.silence()
	s.inputs(udpIn(b))
	s.plays(0, 200*time.Millisecond)
	time.Sleep(300 * time.Millisecond)
	if g := e.silence(); g > 300*time.Millisecond {
		t.Errorf("%v of silence with a backup ready", g)
	}
}

// The one on the air is taken out and the only one left is still connecting.
func TestTheInputOnTheAirIsTakenOutAndNoneIsReady(t *testing.T) {
	a, b, dead, out := freePort(t), freePort(t), freePort(t), freePort(t)
	e := listen(t, out)
	source(t, 1331, a)
	s := onStage(t, testService(dead, a, out))
	s.plays(1, 5*time.Second)
	time.Sleep(time.Second)
	e.silence()
	s.inputs(udpIn(b))
	time.Sleep(700 * time.Millisecond)
	s.inputs(udpIn(dead), udpIn(b)) // and it changes again meanwhile
	time.Sleep(300 * time.Millisecond)
	source(t, 2000, b)
	s.plays(1, 5*time.Second)
	time.Sleep(300 * time.Millisecond)
	if g := e.silence(); g > 400*time.Millisecond {
		t.Errorf("%v of silence", g)
	}
}

// A channel that fails while it takes a change must not hold whoever asked, nor the rest of the server.
func TestAChannelThatFailsWhileItChanges(t *testing.T) {
	s := onStage(t, testService(freePort(t), freePort(t), freePort(t)))
	broken := s.svc
	broken.Inputs = []Input{udpIn(freePort(t))}
	armed := make(chan struct{})
	var once sync.Once
	hook := func(string) { // it runs in the channel's own loop
		once.Do(func() { s.first.inputs[0].stop = func() { panic("simulated bug") }; close(armed) })
	}
	testHook.Store(&hook)
	t.Cleanup(func() { testHook.Store(nil) })
	<-armed
	done := make(chan error, 1)
	go func() { _, err := s.m.Update(broken); done <- err }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(4 * time.Second):
		t.Fatal("the server is stuck")
	}
	if v, _ := s.m.Get(broken.ID); v.Status.State != "running" || len(v.Status.Inputs) != 1 {
		t.Errorf("after the fault: %+v", v.Status)
	}
}

// A wrong address does not keep the old source for ever, and can be put right.
func TestAReplacementThatNeverComes(t *testing.T) {
	holdOld = time.Second
	t.Cleanup(func() { holdOld = 15 * time.Second })
	a, b, dead, out := freePort(t), freePort(t), freePort(t), freePort(t)
	source(t, 1331, a)
	source(t, 2000, b)
	e := listen(t, out)
	s := onStage(t, testService(a, b, out))
	s.plays(0, 5*time.Second)
	waitFor(t, "the backup", 4*time.Second, func() bool { return s.first.Status().Inputs[1].Program != nil })
	time.Sleep(time.Second) // a channel that has just started has a pause of its own
	e.silence()
	s.inputs(udpIn(dead), udpIn(b))
	s.plays(1, 3*time.Second) // the backup, once it has waited
	if g := e.silence(); g > 400*time.Millisecond {
		t.Errorf("%v of silence", g)
	}
	s.inputs(udpIn(dead)) // now without a backup
	s.plays(-1, 3*time.Second)
	s.inputs(udpIn(a))
	s.plays(0, 4*time.Second)
	time.Sleep(time.Second)
	e.silence()
	s.inputs(udpIn(dead)) // changed one's mind while the old one is still there
	s.inputs(udpIn(a))
	s.plays(0, time.Second)
	time.Sleep(300 * time.Millisecond)
	if g := e.silence(); g > 300*time.Millisecond {
		t.Errorf("%v of silence after going back", g)
	}
}

// Two that need the same port cannot be open at once.
func TestAnInputChangesOnTheSamePort(t *testing.T) {
	a, out := freePort(t), freePort(t)
	source(t, 1331, a)
	svc := testService(a, a, out)
	svc.Inputs = svc.Inputs[:1]
	s := onStage(t, svc)
	s.plays(0, 5*time.Second)
	in := udpIn(a)
	in.URL += "#pnr=7"
	s.inputs(in)
	waitFor(t, "the same source with other options", 6*time.Second, func() bool {
		st := s.first.Status()
		return st.ActiveInput == 0 && st.Inputs[0].Kbps > 500
	})
}

// These were saved and did nothing until the channel was started again.
func TestBufferQualityAndBackupAreAppliedOnTheAir(t *testing.T) {
	a, b, out := freePort(t), freePort(t), freePort(t)
	source(t, 1331, a)
	source(t, 2000, b)
	e := listen(t, out)
	svc := testService(b, a, out)
	svc.Backup.Mode = ModeManual
	s := onStage(t, svc)
	waitFor(t, "both", 5*time.Second, func() bool {
		st := s.first.Status()
		return st.Inputs[0].Program != nil && st.Inputs[1].Program != nil && st.ActiveInput >= 0
	})
	if err := s.first.SwitchTo(1); err != nil {
		t.Fatal(err)
	}
	if err := s.first.Release(); err != nil {
		t.Fatal(err)
	}
	time.Sleep(time.Second) // a channel that has just started has a pause of its own
	e.silence()
	s.svc.QualityFailover = true
	for _, ms := range []int{1000, 2000, 500, 0} {
		s.svc.BufferMs = ms
		s.update()
		waitFor(t, fmt.Sprintf("a buffer of %d ms", ms), 6*time.Second, func() bool {
			b := s.first.Status().Buffer
			return ms == 0 && b == nil || b != nil && b.TargetMs == int64(ms) && b.Playing && b.FillMs > int64(ms)*7/10
		})
		time.Sleep(700 * time.Millisecond)
		if g := e.silence(); g > 400*time.Millisecond {
			t.Errorf("%v of silence going to a buffer of %d ms", g, ms)
		}
	}
	if s.first.Status().Inputs[1].Quality == nil {
		t.Error("the quality is not looked at")
	}
	s.svc.QualityFailover = false
	s.svc.Backup = Backup{Mode: ModeActive, ReturnDelaySec: 1}
	s.update()
	s.plays(0, 3*time.Second) // the preferred one, now that it may
}

func TestManyInputChangesLeaveNothingBehind(t *testing.T) {
	a, b, out := freePort(t), freePort(t), freePort(t)
	source(t, 1331, a)
	svc := testService(a, a, out)
	svc.Inputs = svc.Inputs[:1]
	s := onStage(t, svc)
	s.plays(0, 5*time.Second)
	before := runtime.NumGoroutine()
	for i := range 40 {
		s.inputs(udpIn(a), Input{URL: fmt.Sprintf("srt://127.0.0.1:%d#mode=listener&latency=%d", b, 100+i)})
		s.inputs(udpIn(a))
	}
	waitFor(t, "every old input to be gone", 6*time.Second, func() bool { return runtime.NumGoroutine() <= before+2 })
	s.plays(0, time.Second)
}
