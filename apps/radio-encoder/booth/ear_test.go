package booth

import (
	"sync"
	"testing"
	"time"

	"nodo/radioenc/capture"
)

// earSink is a pair of headphones.
type earSink struct {
	mu     sync.Mutex
	top    float32
	blocks int
	closed bool
}

func (s *earSink) Write(b []float32) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.blocks++
	s.top = 0
	for _, v := range b {
		s.top = max(s.top, v, -v)
	}
}
func (s *earSink) Err() error   { return nil }
func (s *earSink) Name() string { return "Audífonos" }
func (s *earSink) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closed = true
	return nil
}

func (s *earSink) now() (float32, int, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.top, s.blocks, s.closed
}

// The announcer hears the microphone alone, at the volume of the headphones, and not twice when the air has it too.
func TestAnnouncerHearsTheMicrophone(t *testing.T) {
	b, _ := engineBooth(t)
	var mu sync.Mutex
	var sinks []*earSink
	device := ""
	b.ear.open = func(id string, _ capture.Format) (capture.Sink, error) {
		mu.Lock()
		defer mu.Unlock()
		s := &earSink{}
		sinks, device = append(sinks, s), id
		return s, nil
	}
	b.mon.open = func(string, capture.Format) (capture.Sink, error) { return &earSink{}, nil }
	last := func() *earSink {
		mu.Lock()
		defer mu.Unlock()
		if len(sinks) == 0 {
			return nil
		}
		return sinks[len(sinks)-1]
	}
	wait := func(what string, ok func() bool) {
		t.Helper()
		for end := time.Now().Add(5 * time.Second); !ok(); time.Sleep(20 * time.Millisecond) {
			if time.Now().After(end) {
				t.Fatal("timed out: " + what)
			}
		}
	}
	p, _ := b.Auto()
	if err := p.TestMic("tone:1000"); err != nil {
		t.Fatal(err)
	}
	time.Sleep(200 * time.Millisecond)
	if last() != nil {
		t.Fatal("it plays without being asked")
	}
	set := p.MicSettings()
	set.Listen, set.ListenDevice = true, "{audifonos}"
	if err := p.SetMicSettings(set); err != nil {
		t.Fatal(err)
	}
	wait("the voice in the headphones", func() bool { s := last(); return s != nil && func() bool { top, _, _ := s.now(); return top > 0.1 }() })
	if device != "{audifonos}" || b.micView(p).Ear.Name != "Audífonos" {
		t.Fatalf("on %q, %+v", device, b.micView(p).Ear)
	}
	full, _, _ := last().now()
	set.ListenVolume = 50
	_ = p.SetMicSettings(set)
	wait("half the volume", func() bool { top, _, _ := last().now(); return top < full*0.55 && top > full*0.45 })

	// On the air, with the monitor playing the voice too: only one of them.
	s := b.Settings()
	s.Input = AutoInput
	if err := b.Apply(s); err != nil {
		t.Fatal(err)
	}
	wait("the automation as the input", b.hearsAuto.Load)
	if err := b.SetMonitor(MonitorSettings{On: true, KeepOnMic: true}); err != nil {
		t.Fatal(err)
	}
	if err := p.SetMic(true, "tone:1000"); err != nil {
		t.Fatal(err)
	}
	was := last()
	wait("the straight one quiet", func() bool { _, _, closed := was.now(); return closed && b.micView(p).Ear.Air })
	if err := b.SetMonitor(MonitorSettings{On: true}); err != nil {
		t.Fatal(err)
	}
	wait("and back when the air's goes quiet", func() bool { s := last(); _, n, closed := s.now(); return s != was && n > 0 && !closed })
	if err := p.SetMic(false, ""); err != nil {
		t.Fatal(err)
	}
	wait("the headphones let go", func() bool { _, _, closed := last().now(); return closed })
}
