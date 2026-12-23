package capture

import (
	"math"
	"sync"
)

// Floor is the lowest level a meter shows, in dBFS.
const Floor = -90.0

// Level is one channel's level since the last look, in dBFS.
type Level struct {
	Peak float64 `json:"peak"`
	RMS  float64 `json:"rms"`
}

// Meter measures the levels of the PCM that goes through it: the peak and the RMS of each channel, and whether
// a sample reached full scale (clip), since the last Take.
type Meter struct {
	mu   sync.Mutex
	peak []float32
	sum  []float64
	n    int
	clip bool
}

// Add measures a block of interleaved samples.
func (m *Meter) Add(s []float32, channels int) {
	if channels <= 0 {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.peak) != channels {
		m.peak, m.sum, m.n = make([]float32, channels), make([]float64, channels), 0
	}
	for i, v := range s {
		c := i % channels
		a := v
		if a < 0 {
			a = -a
		}
		if a > m.peak[c] {
			m.peak[c] = a
		}
		if a >= 0.999 {
			m.clip = true
		}
		m.sum[c] += float64(v) * float64(v)
	}
	m.n += len(s) / channels
}

// Take gives the levels since the last Take and starts again.
func (m *Meter) Take() ([]Level, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]Level, len(m.peak))
	for c := range m.peak {
		out[c].Peak = db(float64(m.peak[c]))
		if m.n > 0 {
			out[c].RMS = db(math.Sqrt(m.sum[c] / float64(m.n)))
		} else {
			out[c].RMS = Floor
		}
		m.peak[c], m.sum[c] = 0, 0
	}
	clip := m.clip
	m.n, m.clip = 0, false
	return out, clip
}

func db(v float64) float64 {
	if v <= 0 {
		return Floor
	}
	return max(Floor, math.Round(20*math.Log10(v)*10)/10)
}
