package booth

import (
	"errors"
	"sync"
	"time"

	"nodo/radioenc/capture"
)

// The monitor: the air on the booth's speakers or headphones, exactly what the outputs get. It is fed from the
// engine's input as it is read, so it is never more than a few tens of milliseconds behind. With the microphone
// open it goes quiet, unless told not to: speakers near a microphone howl.

// MonitorSettings are the monitor's, kept with the booth's settings.
type MonitorSettings struct {
	On     bool   `json:"on"`
	Device string `json:"device,omitempty"` // a playback device id; empty is the default one
	// KeepOnMic keeps it sounding with the microphone open (for headphones).
	KeepOnMic bool `json:"keepOnMic,omitempty"`
}

// MonitorStatus is the monitor as the page shows it.
type MonitorStatus struct {
	MonitorSettings
	Name  string `json:"name,omitempty"` // the device playing it
	Muted bool   `json:"muted"`          // quiet because the microphone is open
	Error string `json:"error,omitempty"`
}

const monitorRetry = 3 * time.Second

type monitor struct {
	open  func(string, capture.Format) (capture.Sink, error)
	micOn func() bool

	mu      sync.Mutex
	set     MonitorSettings
	sink    capture.Sink
	f       capture.Format
	opening bool
	retryAt time.Time
	err     string
}

func newMonitor(set MonitorSettings, micOn func() bool) *monitor {
	return &monitor{open: capture.OpenOutput, micOn: micOn, set: set}
}

// feed gives the monitor a block of the air. It never waits for the sound card: a device is opened on the side.
func (m *monitor) feed(b []float32, f capture.Format) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.set.On {
		return
	}
	if m.sink != nil && (m.f != f || m.sink.Err() != nil) {
		if err := m.sink.Err(); err != nil {
			m.err, m.retryAt = err.Error(), time.Now().Add(monitorRetry)
		}
		m.closeLocked()
	}
	if m.sink == nil {
		if !m.opening && time.Now().After(m.retryAt) {
			m.opening = true
			go m.start(m.set.Device, f)
		}
		return
	}
	if !m.set.KeepOnMic && m.micOn != nil && m.micOn() {
		m.sink.Write(make([]float32, len(b))) // quiet, but the device keeps its pace
		return
	}
	m.sink.Write(b)
}

func (m *monitor) start(device string, f capture.Format) {
	s, err := m.open(device, f)
	m.mu.Lock()
	defer m.mu.Unlock()
	m.opening = false
	if err != nil {
		m.err, m.retryAt = err.Error(), time.Now().Add(monitorRetry)
		return
	}
	if !m.set.On || m.set.Device != device || m.sink != nil { // changed while it opened
		go s.Close()
		return
	}
	m.sink, m.f, m.err = s, f, ""
}

// closeLocked lets the device go; m.mu is held.
func (m *monitor) closeLocked() {
	if m.sink != nil {
		go m.sink.Close()
		m.sink = nil
	}
}

// apply changes the settings: another device, or off, lets the open one go.
func (m *monitor) apply(s MonitorSettings) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !s.On || s.Device != m.set.Device {
		m.closeLocked()
		m.err, m.retryAt = "", time.Time{}
	}
	m.set = s
}

func (m *monitor) status() MonitorStatus {
	m.mu.Lock()
	defer m.mu.Unlock()
	st := MonitorStatus{MonitorSettings: m.set, Error: m.err}
	if m.sink != nil {
		st.Name = m.sink.Name()
		st.Muted = !m.set.KeepOnMic && m.micOn != nil && m.micOn()
	}
	return st
}

func (m *monitor) close() {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.sink != nil {
		_ = m.sink.Close()
		m.sink = nil
	}
}

// teeSource is the engine's input with the monitor listening to it.
type teeSource struct {
	capture.Source
	m *monitor
}

func (t teeSource) Read() ([]float32, error) {
	b, err := t.Source.Read()
	if err == nil {
		t.m.feed(b, t.Source.Format())
	}
	return b, err
}

// Monitor says how the monitor is.
func (b *Booth) Monitor() MonitorStatus { return b.mon.status() }

// SetMonitor changes the monitor and keeps it.
func (b *Booth) SetMonitor(s MonitorSettings) error {
	if s.Device == capture.DefaultOutput {
		s.Device = ""
	}
	if s.Device != "" && len(s.Device) < 5 {
		return errors.New("unknown playback device")
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	set := b.set
	set.Monitor = &s
	if err := b.save(set); err != nil {
		return err
	}
	b.set = set
	b.mon.apply(s)
	return nil
}
