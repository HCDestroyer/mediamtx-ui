package process

import (
	"math"
	"math/rand/v2"
	"testing"
)

const rate = 48000

// tone makes seconds of a stereo tone at dB, in one piece.
func tone(seconds, hz, dB float64) []float32 {
	n := int(seconds * rate)
	b, a := make([]float32, n*2), math.Pow(10, dB/20)
	for i := range n {
		v := float32(a * math.Sin(2*math.Pi*hz*float64(i)/rate))
		b[2*i], b[2*i+1] = v, v
	}
	return b
}

// run processes b in blocks of 10 ms, as a sound card gives them.
func run(p *Processor, b []float32) []float32 {
	for i := 0; i < len(b); i += 960 {
		p.Process(b[i:min(i+960, len(b))], rate, 2)
	}
	return b
}

func peakDB(b []float32) float64 {
	m := 0.0
	for _, v := range b {
		m = math.Max(m, math.Abs(float64(v)))
	}
	return 20 * math.Log10(m)
}

func last(b []float32, seconds float64) []float32 { return b[len(b)-int(seconds*rate)*2:] }

func TestKWeightMatchesTheStandard(t *testing.T) {
	k := kWeight(48000)
	want := [2]biquad{
		{b0: 1.53512485958697, b1: -2.69169618940638, b2: 1.19839281085285, a1: -1.69065929318241, a2: 0.73248077421585},
		{b0: 1, b1: -2, b2: 1, a1: -1.99004745483398, a2: 0.99007225036621},
	}
	for i := range k {
		for _, d := range []float64{k[i].b0 - want[i].b0, k[i].b1 - want[i].b1, k[i].b2 - want[i].b2, k[i].a1 - want[i].a1, k[i].a2 - want[i].a2} {
			if math.Abs(d) > 1e-6 {
				t.Errorf("stage %d: %+v, want %+v", i, k[i], want[i])
				break
			}
		}
	}
}

// A stereo 1 kHz tone at -16 dBFS (peak) is -16 LUFS; quieter and louder ones are brought there.
func TestLevelBringsTheLoudnessToTheTarget(t *testing.T) {
	for _, in := range []float64{-26, -16, -4} {
		p := New(Settings{Level: true})
		out := last(run(p, tone(20, 1000, in)), 1)
		if got := peakDB(out); math.Abs(got-DefaultTarget) > 1.6 {
			t.Errorf("a tone at %.0f comes out at %.1f, want about %.0f", in, got, DefaultTarget)
		}
		if st := p.Status(); math.Abs(st.LUFS-DefaultTarget) > 1.6 {
			t.Errorf("a tone at %.0f: status %+v", in, st)
		}
	}
	if got := peakDB(last(run(New(Settings{Level: true, Target: -20}), tone(20, 1000, -10)), 1)); math.Abs(got+20) > 1.6 {
		t.Errorf("target -20: %.1f", got)
	}
}

func TestLevelLeavesSilencesAlone(t *testing.T) {
	p := New(Settings{Level: true})
	run(p, tone(15, 1000, -24))
	before := p.Status().Gain
	run(p, tone(6, 1000, -75)) // the noise of an open console
	if got := p.Status().Gain; got != before {
		t.Errorf("a pause moved the gain from %.1f to %.1f", before, got)
	}
	run(p, tone(5, 1000, -44)) // a quiet ending
	if got := p.Status().Gain; got != before {
		t.Errorf("a quiet ending moved the gain from %.1f to %.1f", before, got)
	}
	if st := New(Settings{Level: true}).Status(); st.LUFS != Quiet || st.Gain != 0 {
		t.Errorf("nothing yet: %+v", st)
	}
	run(p, tone(30, 1000, -44)) // but one that goes on is the new level
	if got := p.Status().Gain; got <= before {
		t.Errorf("a long quiet passage stayed at %.1f", got)
	}
}

func TestLevelGetsOutOfTheWayOfALoudStart(t *testing.T) {
	p := New(Settings{Level: true})
	run(p, tone(20, 1000, -30))
	out := run(p, tone(3, 1000, -3))
	if m := peakDB(out); m > Ceiling+0.01 {
		t.Errorf("a loud start reached %.2f dBFS", m)
	}
	if m := peakDB(last(out, 0.5)); m > DefaultTarget+7 {
		t.Errorf("three seconds later it is still at %.1f", m)
	}
}

func TestLimiterNeverPassesTheCeiling(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	p := New(Settings{})
	b := make([]float32, rate*2*2)
	for i := range b {
		b[i] = float32(r.NormFloat64() * 0.5) // peaks well past full scale
	}
	b[1000], b[50001] = 8, -20
	for i := 0; i < len(b); { // blocks of any size
		n := min(2*(1+r.IntN(1500)), len(b)-i)
		p.Process(b[i:i+n], rate, 2)
		i += n
	}
	if m := peakDB(b); m > Ceiling+0.001 {
		t.Errorf("reached %.3f dBFS", m)
	}
	if st := p.Status(); st.Limited < 10 {
		t.Errorf("status %+v", st)
	}
	if st := p.Status(); st.Limited != 0 {
		t.Errorf("the second look still says %+v", st)
	}
}

// What stays under the ceiling goes out as it came, only a few milliseconds later.
func TestQuietSoundIsUntouched(t *testing.T) {
	in := tone(1, 440, -6)
	out := run(New(Settings{}), append([]float32(nil), in...))
	late := int(rate*lookahead) - 1
	for i := 0; i+2*late < len(in); i++ {
		if d := math.Abs(float64(out[i+2*late] - in[i])); d > 1e-6 {
			t.Fatalf("sample %d differs by %g", i, d)
		}
	}
	loud := run(New(Settings{NoLimit: true}), tone(0.1, 440, 6))
	if m := peakDB(loud); m != 0 {
		t.Errorf("without the limiter peaks are cut at full scale, got %.2f", m)
	}
}

func TestChangesWithoutAJump(t *testing.T) {
	p := New(Settings{Level: true})
	run(p, tone(20, 1000, -26))
	p.Set(Settings{})
	out := run(p, tone(5, 1000, -26))
	if m := peakDB(last(out, 0.5)); math.Abs(m+26) > 0.1 {
		t.Errorf("turned off, the tone stays at %.1f", m)
	}
	most := 0.0
	for i := 2; i < len(out); i++ {
		most = math.Max(most, math.Abs(float64(out[i]-out[i-2])))
	}
	if limit := math.Pow(10, -14.0/20) * 2 * math.Pi * 1000 / rate; most > limit {
		t.Errorf("a step of %.4f between samples", most)
	}
	p.Process(make([]float32, 441*6), 44100, 6) // another device: another rate and more channels
	p.Process(nil, 44100, 6)
}

func TestCheck(t *testing.T) {
	for v, ok := range map[float64]bool{0: true, -16: true, -24: true, -30: false, -5: false, math.NaN(): false} {
		s := Settings{Target: v}
		if err := s.Check(); (err == nil) != ok {
			t.Errorf("target %v: %v", v, err)
		}
	}
}

func BenchmarkProcess(b *testing.B) {
	p, block := New(Settings{Level: true}), tone(1, 1000, -3)
	for b.Loop() {
		run(p, block) // one second of audio
	}
}

func TestBrokenSamplesLeaveNoTrace(t *testing.T) {
	p := New(Settings{Level: true})
	b := tone(1, 440, -30)
	b[1000], b[1001], b[5000] = float32(math.NaN()), float32(math.Inf(1)), float32(math.Inf(-1))
	for _, v := range run(p, b) {
		if v != v || math.IsInf(float64(v), 0) {
			t.Fatal("it went out")
		}
	}
	run(p, tone(20, 440, -30))
	if g := p.Status().Gain; g < 3 {
		t.Fatalf("the leveller is stuck at %v dB", g)
	}
}
