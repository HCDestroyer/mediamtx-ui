package booth

import (
	"errors"
	"sync"
	"testing"
	"time"

	"nodo/radioenc/capture"
)

// fakeSink records what it is given.
type fakeSink struct {
	mu     sync.Mutex
	got    []float32
	err    error
	closed bool
}

func (f *fakeSink) Write(b []float32) {
	f.mu.Lock()
	f.got = append(f.got, b...)
	f.mu.Unlock()
}
func (f *fakeSink) Err() error   { f.mu.Lock(); defer f.mu.Unlock(); return f.err }
func (f *fakeSink) Name() string { return "Altavoces" }
func (f *fakeSink) Close() error { f.mu.Lock(); f.closed = true; f.mu.Unlock(); return nil }

func TestMonitor(t *testing.T) {
	var mu sync.Mutex
	var sinks []*fakeSink
	var opened []string
	mic := false
	m := newMonitor(MonitorSettings{}, func() bool { return mic })
	m.open = func(dev string, f capture.Format) (capture.Sink, error) {
		mu.Lock()
		defer mu.Unlock()
		opened = append(opened, dev)
		if dev == "out:roto" {
			return nil, errors.New("no such sound device")
		}
		s := &fakeSink{}
		sinks = append(sinks, s)
		return s, nil
	}
	f := capture.Format{Rate: 48000, Channels: 2}
	block := []float32{0.5, 0.5}
	feed := func(n int) {
		for range n {
			m.feed(block, f)
			time.Sleep(2 * time.Millisecond)
		}
	}
	feed(5)
	if len(opened) != 0 {
		t.Fatal("a monitor that is off opened a device")
	}
	m.apply(MonitorSettings{On: true})
	feed(20)
	st := m.status()
	if len(sinks) != 1 || st.Name != "Altavoces" || st.Muted {
		t.Fatalf("on: %d sinks, %+v", len(sinks), st)
	}
	sinks[0].mu.Lock()
	heard := len(sinks[0].got) > 0 && sinks[0].got[0] == 0.5
	sinks[0].mu.Unlock()
	if !heard {
		t.Fatal("the monitor got none of the air")
	}
	// With the microphone open it goes quiet; with KeepOnMic it does not.
	mic = true
	sinks[0].mu.Lock()
	sinks[0].got = nil
	sinks[0].mu.Unlock()
	feed(3)
	sinks[0].mu.Lock()
	quiet := len(sinks[0].got) > 0 && sinks[0].got[0] == 0
	sinks[0].mu.Unlock()
	if !quiet || !m.status().Muted {
		t.Fatal("the monitor sounded with the microphone open")
	}
	m.apply(MonitorSettings{On: true, KeepOnMic: true})
	if m.status().Muted {
		t.Fatal("KeepOnMic still muted")
	}
	mic = false
	// Another format (the input changed) opens the device again for it.
	m.feed(block, capture.Format{Rate: 44100, Channels: 1})
	time.Sleep(10 * time.Millisecond)
	m.feed(block, capture.Format{Rate: 44100, Channels: 1})
	if len(sinks) != 2 {
		t.Fatalf("%d sinks after a new format", len(sinks))
	}
	// A device that fails says why and is tried again later, not on every block.
	m.apply(MonitorSettings{On: true, Device: "out:roto"})
	feed(30)
	if st := m.status(); st.Error == "" || len(opened) != 3 {
		t.Fatalf("broken device: %+v, opened %v", st, opened)
	}
	// An unplugged device is let go.
	m.apply(MonitorSettings{On: true})
	feed(10)
	last := sinks[len(sinks)-1]
	last.mu.Lock()
	last.err = errors.New("the sound device was unplugged or disabled")
	last.mu.Unlock()
	feed(2)
	if st := m.status(); st.Error == "" || st.Name != "" {
		t.Fatalf("unplugged: %+v", st)
	}
	m.apply(MonitorSettings{})
	m.close()
}
