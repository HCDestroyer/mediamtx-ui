package service

import (
	"context"
	"encoding/json"
	"os/exec"
	"strings"
	"testing"
	"time"

	"nodo/agent/internal/media"
	"nodo/agent/internal/slate"
	"nodo/agent/internal/testutil"
	"nodo/agent/internal/ts"
)

func slateStore(t *testing.T) *slate.Store {
	t.Helper()
	bin, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg is not installed")
	}
	st, err := slate.Open(t.TempDir(), bin)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Available(); err != nil {
		t.Skip(err)
	}
	return st
}

func TestSlateIsOffByDefault(t *testing.T) {
	store := slateStore(t)
	svc := testService(freePort(t), freePort(t), freePort(t))
	if _, ok := slate.Resolve(svc.Slate, store.Default(), svc.Name); ok {
		t.Fatal("a service must have no slate unless it is turned on")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	rt, err := StartWithSlate(ctx, svc, media.Config{}, quiet, &SlateFeed{Store: store})
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Stop()
	// Nothing ever arrives: without a slate the service just waits, as before.
	time.Sleep(5 * time.Second)
	st := rt.Status()
	if st.Slate != nil || st.ActiveInput != -1 {
		t.Fatalf("no slate expected: %+v active %d", st.Slate, st.ActiveInput)
	}
	for _, e := range st.Events {
		if e.Level == "warn" && len(e.Message) > 8 && e.Message[:8] == "Pantalla" {
			t.Fatalf("unexpected slate event: %s", e.Message)
		}
	}
	if len(st.Inputs) != len(svc.Inputs) {
		t.Fatalf("the hidden input must not be listed: %d inputs", len(st.Inputs))
	}
}

func TestSlateTakesOverOnlyWhenEveryInputIsDown(t *testing.T) {
	store := slateStore(t)
	srcA := testutil.MakeTS(t, 1331, []string{"eng", "spa"}, 2)
	in1, in2, out := freePort(t), freePort(t), freePort(t)
	svc := testService(in1, in2, out)
	svc.Slate = &slate.Channel{Mode: slate.On, Text: "Sin señal", AfterSec: slate.MinAfter}

	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	col := startCollector(t, ctx, out)
	spec, _ := slate.Resolve(svc.Slate, store.Default(), svc.Name)
	rt, err := StartWithSlate(ctx, svc, media.Config{}, quiet, &SlateFeed{Store: store, Spec: &spec})
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Stop()

	a := startSender(t, srcA, in1, 1500)
	waitFor(t, "input 1 active", 10*time.Second, func() bool { return rt.Status().ActiveInput == 0 })
	waitFor(t, "the clip is ready", 20*time.Second, func() bool { s := rt.Status().Slate; return s != nil && s.Ready })

	// While an input works, the slate never shows, however long we wait.
	end := time.Now().Add(slate.MinAfter*time.Second + 3*time.Second)
	for time.Now().Before(end) {
		if s := rt.Status().Slate; s.Active {
			t.Fatal("the slate took over while an input was delivering")
		}
		time.Sleep(200 * time.Millisecond)
	}
	if err := rt.SwitchTo(len(svc.Inputs)); err == nil {
		t.Fatal("the hidden slate input must not be selectable by hand")
	}

	// Every input is down: after the delay the screen takes over, the output keeps flowing with its own structure.
	a.Stop()
	waitFor(t, "the slate becomes active", 15*time.Second, func() bool { return rt.Status().Slate.Active })
	st := rt.Status()
	if st.ActiveInput != -1 || st.Slate.Since == 0 || st.Slate.Reason == "" {
		t.Fatalf("status while on the slate: %+v input %d", st.Slate, st.ActiveInput)
	}
	_, _, before := col.snapshot()
	waitFor(t, "the output keeps flowing from the slate", 5*time.Second, func() bool { _, _, n := col.snapshot(); return n > before+300 })
	p, _, _ := col.snapshot()
	if p == nil || p.Number != 100 || p.PCRPID != 256 {
		t.Fatalf("the output structure changed on the slate: %+v", p)
	}

	// A real input comes back and stays: the service returns to it.
	a2 := startSender(t, srcA, in1, 1500)
	defer a2.Stop()
	waitFor(t, "back on input 1", 20*time.Second, func() bool { s := rt.Status(); return !s.Slate.Active && s.ActiveInput == 0 })
	time.Sleep(300 * time.Millisecond)
	if _, cc, _ := col.snapshot(); cc != 0 {
		t.Fatalf("%d continuity errors across the switches to and from the slate", cc)
	}
	var enter, leave bool
	for _, e := range rt.Status().Events {
		if len(e.Message) > 26 && e.Message[:24] == "Pantalla de espera activ" {
			enter = true
		}
		if len(e.Message) > 26 && e.Message[:26] == "Pantalla de espera termina" {
			leave = true
		}
	}
	if !enter || !leave {
		t.Fatalf("entering and leaving the slate must be logged (enter=%v leave=%v)", enter, leave)
	}

	// Turning it off live takes the screen away without a restart.
	if err := rt.SetSlate(nil); err != nil {
		t.Fatal(err)
	}
	if rt.Status().Slate != nil {
		t.Fatal("a slate that was turned off must not be reported")
	}
}

func TestSlateWaitsForTheBufferToDrain(t *testing.T) {
	store := slateStore(t)
	srcA := testutil.MakeTS(t, 1331, []string{"eng", "spa"}, 2)
	in1, in2, out := freePort(t), freePort(t), freePort(t)
	svc := testService(in1, in2, out)
	svc.BufferMs = 3000
	svc.Slate = &slate.Channel{Mode: slate.On, AfterSec: slate.MinAfter}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	spec, _ := slate.Resolve(svc.Slate, store.Default(), svc.Name)
	rt, err := StartWithSlate(ctx, svc, media.Config{}, quiet, &SlateFeed{Store: store, Spec: &spec})
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Stop()
	a := startSender(t, srcA, in1, 1500)
	waitFor(t, "buffer playing", 20*time.Second, func() bool { s := rt.Status(); return s.ActiveInput == 0 && s.Buffer != nil && s.Buffer.Playing })
	waitFor(t, "the clip is ready", 20*time.Second, func() bool { s := rt.Status().Slate; return s != nil && s.Ready })
	a.Stop()
	waitFor(t, "the slate takes over", 25*time.Second, func() bool { return rt.Status().Slate.Active })
}

func TestSlateValidation(t *testing.T) {
	svc := testService(1, 2, 3)
	svc.Slate = &slate.Channel{Mode: "maybe"}
	if svc.Validate(media.Config{}) == nil {
		t.Fatal("a bad slate mode must be refused")
	}
	svc.Slate = &slate.Channel{Mode: slate.On, Text: "a\nb"}
	if svc.Validate(media.Config{}) == nil {
		t.Fatal("a text with control characters must be refused")
	}
	svc.Slate = &slate.Channel{Mode: slate.On, Background: "plaid"}
	if svc.Validate(media.Config{}) == nil {
		t.Fatal("an unknown background must be refused")
	}
	svc.Slate = &slate.Channel{Mode: slate.On, Background: slate.BgBars, Title: "Volvemos"}
	svc.Passthrough = true // its slate takes the program of what was playing
	if err := svc.Validate(media.Config{}); err != nil {
		t.Fatal(err)
	}
	// Off by default and invisible in the saved definition.
	plain := testService(1, 2, 3)
	b, _ := json.Marshal(plain)
	if strings.Contains(string(b), "slate") {
		t.Fatalf("a service without a slate must not save one: %s", b)
	}
}

func TestChangingTheSlateDoesNotRestartTheService(t *testing.T) {
	store := slateStore(t)
	m, _ := newManager(t)
	m.SetSlates(store)
	svc := testService(freePort(t), freePort(t), freePort(t))
	if _, err := m.Create(svc); err != nil {
		t.Fatal(err)
	}
	m.mu.Lock()
	before := m.items[svc.ID].rt
	m.mu.Unlock()
	svc.Slate = &slate.Channel{Mode: slate.On, Text: "Pronto", AfterSec: 5}
	v, err := m.Update(svc)
	if err != nil {
		t.Fatal(err)
	}
	m.mu.Lock()
	after := m.items[svc.ID].rt
	m.mu.Unlock()
	if before != after {
		t.Fatal("changing only the slate must not restart the service")
	}
	if v.Status.Slate == nil || v.Status.Slate.AfterSec != 5 {
		t.Fatalf("the running service must report the new slate: %+v", v.Status.Slate)
	}
	// The agent-wide default reaches services that follow it.
	svc.Slate = nil
	if _, err := m.Update(svc); err != nil {
		t.Fatal(err)
	}
	if got, _ := m.Get(svc.ID); got.Status.Slate != nil {
		t.Fatal("with no default, a service that follows it has no slate")
	}
	if err := store.SetDefault(slate.Settings{Enabled: true, AfterSec: 7}); err != nil {
		t.Fatal(err)
	}
	m.ReloadSlates()
	if got, _ := m.Get(svc.ID); got.Status.Slate == nil || got.Status.Slate.AfterSec != 7 {
		t.Fatalf("the default must apply live: %+v", got.Status.Slate)
	}
	if m.SlateInUse("0123456789abcdef.png") {
		t.Fatal("nothing uses that picture")
	}
}

// A passthrough channel's waiting screen goes out on the program the channel had: same program number, PMT PID and
// video and audio PIDs, with a new PMT version naming the clip's codecs. Coming back, the source passes as it is.
func TestPassthroughSlateKeepsTheProgram(t *testing.T) {
	store := slateStore(t)
	src := testutil.MakeTS(t, 1331, []string{"spa"}, 2)
	in1, in2, out := freePort(t), freePort(t), freePort(t)
	svc := testService(in1, in2, out)
	svc.Passthrough = true
	svc.Slate = &slate.Channel{Mode: slate.On, Background: slate.BgBars, AfterSec: slate.MinAfter}
	if err := svc.Validate(media.Config{}); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	col := startCollectorFor(t, ctx, out, 0)
	spec, _ := slate.Resolve(svc.Slate, store.Default(), svc.Name)
	rt, err := StartWithSlate(ctx, svc, media.Config{}, quiet, &SlateFeed{Store: store, Spec: &spec})
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Stop()

	a := startSender(t, src, in1, 1500)
	waitFor(t, "input 1 active", 10*time.Second, func() bool { return rt.Status().ActiveInput == 0 })
	waitFor(t, "the clip is ready", 20*time.Second, func() bool { s := rt.Status().Slate; return s != nil && s.Ready })
	var live *ts.Program
	waitFor(t, "the source program at the output", 5*time.Second, func() bool { live, _, _ = col.snapshot(); return live != nil })

	a.Stop()
	waitFor(t, "the slate becomes active", 15*time.Second, func() bool { return rt.Status().Slate.Active })
	var onSlate *ts.Program
	waitFor(t, "the slate on the channel's program", 5*time.Second, func() bool {
		onSlate, _, _ = col.snapshot()
		return onSlate != nil && onSlate.Version != live.Version
	})
	if onSlate.Number != live.Number || onSlate.PMTPID != live.PMTPID || len(onSlate.Streams) != 2 {
		t.Fatalf("source %+v, slate %+v", live, onSlate)
	}
	if onSlate.Streams[0].PID != 1331 || onSlate.Streams[0].Kind != ts.KindVideo || onSlate.Streams[1].PID != 1332 || onSlate.Streams[1].Kind != ts.KindAudio {
		t.Fatalf("the slate must use the channel's PIDs: %+v", onSlate.Streams)
	}
	_, _, before := col.snapshot()
	waitFor(t, "the output keeps flowing from the slate", 5*time.Second, func() bool { _, _, n := col.snapshot(); return n > before+300 })
	col.mu.Lock()
	for pid := range col.pids {
		if pid == 256 || pid == 257 {
			col.mu.Unlock()
			t.Fatalf("a PID of the clip reached the output: %d", pid)
		}
	}
	col.mu.Unlock()

	a2 := startSender(t, src, in1, 1500)
	defer a2.Stop()
	waitFor(t, "back on input 1", 20*time.Second, func() bool { s := rt.Status(); return !s.Slate.Active && s.ActiveInput == 0 })
	waitFor(t, "the source program again", 5*time.Second, func() bool { p, _, _ := col.snapshot(); return p != nil && p.Version == live.Version })
}
