package playout

import (
	"errors"
	"math"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	"nodo/radioenc/capture"
)

// The microphone: a recording device (the console's line, a USB microphone) mixed over the automation while it is
// open, with the music lowered under it. It keeps its own small buffer, at most a quarter of a second behind, so
// the voice stays in time with the music even when the two sound cards' clocks drift.

const (
	micKeep = Rate / 4  // frames the buffer holds at most
	micTrim = Rate / 10 // what it keeps when it trims
)

// MicSettings are the microphone's levels and how the announcer hears it, kept in mic.json.
type MicSettings struct {
	Gain float64 `json:"gain"` // dB added to the voice
	Duck float64 `json:"duck"` // dB of the music under it: 0 leaves it as it is
	// Listen plays the voice alone, straight, on ListenDevice (a playback device; empty is the default one).
	Listen       bool    `json:"listen"`
	ListenDevice string  `json:"listenDevice,omitempty"`
	ListenVolume float64 `json:"listenVolume"` // percent
}

const (
	micGainMin, micGainMax = -20, 30
	micDuckMin             = -40
	// micClip is the level that counts as too loud, and micClipShow how long the page says so.
	micClip     = 0.99
	micClipShow = 2 * time.Second
)

var defaultMic = MicSettings{Duck: -12, ListenVolume: 100}

func dbGain(db float64) float32 { return float32(math.Pow(10, db/20)) }

func (p *Player) micPath() string { return filepath.Join(filepath.Dir(p.statePath), "mic.json") }

func (p *Player) loadMic() {
	s := defaultMic
	loadJSON(p.micPath(), &s)
	if s.check() != nil {
		s = defaultMic
	}
	p.micSet.Store(&s)
}

func (s MicSettings) check() error {
	switch {
	case !(s.Gain >= micGainMin && s.Gain <= micGainMax):
		return errors.New("the microphone's level goes from -20 to +30 dB")
	case !(s.Duck >= micDuckMin && s.Duck <= 0):
		return errors.New("the music under the voice goes from -40 to 0 dB")
	case !(s.ListenVolume >= 0 && s.ListenVolume <= 100):
		return errors.New("the volume goes from 0 to 100")
	}
	return nil
}

// MicSettings are the levels now.
func (p *Player) MicSettings() MicSettings { return *p.micSet.Load() }

// SetMicSettings checks and keeps them; an open microphone takes them at once.
func (p *Player) SetMicSettings(s MicSettings) error {
	if err := s.check(); err != nil {
		return err
	}
	p.micTurn.Lock()
	defer p.micTurn.Unlock()
	if err := saveJSON(p.micPath(), s); err != nil {
		return err
	}
	p.micSet.Store(&s)
	return nil
}

// OnMicSound gives f the voice as it comes from the device, at its level (48 kHz stereo), and nil when it closes.
func (p *Player) OnMicSound(f func([]float32)) { p.micTap.Store(&f) }

func (p *Player) tapMic(b []float32) {
	if f := p.micTap.Load(); f != nil {
		(*f)(b)
	}
}

// MicStatus is the microphone as the page shows it.
type MicStatus struct {
	MicSettings
	On bool `json:"on"` // on the air
	// Test: it is open only for its owner, to set the level: nothing of it goes on the air.
	Test   bool    `json:"test,omitempty"`
	Muted  bool    `json:"muted,omitempty"`
	Clip   bool    `json:"clip,omitempty"`
	Device string  `json:"device"`
	Name   string  `json:"name,omitempty"`
	Error  string  `json:"error,omitempty"`
	Peak   float64 `json:"peak"` // dBFS of the last moment
}

// mic is an open microphone.
type mic struct {
	src    capture.Source
	device string
	tap    func([]float32)
	mu     sync.Mutex
	buf    []float32 // stereo at Rate
	peak   float32
	err    string
	// test is an open microphone that is not on the air, and muted one that is, silent for a moment. p.mu guards test.
	test   bool
	muted  atomic.Bool
	clipAt time.Time
	gain   float32 // of the last block, to change it without a click; 0 before the first
	set    *atomic.Pointer[MicSettings]
	// resampling state: the position between the last two source frames
	frac      float64
	last      [Channels]float32
	haveFirst bool
}

// ErrMicOff is what turning on a microphone without a device answers.
var ErrMicOff = errors.New("choose the microphone's input first")

// SetMic opens the microphone on device (a capture id) and puts it on the air, or closes it.
func (p *Player) SetMic(on bool, device string) error { return p.setMic(on, false, device) }

// TestMic opens the microphone without putting it on the air.
func (p *Player) TestMic(device string) error { return p.setMic(true, true, device) }

// MuteMic silences an open microphone, or gives it its voice back; the music stays down.
func (p *Player) MuteMic(muted bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.mic != nil {
		p.mic.muted.Store(muted)
	}
}

func (p *Player) setMic(on, test bool, device string) error {
	p.micTurn.Lock()
	defer p.micTurn.Unlock()
	p.mu.Lock()
	if device != "" {
		p.micDevice = device
	}
	changed := device != "" && p.mic != nil && p.mic.device != device
	device = p.micDevice
	old := p.mic
	if on && !test && old != nil && old.test && !changed { // it was being tried: now it is on the air, without a cut
		old.test = false
		old.mu.Lock()
		old.buf = nil
		old.mu.Unlock()
		p.logMicLocked()
		p.mu.Unlock()
		p.changed()
		return nil
	}
	p.mic = nil
	p.mu.Unlock()
	if old != nil {
		_ = old.src.Close()
	}
	defer p.changed()
	if !on {
		return nil
	}
	if device == "" {
		return ErrMicOff
	}
	src, err := p.openMic(device)
	if err != nil {
		p.mu.Lock()
		p.micErr = err.Error()
		p.mu.Unlock()
		return err
	}
	m := &mic{src: src, device: device, test: test, set: &p.micSet, tap: p.tapMic}
	p.mu.Lock()
	p.mic, p.micErr, p.micName = m, "", src.Name()
	if !test {
		p.logMicLocked()
	}
	p.mu.Unlock()
	p.wg.Add(1)
	go func() {
		defer p.wg.Done()
		stop := make(chan struct{})
		defer close(stop)
		go func() {
			select {
			case <-p.ctx.Done():
				_ = src.Close()
			case <-stop:
			}
		}()
		m.run()
		p.mu.Lock()
		if p.mic == m && m.err != "" { // the device went away: the music comes back up
			p.mic, p.micErr = nil, m.err
		}
		over := p.mic == nil
		p.mu.Unlock()
		if over {
			p.tapMic(nil)
		}
	}()
	return nil
}

// logMicLocked writes that the microphone went on the air.
func (p *Player) logMicLocked() {
	p.recordLocked(Played{Name: "Micrófono: " + p.micName, Path: p.micDevice, At: time.Now(), Kind: KindMic})
}

// Mic says how the microphone is.
func (p *Player) Mic() MicStatus {
	p.mu.Lock()
	defer p.mu.Unlock()
	st := MicStatus{MicSettings: p.MicSettings(), On: p.micOnLocked(), Test: p.mic != nil && p.mic.test, Device: p.micDevice, Name: p.micName, Error: p.micErr, Peak: -100}
	if p.mic != nil {
		p.mic.mu.Lock()
		st.Peak = math.Max(-100, 20*math.Log10(math.Max(float64(p.mic.peak), 1e-10)))
		p.mic.peak = 0
		st.Clip, st.Muted = time.Since(p.mic.clipAt) < micClipShow, p.mic.muted.Load()
		p.mic.mu.Unlock()
	}
	return st
}

// LogMic writes in the broadcast log a microphone that is not the player's own (a phone's).
func (p *Player) LogMic(name, from string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.recordLocked(Played{Name: "Micrófono: " + name, Path: from, At: time.Now(), Kind: KindMic})
}

func (p *Player) micOnLocked() bool { return p.mic != nil && !p.mic.test }

// MicOn says whether the microphone is on the air.
func (p *Player) MicOn() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.micOnLocked()
}

// mixMicLocked adds what the microphone has to out.
func (p *Player) mixMicLocked(out []float32, frames int) {
	if p.mic == nil {
		return
	}
	m := p.mic
	m.mu.Lock()
	n := min(frames, len(m.buf)/Channels)
	if !m.test && !m.muted.Load() {
		for i := range n * Channels {
			out[i] += m.buf[i]
		}
	}
	m.buf = m.buf[n*Channels:]
	m.mu.Unlock()
}

// level brings a block to the voice's gain, reached along the block when it changed, and gives its highest sample.
func (m *mic) level(b []float32) (peak float32) {
	want := float32(1)
	if m.set != nil {
		want = dbGain(m.set.Load().Gain)
	}
	if m.gain == 0 {
		m.gain = want
	}
	step := (want - m.gain) / float32(max(1, len(b)/Channels))
	for i := range b {
		if i%Channels == 0 {
			m.gain += step
		}
		b[i] *= m.gain
		peak = max(peak, b[i], -b[i])
	}
	m.gain = want
	return peak
}

// run reads the device until it closes, bringing its sound to the player's rate and channels.
func (m *mic) run() {
	f := m.src.Format()
	if f.Rate <= 0 || f.Channels <= 0 {
		m.err = "the microphone gives no sound format"
		return
	}
	step := float64(f.Rate) / Rate // source frames per output frame
	for {
		b, err := m.src.Read()
		if err != nil {
			if !errors.Is(err, capture.ErrClosed) {
				m.mu.Lock()
				m.err = err.Error()
				m.mu.Unlock()
			}
			return
		}
		frames := len(b) / f.Channels
		out := make([]float32, 0, int(float64(frames)/step+2)*Channels)
		frame := func(i int) [Channels]float32 {
			var v [Channels]float32
			if f.Channels == 1 {
				v[0], v[1] = b[i], b[i]
			} else {
				v[0], v[1] = b[i*f.Channels], b[i*f.Channels+1]
			}
			return v
		}
		for i := range frames {
			cur := frame(i)
			if !m.haveFirst {
				m.last, m.haveFirst = cur, true
				continue
			}
			// Output frames that fall between the last source frame and this one.
			for m.frac < 1 {
				for c := range Channels {
					v := m.last[c] + (cur[c]-m.last[c])*float32(m.frac)
					out = append(out, v)
				}
				m.frac += step
			}
			m.frac--
			m.last = cur
		}
		peak := m.level(out)
		m.mu.Lock()
		m.buf = append(m.buf, out...)
		if len(m.buf) > micKeep*Channels { // behind: drop the oldest, keep the voice close to live
			m.buf = append([]float32(nil), m.buf[len(m.buf)-micTrim*Channels:]...)
		}
		m.peak = max(m.peak, peak)
		if peak >= micClip {
			m.clipAt = time.Now()
		}
		m.mu.Unlock()
		if m.tap != nil && len(out) > 0 {
			if m.muted.Load() {
				out = make([]float32, len(out))
			}
			m.tap(out)
		}
	}
}
