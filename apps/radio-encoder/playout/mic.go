package playout

import (
	"errors"
	"math"
	"sync"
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

// MicStatus is the microphone as the page shows it.
type MicStatus struct {
	On     bool    `json:"on"`
	Device string  `json:"device"`
	Name   string  `json:"name,omitempty"`
	Error  string  `json:"error,omitempty"`
	Peak   float64 `json:"peak"` // dBFS of the last moment
}

// mic is an open microphone.
type mic struct {
	src  capture.Source
	mu   sync.Mutex
	buf  []float32 // stereo at Rate
	peak float32
	err  string
	// resampling state: the position between the last two source frames
	frac      float64
	last      [Channels]float32
	haveFirst bool
}

// ErrMicOff is what turning on a microphone without a device answers.
var ErrMicOff = errors.New("choose the microphone's input first")

// SetMic opens the microphone on device (a capture id) or closes it.
func (p *Player) SetMic(on bool, device string) error {
	p.micTurn.Lock()
	defer p.micTurn.Unlock()
	p.mu.Lock()
	if device != "" {
		p.micDevice = device
	}
	device = p.micDevice
	old := p.mic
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
	m := &mic{src: src}
	p.mu.Lock()
	p.mic, p.micErr, p.micName = m, "", src.Name()
	p.recordLocked(Played{Name: "Micrófono: " + src.Name(), Path: device, At: time.Now(), Kind: KindMic})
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
		p.mu.Unlock()
	}()
	return nil
}

// Mic says how the microphone is.
func (p *Player) Mic() MicStatus {
	p.mu.Lock()
	defer p.mu.Unlock()
	st := MicStatus{On: p.mic != nil, Device: p.micDevice, Name: p.micName, Error: p.micErr, Peak: -100}
	if p.mic != nil {
		p.mic.mu.Lock()
		st.Peak = math.Max(-100, 20*math.Log10(math.Max(float64(p.mic.peak), 1e-10)))
		p.mic.peak = 0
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

func (p *Player) micOnLocked() bool { return p.mic != nil }

// MicOn says whether the microphone is open.
func (p *Player) MicOn() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.mic != nil
}

// mixMicLocked adds what the microphone has to out.
func (p *Player) mixMicLocked(out []float32, frames int) {
	if p.mic == nil {
		return
	}
	m := p.mic
	m.mu.Lock()
	n := min(frames, len(m.buf)/Channels)
	for i := range n * Channels {
		out[i] += m.buf[i]
	}
	m.buf = m.buf[n*Channels:]
	m.mu.Unlock()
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
		var peak float32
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
					if a := float32(math.Abs(float64(v))); a > peak {
						peak = a
					}
				}
				m.frac += step
			}
			m.frac--
			m.last = cur
		}
		m.mu.Lock()
		m.buf = append(m.buf, out...)
		if len(m.buf) > micKeep*Channels { // behind: drop the oldest, keep the voice close to live
			m.buf = append([]float32(nil), m.buf[len(m.buf)-micTrim*Channels:]...)
		}
		m.peak = max(m.peak, peak)
		m.mu.Unlock()
	}
}
