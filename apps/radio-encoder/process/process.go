// Package process keeps the air at an even loudness, whatever the input is: a leveller that rides the volume as an
// operator would (slowly, and not at all in the silences), and a limiter that keeps the peaks from distorting.
// Both work on interleaved float samples of any rate and channel count, in place.
package process

import (
	"errors"
	"math"
	"sync"
)

// Settings are what the operator chooses.
type Settings struct {
	Level  bool    `json:"level,omitempty"`  // ride the volume towards Target
	Target float64 `json:"target,omitempty"` // LUFS; 0 is DefaultTarget
	// NoLimit takes the limiter out: peaks over full scale are then cut.
	NoLimit bool `json:"noLimit,omitempty"`
}

const (
	// DefaultTarget is the loudness streaming services use.
	DefaultTarget = -16.0
	minTarget     = -24.0
	maxTarget     = -12.0
	// Ceiling is the highest peak the limiter lets through, in dBFS: the encoders add a little to it.
	Ceiling = -1.0

	maxBoost  = 12.0
	maxCut    = -20.0
	upRate    = 1.0  // dB per second the leveller raises a quiet passage
	downRate  = 4.0  // and lowers a loud one
	fastRate  = 15.0 // for something far too loud all of a sudden
	fastOver  = 6.0
	deadZone  = 1.0   // dB around the target it leaves alone
	gateAbs   = -50.0 // LUFS under which the input counts as silence
	gateRel   = 18.0  // or this far under what sounded lately: a pause, the end of a song
	gateFor   = 8.0   // seconds a quieter passage may last before it counts as the new level
	shortTime = 3.0   // seconds the leveller looks at
	quickTime = 0.4
	lookahead = 0.005 // seconds the limiter sees ahead: the delay it adds
	release   = 0.15

	// Quiet is the loudness shown for silence.
	Quiet = -70.0
)

// Check fills the defaults and says what is wrong.
func (s *Settings) Check() error {
	if s.Target == 0 {
		return nil
	}
	if math.IsNaN(s.Target) || s.Target < minTarget || s.Target > maxTarget {
		return errors.New("the loudness target goes from -24 to -12 LUFS")
	}
	return nil
}

func (s Settings) target() float64 {
	if s.Target == 0 {
		return DefaultTarget
	}
	return s.Target
}

// Status is what the processor is doing.
type Status struct {
	Gain    float64 `json:"gain"`    // dB the leveller adds now
	LUFS    float64 `json:"lufs"`    // loudness of the air over the last seconds; Quiet is silence
	Limited float64 `json:"limited"` // the most dB the limiter took off since the last look
}

// Processor works on one stream.
type Processor struct {
	mu   sync.Mutex
	set  Settings
	rate int
	ch   int

	k            [][2]biquad
	short, quick float64 // mean squares, K-weighted
	quiet        float64 // seconds below the relative gate
	gain         float64 // dB, where the leveller is
	applied      float64 // the linear gain at the end of the last block
	lim          *limiter
	most         float64 // the lowest limiter gain since the last Status
}

// New makes a processor.
func New(s Settings) *Processor { return &Processor{set: s, applied: 1, most: 1} }

// Set changes the settings while it works.
func (p *Processor) Set(s Settings) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.set = s
}

// Status says what it is doing.
func (p *Processor) Status() Status {
	p.mu.Lock()
	defer p.mu.Unlock()
	st := Status{Gain: round1(p.gain), LUFS: Quiet, Limited: round1(-20 * math.Log10(p.most))}
	if l := lufs(p.short); l+p.gain > Quiet && lufs(p.quick) > gateAbs {
		st.LUFS = round1(l + p.gain)
	}
	p.most = 1
	return st
}

// Process levels and limits a block in place; the limiter gives it a few milliseconds late.
func (p *Processor) Process(b []float32, rate, channels int) {
	if rate <= 0 || channels <= 0 || len(b) < channels {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if rate != p.rate || channels != p.ch {
		p.start(rate, channels)
	}
	for i, v := range b { // one broken sample would stay in the filters for good
		if v != v || v > math.MaxFloat32 || v < -math.MaxFloat32 {
			b[i] = 0
		}
	}
	frames := len(b) / channels
	// Small steps, so a long block is followed as closely as a short one.
	for at := 0; at < frames; {
		n := min(frames-at, max(rate/100, 1))
		p.level(b[at*channels:(at+n)*channels], n)
		at += n
	}
	if p.set.NoLimit {
		for i, v := range b {
			b[i] = max(-1, min(1, v))
		}
		return
	}
	p.most = math.Min(p.most, p.lim.run(b))
}

func (p *Processor) start(rate, channels int) {
	p.rate, p.ch = rate, channels
	p.k = make([][2]biquad, channels)
	for i := range p.k {
		p.k[i] = kWeight(float64(rate))
	}
	p.short, p.quick, p.quiet = 0, 0, 0
	p.lim = newLimiter(rate, channels)
}

func (p *Processor) level(b []float32, frames int) {
	sum := 0.0
	for i, v := range b {
		k := &p.k[i%p.ch]
		y := k[1].step(k[0].step(float64(v)))
		sum += y * y
	}
	power, dt := sum/float64(frames), float64(frames)/float64(p.rate)
	p.quick += (power - p.quick) * (1 - math.Exp(-dt/quickTime))
	now, lately, block := lufs(p.quick), lufs(p.short), lufs(power)
	open := block > gateAbs
	if open {
		if block < lately-gateRel {
			// Much quieter than what sounded: a pause, unless it goes on.
			p.quiet += dt
			open = p.quiet > gateFor
		} else {
			p.quiet = 0
		}
	}
	if open {
		if lately < gateAbs { // the first sound: start from it, not from the silence
			p.short = power
		}
		p.short += (power - p.short) * (1 - math.Exp(-dt/shortTime))
	}
	switch {
	case !p.set.Level:
		p.gain = toward(p.gain, 0, downRate*dt) // turned off: back to the input's own level, without a jump
	case open:
		want := math.Max(maxCut, math.Min(maxBoost, p.set.target()-lufs(p.short)))
		switch {
		case now+p.gain > p.set.target()+fastOver:
			want = math.Max(maxCut, math.Min(want, p.set.target()+fastOver/2-now))
			p.gain = toward(p.gain, want, fastRate*dt)
		case want < p.gain-deadZone:
			p.gain = toward(p.gain, want, downRate*dt)
		case want > p.gain+deadZone:
			p.gain = toward(p.gain, want, upRate*dt)
		}
	}
	to := math.Pow(10, p.gain/20)
	if to == 1 && p.applied == 1 {
		return
	}
	g, inc := p.applied, (to-p.applied)/float64(frames)
	for i := range frames {
		g += inc
		for c := range p.ch {
			b[i*p.ch+c] *= float32(g)
		}
	}
	p.applied = to
}

func toward(v, to, step float64) float64 {
	if v < to {
		return math.Min(to, v+step)
	}
	return math.Max(to, v-step)
}

func lufs(power float64) float64 {
	if power <= 1e-12 {
		return -120
	}
	return -0.691 + 10*math.Log10(power)
}

func round1(v float64) float64 { return math.Round(v*10)/10 + 0 } // + 0: never -0

// limiter holds the peaks of all the channels together under Ceiling. The gain a sample needs is known lookahead
// before it goes out, so the gain gets there smoothly: the lowest of the window, averaged over the window, which
// is never above what any sample in it needs.
type limiter struct {
	ch, n int
	delay []float32 // the last n frames
	at    int
	ceil  float64
	back  float64 // release per frame
	env   float64
	// the window's lowest gain: a queue of falling candidates
	min   []gainAt
	frame int64
	avg   []float64
	sum   float64
}

type gainAt struct {
	frame int64
	gain  float64
}

func newLimiter(rate, channels int) *limiter {
	n := max(int(float64(rate)*lookahead), 1)
	l := &limiter{ch: channels, n: n, delay: make([]float32, n*channels), ceil: math.Pow(10, Ceiling/20),
		back: 1 - math.Exp(-1/(release*float64(rate))), env: 1, avg: make([]float64, n), sum: float64(n)}
	for i := range l.avg {
		l.avg[i] = 1
	}
	return l
}

// run limits b in place and gives the lowest gain it used.
func (l *limiter) run(b []float32) float64 {
	lowest := 1.0
	for i := 0; i+l.ch <= len(b); i += l.ch {
		peak := 0.0
		for c := range l.ch {
			peak = math.Max(peak, math.Abs(float64(b[i+c])))
		}
		need := 1.0
		if peak > l.ceil {
			need = l.ceil / peak
		}
		for len(l.min) > 0 && l.min[len(l.min)-1].gain >= need {
			l.min = l.min[:len(l.min)-1]
		}
		l.min = append(l.min, gainAt{l.frame, need})
		if l.min[0].frame <= l.frame-int64(l.n) {
			l.min = l.min[1:]
		}
		l.frame++
		l.env = math.Min(l.min[0].gain, l.env+(1-l.env)*l.back)
		l.sum += l.env - l.avg[l.at]
		l.avg[l.at] = l.env
		next := l.at + 1
		if next == l.n {
			next = 0
			l.sum = 0 // again from the values: rounding never adds up
			for _, v := range l.avg {
				l.sum += v
			}
		}
		// This frame goes in; the oldest one, n-1 frames behind, goes out.
		copy(l.delay[l.at*l.ch:], b[i:i+l.ch])
		g := l.sum / float64(l.n)
		lowest = math.Min(lowest, g)
		for c := range l.ch {
			b[i+c] = float32(float64(l.delay[next*l.ch+c]) * g)
		}
		l.at = next
	}
	return lowest
}

// biquad is one filter stage (direct form I).
type biquad struct{ b0, b1, b2, a1, a2, x1, x2, y1, y2 float64 }

func (f *biquad) step(x float64) float64 {
	y := f.b0*x + f.b1*f.x1 + f.b2*f.x2 - f.a1*f.y1 - f.a2*f.y2
	if math.Abs(y) < 1e-30 { // silence never becomes denormal numbers, which are slow
		y = 0
	}
	f.x2, f.x1, f.y2, f.y1 = f.x1, x, f.y1, y
	return y
}

// kWeight is BS.1770's K-weighting (a high shelf, then a high-pass) at any sample rate.
func kWeight(rate float64) [2]biquad {
	const f1, gain, q1 = 1681.974450955533, 3.999843853973347, 0.7071752369554196
	k := math.Tan(math.Pi * f1 / rate)
	vh := math.Pow(10, gain/20)
	vb := math.Pow(vh, 0.4996667741545416)
	a0 := 1 + k/q1 + k*k
	shelf := biquad{b0: (vh + vb*k/q1 + k*k) / a0, b1: 2 * (k*k - vh) / a0, b2: (vh - vb*k/q1 + k*k) / a0,
		a1: 2 * (k*k - 1) / a0, a2: (1 - k/q1 + k*k) / a0}
	const f2, q2 = 38.13547087602444, 0.5003270373238773
	k = math.Tan(math.Pi * f2 / rate)
	a0 = 1 + k/q2 + k*k
	return [2]biquad{shelf, {b0: 1, b1: -2, b2: 1, a1: 2 * (k*k - 1) / a0, a2: (1 - k/q2 + k*k) / a0}}
}
