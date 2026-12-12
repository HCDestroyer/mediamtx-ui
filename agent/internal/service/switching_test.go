package service

import (
	"context"
	"strconv"
	"strings"
	"testing"
	"time"

	"nodo/agent/internal/media"
	"nodo/agent/internal/stabilizer"
	"nodo/agent/internal/testutil"
)

// service3 is testService with one input per port (UDP, down after one second of silence).
func service3(ports []int, out int) Service {
	s := testService(ports[0], ports[1], out)
	s.Inputs = nil
	for _, p := range ports {
		s.Inputs = append(s.Inputs, Input{URL: "udp://127.0.0.1:" + strconv.Itoa(p), TimeoutSec: 1})
	}
	s.Normalize()
	return s
}

func ports(t *testing.T, n int) []int {
	p := make([]int, n)
	for i := range p {
		p[i] = freePort(t)
	}
	return p
}

func startRT(t *testing.T, s Service, d time.Duration) *Runtime {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), d)
	t.Cleanup(cancel)
	rt, err := Start(ctx, s, media.Config{}, quiet)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(rt.Stop)
	time.Sleep(200 * time.Millisecond)
	return rt
}

func rfc(d time.Duration) string { return time.Now().Add(d).UTC().Format(time.RFC3339) }

func TestCompatIsReportedForEveryInputAndFailoverPrefersTheOneThatFits(t *testing.T) {
	full := testutil.MakeTS(t, 1331, []string{"spa", "eng"}, 2)
	partial := testutil.MakeTS(t, 2000, []string{"spa"}, 2) // no English: PID 258 would stay empty
	p := ports(t, 2)
	rt := startRT(t, service3(p, freePort(t)), 40*time.Second)
	// Only the partial one first: it is all there is, so it is on air.
	a := startSender(t, partial, p[0], 1500)
	defer a.Stop()
	waitFor(t, "partial input on air", 10*time.Second, func() bool { return rt.Status().ActiveInput == 0 })
	st := rt.Status()
	c := st.Inputs[0].Compat
	if c == nil || c.State != stabilizer.CompatMissing || len(c.Missing) != 1 || c.Missing[0].OutPID != 258 {
		t.Fatalf("input 1 compat: %+v", c)
	}
	if st.Inputs[1].Compat == nil || st.Inputs[1].Compat.State != stabilizer.CompatUnknown {
		t.Fatalf("an input without a program is unknown: %+v", st.Inputs[1].Compat)
	}
	hasWarn := false
	for _, e := range st.Events {
		if strings.Contains(e.Message, "faltan pistas") && strings.Contains(e.Message, "258") {
			hasWarn = true
		}
		if strings.Contains(e.Message, "127.0.0.1") {
			t.Fatalf("an event carries an address: %q", e.Message)
		}
	}
	if !hasWarn {
		t.Fatal("choosing an input that leaves a PID empty must be logged naming it")
	}
	// The input that fits starts: it is in a better class, so after the return delay it takes over although the
	// partial one is healthy and has the higher priority.
	b := startSender(t, full, p[1], 1500)
	defer b.Stop()
	waitFor(t, "the input that fits takes over", 15*time.Second, func() bool { return rt.Status().ActiveInput == 1 })
	if c := rt.Status().Inputs[1].Compat; c == nil || c.State != stabilizer.CompatOK || c.Fed != 3 {
		t.Fatalf("input 2 compat: %+v", c)
	}
	// The partial one is up and has the priority by position, but must not take the channel back.
	time.Sleep(2500 * time.Millisecond)
	if rt.Status().ActiveInput != 1 {
		t.Fatal("an input that leaves a PID empty must not take the channel back from one that fits")
	}
}

func TestFailurePicksTheCompatibleInputOverAHigherOneThatIsPartial(t *testing.T) {
	full := testutil.MakeTS(t, 1331, []string{"spa", "eng"}, 2)
	partial := testutil.MakeTS(t, 2000, []string{"spa"}, 2)
	p := ports(t, 3)
	rt := startRT(t, service3(p, freePort(t)), 40*time.Second)
	a := startSender(t, full, p[0], 1500)
	b := startSender(t, partial, p[1], 1500)
	defer b.Stop()
	c := startSender(t, full, p[2], 1500)
	defer c.Stop()
	waitFor(t, "input 1 on air", 10*time.Second, func() bool { return rt.Status().ActiveInput == 0 })
	a.Stop()
	// Input 2 has priority over input 3 by position but leaves English empty: input 3 must be chosen.
	waitFor(t, "failover", 10*time.Second, func() bool { return rt.Status().ActiveInput >= 1 })
	time.Sleep(500 * time.Millisecond)
	if got := rt.Status().ActiveInput; got != 2 {
		t.Fatalf("active input %d: the one that fits (3) must beat the partial one (2)", got+1)
	}
}

func TestMapOverrideMakesADifferentStructureFit(t *testing.T) {
	other := testutil.MakeTS(t, 2000, []string{"fra", "deu"}, 2) // video 2000, fra 2001, deu 2002
	p := ports(t, 2)
	s := service3(p, freePort(t))
	rt := startRT(t, s, 30*time.Second)
	a := startSender(t, other, p[0], 1500)
	defer a.Stop()
	waitFor(t, "on air", 10*time.Second, func() bool { return rt.Status().ActiveInput == 0 })
	if c := rt.Status().Inputs[0].Compat; c == nil || c.State != stabilizer.CompatMissing {
		t.Fatalf("without a map the other languages leave both audios empty: %+v", c)
	}
	// The same service with the map: French feeds 257 and German 258.
	s.Inputs[0].Map = []stabilizer.MapRule{{OutPID: 257, InPID: 2001}, {OutPID: 258, InPID: 2002}}
	if err := s.Validate(media.Config{}); err != nil {
		t.Fatal(err)
	}
	p2 := ports(t, 2)
	s2 := service3(p2, freePort(t))
	s2.Inputs[0].Map = s.Inputs[0].Map
	cctx, ccancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer ccancel()
	col := startCollector(t, cctx, s2OutPort(s2))
	rt3 := startRT(t, s2, 30*time.Second)
	b := startSender(t, other, p2[0], 1500)
	defer b.Stop()
	waitFor(t, "on air with the map", 10*time.Second, func() bool { return rt3.Status().ActiveInput == 0 })
	st := rt3.Status()
	if c := st.Inputs[0].Compat; c == nil || c.State != stabilizer.CompatOK {
		t.Fatalf("the map must make it fit: %+v", c)
	}
	byOut := map[uint16]uint16{}
	for _, m := range st.Mapping {
		byOut[m.OutPID] = m.InPID
		if m.State != stabilizer.StateOK {
			t.Fatalf("mapping: %+v", m)
		}
	}
	if byOut[256] != 2000 || byOut[257] != 2001 || byOut[258] != 2002 {
		t.Fatalf("the output is fed by the wrong PIDs: %v", byOut)
	}
	waitFor(t, "data on the three output PIDs", 8*time.Second, func() bool {
		col.mu.Lock()
		defer col.mu.Unlock()
		return col.pids[256] > 20 && col.pids[257] > 5 && col.pids[258] > 5
	})
}

func s2OutPort(s Service) int {
	u := s.Outputs[0].URL
	n, _ := strconv.Atoi(u[strings.LastIndex(u, ":")+1:])
	return n
}

func ip(n int) *int { return &n }

func liveSetup(t *testing.T, mode string, live *Live, d time.Duration) (rt *Runtime, normal, ev *sender, evData []byte, evPort int) {
	t.Helper()
	src := testutil.MakeTS(t, 1331, []string{"spa", "eng"}, 2)
	evData = testutil.MakeTS(t, 2000, []string{"spa", "eng"}, 2)
	p := ports(t, 2)
	s := service3(p, freePort(t))
	s.Backup.Mode = mode
	s.Inputs[1].Live = live
	rt = startRT(t, s, d)
	normal = startSender(t, src, p[0], 1500)
	t.Cleanup(normal.Stop)
	waitFor(t, "ordinary input on air", 10*time.Second, func() bool { return rt.Status().ActiveInput == 0 })
	ev = startSender(t, evData, p[1], 1500)
	t.Cleanup(ev.Stop)
	return rt, normal, ev, evData, p[1]
}

// The event input bypasses the priority order and the backup mode: it takes a healthy, higher-priority input in
// "active" mode and in "manual" mode, and the log says so.
func TestLiveInputTakesTheChannelInEveryBackupMode(t *testing.T) {
	for _, mode := range []string{ModeActive, ModeManual} {
		t.Run(mode, func(t *testing.T) {
			rt, _, _, _, _ := liveSetup(t, mode, &Live{Enabled: true, TakeAfterSec: ip(1)}, 40*time.Second)
			waitFor(t, "the event input takes the channel", 12*time.Second, func() bool { return rt.Status().ActiveInput == 1 })
			st := rt.Status()
			if l := st.Inputs[1].Live; l == nil || l.State != "open" || !l.OnAir {
				t.Fatalf("live status: %+v", l)
			}
			if st.Inputs[0].Live != nil {
				t.Fatal("an ordinary input has no live status")
			}
			logged := false
			for _, e := range st.Events {
				logged = logged || strings.Contains(e.Message, "entrada en vivo 2")
			}
			if !logged {
				t.Fatal("taking the channel must be logged")
			}
		})
	}
}

// The flow must be present and clean for TakeAfterSec before the event input takes over (and it is not the
// backup return delay, which is 1 s here).
func TestLiveInputRespectsTakeAfterSec(t *testing.T) {
	rt, _, _, _, _ := liveSetup(t, ModeActive, &Live{Enabled: true, TakeAfterSec: ip(5)}, 40*time.Second)
	started := time.Now()
	time.Sleep(3 * time.Second)
	if rt.Status().ActiveInput != 0 {
		t.Fatal("the event input took the channel before its TakeAfterSec")
	}
	waitFor(t, "it takes the channel after TakeAfterSec", 12*time.Second, func() bool { return rt.Status().ActiveInput == 1 })
	if time.Since(started) < 4*time.Second {
		t.Fatalf("taken after only %s", time.Since(started))
	}
}

func TestLiveInputOutsideItsWindowStaysStandbyEvenWhenTheOtherFalls(t *testing.T) {
	rt, normal, _, _, _ := liveSetup(t, ModeActive, &Live{Enabled: true, From: rfc(time.Hour), TakeAfterSec: ip(0)}, 30*time.Second)
	time.Sleep(2500 * time.Millisecond)
	if rt.Status().ActiveInput != 0 {
		t.Fatal("a closed window must not take the channel")
	}
	if l := rt.Status().Inputs[1].Live; l == nil || l.State != "waiting" {
		t.Fatalf("live status: %+v", l)
	}
	normal.Stop()
	time.Sleep(3 * time.Second)
	if rt.Status().ActiveInput != 0 {
		t.Fatal("the event input outside its window must not be a backup either")
	}
}

// What the event input lacks is only reported: it still takes the channel, and the log says what is missing.
func TestLiveInputWithMissingStreamsStillTakesTheChannelAndWarns(t *testing.T) {
	src := testutil.MakeTS(t, 1331, []string{"spa", "eng"}, 2)
	partial := testutil.MakeTS(t, 2000, []string{"spa"}, 2) // no English
	p := ports(t, 2)
	s := service3(p, freePort(t))
	s.Inputs[1].Live = &Live{Enabled: true, TakeAfterSec: ip(0)}
	rt := startRT(t, s, 30*time.Second)
	a := startSender(t, src, p[0], 1500)
	defer a.Stop()
	waitFor(t, "ordinary input on air", 10*time.Second, func() bool { return rt.Status().ActiveInput == 0 })
	b := startSender(t, partial, p[1], 1500)
	defer b.Stop()
	waitFor(t, "the event input takes the channel", 12*time.Second, func() bool { return rt.Status().ActiveInput == 1 })
	if c := rt.Status().Inputs[1].Compat; c == nil || c.State != stabilizer.CompatMissing {
		t.Fatalf("compat: %+v", c)
	}
	warned := false
	for _, e := range rt.Status().Events {
		warned = warned || (strings.Contains(e.Message, "faltan pistas") && strings.Contains(e.Message, "258"))
	}
	if !warned {
		t.Fatal("the missing stream must be reported")
	}
}

// An event input is not always there: while it has no flow it is waiting, not failing. No warning events, no
// failover decisions on it; only its arrival and departure are logged.
func TestAbsentLiveInputIsNotAFault(t *testing.T) {
	src := testutil.MakeTS(t, 1331, []string{"spa", "eng"}, 2)
	live := testutil.MakeTS(t, 2000, []string{"spa", "eng"}, 2)
	p := ports(t, 2)
	s := service3(p, freePort(t))
	s.Inputs[1].Live = &Live{Enabled: true, TakeAfterSec: ip(0), HoldSec: ip(0)}
	rt := startRT(t, s, 40*time.Second)
	a := startSender(t, src, p[0], 1500)
	defer a.Stop()
	waitFor(t, "ordinary input on air", 10*time.Second, func() bool { return rt.Status().ActiveInput == 0 })
	time.Sleep(3 * time.Second) // well past the 1 s data timeout of the absent input
	st := rt.Status()
	if l := st.Inputs[1].Live; l == nil || l.Signal || st.Inputs[1].Up {
		t.Fatalf("an absent event input must report no signal: %+v up=%v", l, st.Inputs[1].Up)
	}
	for _, e := range st.Events {
		if e.Level != "info" && strings.Contains(e.Message, "Entrada 2") {
			t.Fatalf("the absent event input produced a warning: %+v", e)
		}
		if strings.Contains(e.Message, "sin datos") {
			t.Fatalf("an absent event input must not be logged as down: %+v", e)
		}
	}
	// It appears: that is news. It takes the channel; when it leaves, that is news too.
	b := startSender(t, live, p[1], 1500)
	waitFor(t, "the event input takes the channel", 12*time.Second, func() bool { return rt.Status().ActiveInput == 1 })
	b.Stop()
	waitFor(t, "back to the normal input", 12*time.Second, func() bool { return rt.Status().ActiveInput == 0 })
	var arrived, left bool
	for _, e := range rt.Status().Events {
		arrived = arrived || strings.Contains(e.Message, "Entrada en vivo 2: llegó señal")
		left = left || strings.Contains(e.Message, "Entrada en vivo 2: terminó la señal")
		if strings.Contains(e.Message, "sin datos") {
			t.Fatalf("a live input leaving is not a 'sin datos' warning: %+v", e)
		}
	}
	if !arrived || !left {
		t.Fatalf("arrival and departure must be logged (arrived=%v left=%v)", arrived, left)
	}
}

// An operator's manual choice beats the event input until it is released.
func TestManualPinBeatsTheLiveInputUntilReleased(t *testing.T) {
	rt, _, _, _, _ := liveSetup(t, ModeActive, &Live{Enabled: true, TakeAfterSec: ip(0)}, 40*time.Second)
	if err := rt.SwitchTo(0); err != nil {
		t.Fatal(err)
	}
	// The event input may have taken the channel just before the pin; pin the ordinary one again to be sure.
	waitFor(t, "pin the ordinary input", 5*time.Second, func() bool { return rt.SwitchTo(0) == nil && rt.Status().ActiveInput == 0 && rt.Status().Pinned })
	time.Sleep(3 * time.Second)
	if rt.Status().ActiveInput != 0 || !rt.Status().Pinned {
		t.Fatal("the event input took a channel the operator chose by hand")
	}
	if err := rt.Release(); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "released: the event input takes the channel", 10*time.Second, func() bool { return rt.Status().ActiveInput == 1 })
}

// When the window closes it stays HoldSec more seconds, then the normal order returns and it is not taken again.
func TestLiveInputLeavesAfterTheWindowAndHold(t *testing.T) {
	src := testutil.MakeTS(t, 1331, []string{"spa", "eng"}, 2)
	live := testutil.MakeTS(t, 2000, []string{"spa", "eng"}, 2)
	p := ports(t, 2)
	s := service3(p, freePort(t))
	s.Inputs[1].Live = &Live{Enabled: true, To: rfc(8 * time.Second), TakeAfterSec: ip(0), HoldSec: ip(2)}
	rt := startRT(t, s, 40*time.Second)
	a := startSender(t, src, p[0], 1500)
	defer a.Stop()
	b := startSender(t, live, p[1], 1500)
	defer b.Stop()
	waitFor(t, "the event input takes the channel", 10*time.Second, func() bool { return rt.Status().ActiveInput == 1 })
	waitFor(t, "back to the normal order after the window and hold", 25*time.Second, func() bool { return rt.Status().ActiveInput == 0 })
	if l := rt.Status().Inputs[1].Live; l == nil || l.State != "closed" || l.OnAir {
		t.Fatalf("live status after the window: %+v", l)
	}
	time.Sleep(2500 * time.Millisecond)
	if rt.Status().ActiveInput != 0 {
		t.Fatal("outside its window the event input must never be taken by itself")
	}
}

// A flow that drops keeps the channel for HoldSec (a flaky link does not make it flap), then the normal order applies.
func TestLiveInputThatDropsHoldsThenReturnsToTheNormalOrder(t *testing.T) {
	rt, _, ev, _, _ := liveSetup(t, ModeActive, &Live{Enabled: true, TakeAfterSec: ip(0), HoldSec: ip(4)}, 40*time.Second)
	waitFor(t, "event input on air", 12*time.Second, func() bool { return rt.Status().ActiveInput == 1 })
	ev.Stop()
	time.Sleep(2500 * time.Millisecond) // the 1 s data timeout has passed, the 4 s hold has not
	if rt.Status().ActiveInput != 1 {
		t.Fatal("the event input must hold the channel during its hold time")
	}
	waitFor(t, "the normal order returns after the hold", 12*time.Second, func() bool { return rt.Status().ActiveInput == 0 })
}

func TestReleaseLetsTheBackupPolicyMoveAgain(t *testing.T) {
	src := testutil.MakeTS(t, 1331, []string{"spa", "eng"}, 2)
	p := ports(t, 2)
	rt := startRT(t, service3(p, freePort(t)), 40*time.Second)
	a := startSender(t, src, p[0], 1500)
	defer a.Stop()
	b := startSender(t, src, p[1], 1500)
	defer b.Stop()
	waitFor(t, "input 1", 10*time.Second, func() bool { return rt.Status().ActiveInput == 0 })
	waitFor(t, "manual switch", 10*time.Second, func() bool { return rt.SwitchTo(1) == nil })
	if !rt.Status().Pinned {
		t.Fatal("status must say the choice is pinned")
	}
	time.Sleep(2500 * time.Millisecond)
	if rt.Status().ActiveInput != 1 {
		t.Fatal("a pinned choice must hold")
	}
	if err := rt.Release(); err != nil {
		t.Fatal(err)
	}
	if rt.Status().Pinned {
		t.Fatal("still pinned after release")
	}
	waitFor(t, "back to the preferred input", 10*time.Second, func() bool { return rt.Status().ActiveInput == 0 })
	if err := rt.Release(); err != nil {
		t.Fatal("releasing when nothing is pinned must be harmless")
	}
}

func TestSwitchingFieldsValidate(t *testing.T) {
	base := testService(1, 2, 3)
	cfg := media.Config{}
	ok := base
	ok.Inputs = []Input{{URL: "udp://127.0.0.1:5000", Map: []stabilizer.MapRule{{OutPID: 257, InPID: 2001}}, Live: &Live{Enabled: true, From: "2026-01-01T10:00:00Z", To: "2026-01-01T12:00:00Z", TakeAfterSec: ip(2), HoldSec: ip(60)}}}
	if err := ok.Validate(cfg); err != nil {
		t.Fatal(err)
	}
	cases := map[string]func(s *Service){
		"map pid not in profile": func(s *Service) { s.Inputs[0].Map = []stabilizer.MapRule{{OutPID: 999, InPID: 2001}} },
		"map in passthrough":     func(s *Service) { s.Passthrough = true },
		"bad from":               func(s *Service) { s.Inputs[0].Live.From = "mañana" },
		"to before from":         func(s *Service) { s.Inputs[0].Live.To = "2026-01-01T09:00:00Z" },
		"negative hold":          func(s *Service) { s.Inputs[0].Live.HoldSec = ip(-1) },
		"huge hold":              func(s *Service) { s.Inputs[0].Live.HoldSec = ip(99999) },
		"negative take":          func(s *Service) { s.Inputs[0].Live.TakeAfterSec = ip(-1) },
		"huge take":              func(s *Service) { s.Inputs[0].Live.TakeAfterSec = ip(31) },
	}
	for name, mut := range cases {
		s := ok
		s.Inputs = []Input{{URL: ok.Inputs[0].URL, Map: append([]stabilizer.MapRule(nil), ok.Inputs[0].Map...), Live: &Live{Enabled: true, From: ok.Inputs[0].Live.From, To: ok.Inputs[0].Live.To, HoldSec: ip(60)}}}
		mut(&s)
		if err := s.Validate(cfg); err == nil {
			t.Errorf("%s: must be rejected", name)
		}
	}
}
