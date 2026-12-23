package capture

import (
	"math"
	"sync"
	"time"
)

// Tone is a test source: a sine wave at -12 dBFS, paced by the clock like a sound card.
type Tone struct {
	hz     float64
	f      Format
	start  time.Time
	sent   int64 // frames given so far
	phase  float64
	buf    []float32
	once   sync.Once
	closed chan struct{}
}

// NewTone makes a tone source.
func NewTone(hz float64, rate, channels int) *Tone {
	return &Tone{hz: hz, f: Format{Rate: rate, Channels: channels}, closed: make(chan struct{})}
}

func (t *Tone) Format() Format { return t.f }
func (t *Tone) Name() string   { return "Tono de prueba" }

func (t *Tone) Close() error {
	t.once.Do(func() { close(t.closed) })
	return nil
}

// Read gives the frames due by now, waiting until there are at least 10 ms of them.
func (t *Tone) Read() ([]float32, error) {
	if t.start.IsZero() {
		t.start = time.Now()
	}
	block := int64(t.f.Rate / 100)
	for {
		due := int64(time.Since(t.start).Seconds() * float64(t.f.Rate))
		if n := due - t.sent; n >= block {
			return t.fill(int(min(n, block*10))), nil
		}
		wait := time.Duration(float64(t.sent+block-due) / float64(t.f.Rate) * float64(time.Second))
		select {
		case <-t.closed:
			return nil, ErrClosed
		case <-time.After(wait):
		}
	}
}

func (t *Tone) fill(frames int) []float32 {
	t.buf = make([]float32, frames*t.f.Channels) // a new block each time, like a sound card's: it may be shared
	step := 2 * math.Pi * t.hz / float64(t.f.Rate)
	for i := range frames {
		v := float32(0.25 * math.Sin(t.phase))
		t.phase += step
		for c := range t.f.Channels {
			t.buf[i*t.f.Channels+c] = v
		}
	}
	t.phase = math.Mod(t.phase, 2*math.Pi)
	t.sent += int64(frames)
	return t.buf
}
