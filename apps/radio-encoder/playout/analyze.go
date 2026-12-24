package playout

import (
	"bufio"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"math"
	"os/exec"
	"strconv"
	"time"
)

const (
	// Rate and Channels are the PCM the player works in and gives the engine.
	Rate     = 48000
	Channels = 2
	// TargetLUFS is the loudness every track is brought to (what streaming services use).
	TargetLUFS = -16.0
	maxBoost   = 6.0
	maxCut     = -12.0
	// silenceDB is the level under which the start and end of a track count as silence.
	silenceDB = -45.0
	// fadeBelow: the next track comes in where this one fades this many dB under its own loudness.
	fadeBelow = 12.0
	// maxOverlap is the most two tracks sound together.
	maxOverlap = 12.0
)

// Analyze decodes a file and measures it. Of one of length seconds (0: not known) that could not be read to its end
// it gives an error, not the measure of a part.
func Analyze(ctx context.Context, ffmpeg, path string, length float64) (Analysis, error) {
	a, err := analyzeFile(ctx, ffmpeg, path, length)
	if err != nil {
		return Analysis{}, err
	}
	return a.result(), nil
}

func analyzeFile(ctx context.Context, ffmpeg, path string, length float64) (*analyzer, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, ffmpeg, decodeArgs(path, 0)...)
	hideWindow(cmd)
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	a := newAnalyzer()
	rerr := a.read(bufio.NewReaderSize(out, 64<<10))
	werr := cmd.Wait()
	if rerr != nil {
		return nil, rerr
	}
	if ctx.Err() != nil { // cut short: what was heard is not the file
		return nil, ctx.Err()
	}
	if werr != nil && (a.frames == 0 || float64(a.frames)/Rate < length*0.95) {
		return nil, werr
	}
	if a.frames == 0 {
		return nil, errors.New("no audio in the file")
	}
	return a, nil
}

// decodeArgs make FFmpeg decode a file to the player's PCM on its standard output, from start seconds.
func decodeArgs(path string, start float64) []string {
	args := []string{"-hide_banner", "-nostdin", "-loglevel", "error"}
	if start > 0 {
		args = append(args, "-ss", formatSeconds(start))
	}
	return append(args, "-protocol_whitelist", "file,pipe", "-i", path, "-vn", "-ac", "2", "-ar", "48000", "-f", "f32le", "pipe:1")
}

func formatSeconds(s float64) string {
	return strconv.FormatFloat(math.Round(s*1000)/1000, 'f', -1, 64)
}

// biquad is one filter stage (direct form I).
type biquad struct {
	b0, b1, b2, a1, a2 float64
	x1, x2, y1, y2     float64
}

func (f *biquad) step(x float64) float64 {
	y := f.b0*x + f.b1*f.x1 + f.b2*f.x2 - f.a1*f.y1 - f.a2*f.y2
	f.x2, f.x1, f.y2, f.y1 = f.x1, x, f.y1, y
	return y
}

// kWeight is BS.1770's K-weighting at 48 kHz: a high shelf then a high-pass.
func kWeight() [2]biquad {
	return [2]biquad{
		{b0: 1.53512485958697, b1: -2.69169618940638, b2: 1.19839281085285, a1: -1.69065929318241, a2: 0.73248077421585},
		{b0: 1.0, b1: -2.0, b2: 1.0, a1: -1.99004745483398, a2: 0.99007225036621},
	}
}

const step = Rate / 10 // 100 ms

// analyzer measures PCM as it arrives: loudness in 400 ms blocks every 100 ms (BS.1770), and the plain level of
// each 100 ms for the cue points.
type analyzer struct {
	k      [Channels][2]biquad
	frames int64
	peak   float64
	// per 100 ms step: K-weighted energy (summed over the channels) and plain mean square
	kSum, sum float64
	n         int
	kSteps    []float64
	levels    []float64 // dBFS of each step
	// the waveform: the highest sample of each waveStep frames
	wavePeak float32
	waveN    int
	peaks    []float32
}

func newAnalyzer() *analyzer {
	a := &analyzer{}
	for c := range Channels {
		a.k[c] = kWeight()
	}
	return a
}

func (a *analyzer) read(r io.Reader) error {
	buf := make([]byte, 8*1024*Channels)
	for {
		n, err := io.ReadFull(r, buf)
		n -= n % (4 * Channels)
		for i := 0; i < n; i += 4 * Channels {
			for c := range Channels {
				v := float64(clean(math.Float32frombits(binary.LittleEndian.Uint32(buf[i+4*c:]))))
				a.add(c, v)
			}
			a.frameDone()
		}
		if err == io.EOF || err == io.ErrUnexpectedEOF {
			return nil
		}
		if err != nil {
			return err
		}
	}
}

func (a *analyzer) add(c int, v float64) {
	if av := math.Abs(v); av > a.peak {
		a.peak = av
	}
	a.wavePeak = max(a.wavePeak, float32(math.Abs(v)))
	k := a.k[c][1].step(a.k[c][0].step(v))
	a.kSum += k * k
	a.sum += v * v
}

func (a *analyzer) frameDone() {
	a.frames++
	if a.waveN++; a.waveN == waveStep {
		a.peaks = append(a.peaks, a.wavePeak)
		a.wavePeak, a.waveN = 0, 0
	}
	a.n++
	if a.n == step {
		a.kSteps = append(a.kSteps, a.kSum/step)
		a.levels = append(a.levels, db(a.sum/float64(step*Channels)))
		a.kSum, a.sum, a.n = 0, 0, 0
	}
}

// db is the level of a mean square (a power), in dB.
func db(p float64) float64 {
	if p <= 1e-20 {
		return -200
	}
	return 10 * math.Log10(p)
}

// loudness is the gated integrated loudness, in LUFS.
func (a *analyzer) loudness() float64 {
	var blocks []float64
	for i := 0; i+4 <= len(a.kSteps); i++ {
		blocks = append(blocks, (a.kSteps[i]+a.kSteps[i+1]+a.kSteps[i+2]+a.kSteps[i+3])/4)
	}
	lufs := func(p float64) float64 { return -0.691 + db(p) }
	gate := func(min float64) float64 {
		s, n := 0.0, 0
		for _, b := range blocks {
			if lufs(b) > min {
				s += b
				n++
			}
		}
		if n == 0 {
			return -200
		}
		return lufs(s / float64(n))
	}
	abs := gate(-70)
	if abs <= -200 {
		return -200
	}
	return gate(abs - 10)
}

func (a *analyzer) result() Analysis {
	r := Analysis{Analyzed: true, LUFS: round1(a.loudness()), Peak: round1(20 * math.Log10(math.Max(a.peak, 1e-10)))}
	dur := float64(a.frames) / Rate
	first, last := -1, -1
	for i, l := range a.levels {
		if l > silenceDB {
			if first < 0 {
				first = i
			}
			last = i
		}
	}
	if first < 0 { // all silence: play it whole
		r.CueOut, r.Mix = dur, dur
		return r
	}
	r.CueIn = math.Min(float64(first)/10, 10)
	r.CueOut = math.Min(float64(last+1)/10, dur)
	// The next track comes in after the last loud moment: where the ending has faded fadeBelow dB under the track.
	r.Mix = r.CueOut
	if r.LUFS > -200 {
		limit := r.LUFS - fadeBelow
		for i := last; i >= first && float64(last+1-i)/10 <= maxOverlap; i-- {
			if a.levels[i] >= limit {
				r.Mix = math.Min(float64(i+1)/10, r.CueOut)
				break
			}
			r.Mix = math.Max(float64(i)/10, r.CueOut-maxOverlap)
		}
	}
	r.Gain = TargetLUFS - r.LUFS
	if r.LUFS <= -200 {
		r.Gain = 0
	}
	r.Gain = math.Max(maxCut, math.Min(maxBoost, r.Gain))
	r.Gain = math.Min(r.Gain, -1-r.Peak) // a boost never clips: the highest sample stays 1 dB under full scale
	r.Gain = round1(r.Gain)
	return r
}

func round1(v float64) float64 { return math.Round(v*10) / 10 }
