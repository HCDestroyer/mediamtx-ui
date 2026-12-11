package dvb

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"
)

func sat(freq int, pol string) Adapter {
	a := Adapter{ID: "sat1", Tune: Tune{System: "dvbs2", FreqMHz: freq, Pol: pol, SymbolRateKsps: 27500}}
	a.Normalize()
	return a
}

func TestPlanUniversalLNB(t *testing.T) {
	low, err := sat(10800, "V").Plan()
	if err != nil || low.IFkHz != 1_050_000 || low.HighBand || low.Voltage18 {
		t.Fatalf("low band vertical: %+v %v", low, err)
	}
	high, err := sat(12150, "H").Plan()
	if err != nil || high.IFkHz != 1_550_000 || !high.HighBand || !high.Voltage18 {
		t.Fatalf("high band horizontal: %+v %v", high, err)
	}
}

func TestPlanDiSEqCCommittedByte(t *testing.T) {
	a := sat(12150, "H") // high band + horizontal
	a.Tune.DiSEqC.Port = 3
	p, _ := a.Plan()
	// F0 | (3-1)<<2 | horizontal(2) | high band(1) = F0 | 8 | 2 | 1 = FB
	if len(p.DiSEqC) != 4 || p.DiSEqC[0] != 0xE0 || p.DiSEqC[2] != 0x38 || p.DiSEqC[3] != 0xFB {
		t.Fatalf("diseqc = % X", p.DiSEqC)
	}
	b := sat(10800, "V")
	b.Tune.DiSEqC.Port = 1
	if p, _ := b.Plan(); p.DiSEqC[3] != 0xF0 {
		t.Fatalf("port A, low, vertical = % X", p.DiSEqC)
	}
}

func TestPlanCBand(t *testing.T) {
	a := sat(3800, "H")
	a.Tune.LNB = LNB{Type: "single", LOF1: 5150}
	p, err := a.Plan()
	if err != nil || p.IFkHz != 1_350_000 {
		t.Fatalf("c band: %+v %v", p, err)
	}
}

func TestValidate(t *testing.T) {
	bad := map[string]func(*Adapter){
		"frequency": func(a *Adapter) { a.Tune.FreqMHz = 100 },
		"polariz":   func(a *Adapter) { a.Tune.Pol = "X" },
		"symbol":    func(a *Adapter) { a.Tune.SymbolRateKsps = 10 },
		"QPSK only": func(a *Adapter) { a.Tune.System = "dvbs"; a.Tune.Modulation = "8psk" },
		"DiSEqC":    func(a *Adapter) { a.Tune.DiSEqC.Port = 9 },
		"intermed":  func(a *Adapter) { a.Tune.LNB = LNB{Type: "single", LOF1: 1000} },
		"id":        func(a *Adapter) { a.ID = "Not Valid" },
	}
	for want, mutate := range bad {
		a := sat(11880, "V")
		mutate(&a)
		a.Normalize()
		if err := a.Validate(); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: error = %v", want, err)
		}
	}
	if err := sat(11880, "V").Validate(); err != nil {
		t.Fatal(err)
	}
}

// ---- fake card ----

type fakeDev struct {
	mu       sync.Mutex
	locked   bool
	tuned    *Plan
	data     chan []byte
	failOpen error
	closed   bool
}

func (f *fakeDev) Tune(_ Adapter, p Plan) error { f.mu.Lock(); f.tuned = &p; f.mu.Unlock(); return nil }
func (f *fakeDev) Status() (Status, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return Status{Lock: f.locked, Signal: 80, Quality: 70}, nil
}
func (f *fakeDev) Stream() (io.ReadCloser, error) {
	return &fakeStream{f: f, done: make(chan struct{})}, nil
}
func (f *fakeDev) Close() error { f.mu.Lock(); f.closed = true; f.mu.Unlock(); return nil }

type fakeStream struct {
	f    *fakeDev
	done chan struct{}
	once sync.Once
}

// Read blocks like a device file and returns an error when the stream is closed, as closing a real file does.
func (s *fakeStream) Read(p []byte) (int, error) {
	select {
	case b, ok := <-s.f.data:
		if !ok {
			return 0, io.EOF
		}
		return copy(p, b), nil
	case <-s.done:
		return 0, io.ErrClosedPipe
	}
}
func (s *fakeStream) Close() error { s.once.Do(func() { close(s.done) }); return nil }

func packets(n int) []byte {
	b := make([]byte, 188*n)
	for i := 0; i < n; i++ {
		b[i*188] = 0x47
	}
	return b
}

func newRegistry(t *testing.T, dev *fakeDev) *Registry {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	open := func(Adapter) (Device, error) {
		if dev.failOpen != nil {
			return nil, dev.failOpen
		}
		return dev, nil
	}
	r := NewRegistry(ctx, open, slog.New(slog.NewTextHandler(io.Discard, nil)), nil)
	if _, err := r.Create(sat(11880, "V")); err != nil {
		t.Fatal(err)
	}
	return r
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	for i := 0; i < 200; i++ {
		if cond() {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

func TestSubscribersShareOneTunedCard(t *testing.T) {
	dev := &fakeDev{locked: true, data: make(chan []byte, 8)}
	r := newRegistry(t, dev)
	a, relA, err := r.Subscribe("sat1")
	if err != nil {
		t.Fatal(err)
	}
	b, relB, _ := r.Subscribe("sat1")
	defer relA()
	defer relB()
	dev.data <- packets(4)
	for _, ch := range []<-chan []byte{a, b} {
		select {
		case chunk := <-ch:
			if len(chunk) != 188*4 {
				t.Fatalf("chunk = %d bytes", len(chunk))
			}
		case <-time.After(2 * time.Second):
			t.Fatal("a subscriber got nothing")
		}
	}
	if dev.tuned == nil || dev.tuned.IFkHz != 1_280_000 {
		t.Fatalf("tuned = %+v", dev.tuned)
	}
	waitFor(t, "locked state", func() bool { return r.List()[0].State == StateLocked && r.List()[0].Subscribers == 2 })
}

func TestAlignmentIsRestored(t *testing.T) {
	dev := &fakeDev{locked: true, data: make(chan []byte, 8)}
	r := newRegistry(t, dev)
	ch, rel, _ := r.Subscribe("sat1")
	defer rel()
	// 50 bytes of garbage, then packets, delivered cut in the middle of a packet.
	stream := append(make([]byte, 50), packets(6)...)
	dev.data <- stream[:400]
	dev.data <- stream[400:]
	got := 0
	deadline := time.After(2 * time.Second)
	for got < 6*188 {
		select {
		case c := <-ch:
			if c[0] != 0x47 || len(c)%188 != 0 {
				t.Fatalf("unaligned chunk: first byte %#x, len %d", c[0], len(c))
			}
			got += len(c)
		case <-deadline:
			t.Fatalf("received %d bytes", got)
		}
	}
}

func TestFailedOpenIsReportedAndRetried(t *testing.T) {
	dev := &fakeDev{failOpen: errors.New("no such device")}
	r := newRegistry(t, dev)
	_, rel, _ := r.Subscribe("sat1")
	defer rel()
	waitFor(t, "failed state", func() bool {
		v := r.List()[0]
		return v.State == StateFailed && strings.Contains(v.Error, "no such device")
	})
}

func TestCardIsFreedWhenNobodyReads(t *testing.T) {
	old := releaseGraceForTest()
	defer old()
	dev := &fakeDev{locked: true, data: make(chan []byte, 1)}
	r := newRegistry(t, dev)
	_, rel, _ := r.Subscribe("sat1")
	waitFor(t, "locked", func() bool { return r.List()[0].State == StateLocked })
	rel()
	waitFor(t, "idle", func() bool { return r.List()[0].State == StateIdle })
	waitFor(t, "device closed", func() bool { dev.mu.Lock(); defer dev.mu.Unlock(); return dev.closed })
}

func TestDeleteRefusedWhileInUse(t *testing.T) {
	dev := &fakeDev{locked: true, data: make(chan []byte, 1)}
	r := newRegistry(t, dev)
	_, rel, _ := r.Subscribe("sat1")
	if err := r.Delete("sat1"); err == nil {
		t.Fatal("deleting an adapter in use must fail")
	}
	rel()
}

func releaseGraceForTest() func() {
	old := releaseGrace
	releaseGrace = 50 * time.Millisecond
	return func() { releaseGrace = old }
}
