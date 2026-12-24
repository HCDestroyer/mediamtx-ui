package playout

import (
	"bufio"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"math"
	"os/exec"
	"sync"
	"time"
)

// Marks set by hand: where a track starts and ends on the air, where the next one comes in, and a volume change over
// the measured one. They win over what was measured, which stays, so taking them out goes back to it.

// Marks are a track's cue points as someone set them, in seconds of the file.
type Marks struct {
	In  float64 `json:"in"`
	Mix float64 `json:"mix"` // the next track comes in here, while this one fades until Out
	Out float64 `json:"out"`
	// Trim is added to the measured gain, in dB.
	Trim float64 `json:"trim,omitempty"`
}

const (
	minPlay  = 1.0  // the least of a track that plays, from its start to the next one
	maxFade  = 30.0 // the longest fade by hand
	maxTrim  = 12.0
	maxMark  = 24 * 3600.0
	maxClip  = 20.0 // seconds of a preview
	waveStep = Rate / 50
	maxWave  = 60000 // peaks sent at most: a longer file has coarser ones
	keptWave = 8
)

// check rounds the marks to milliseconds and says what is wrong with them.
func (m *Marks) check() error {
	for _, v := range []*float64{&m.In, &m.Mix, &m.Out} {
		*v = math.Round(*v*1000) / 1000
		if !(*v >= 0 && *v <= maxMark) {
			return errors.New("a mark is outside the track")
		}
	}
	m.Trim = round1(m.Trim)
	switch {
	case m.Mix < m.In+minPlay:
		return errors.New("the mix mark goes at least one second after the start")
	case m.Out < m.Mix:
		return errors.New("the end goes after the mix mark")
	case m.Out > m.Mix+maxFade:
		return errors.New("the fade from the mix mark to the end is 30 seconds at most")
	case !(math.Abs(m.Trim) <= maxTrim):
		return errors.New("the volume change goes from -12 to +12 dB")
	}
	return nil
}

// gainDB is what the track is played with: the measured gain and the change by hand, which never takes its highest
// sample over full scale.
func (t Track) gainDB() float64 {
	g := 0.0
	if t.Analyzed {
		g = t.Gain
	}
	if t.Marks == nil || t.Marks.Trim == 0 {
		return g
	}
	g += t.Marks.Trim
	if t.Analyzed && t.Marks.Trim > 0 {
		g = math.Min(g, -t.Peak)
	}
	return g
}

// SetMarks keeps a library track's marks (nil goes back to the measured ones). The queue takes them at once; the
// song on the air ends as it began.
func (p *Player) SetMarks(path string, m *Marks) (Track, error) {
	if m != nil {
		c := *m
		if err := c.check(); err != nil {
			return Track{}, err
		}
		m = &c
	}
	t, err := p.lib.setMarks(path, m)
	if err != nil {
		return Track{}, err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.next != nil && !p.next.sounding && p.nextIt.Track.Path == path {
		p.dropNextLocked() // decode it again from its new start
	}
	for i := range p.queue {
		if p.queue[i].Track.Path == path {
			p.queue[i].Track.Marks = m
		}
	}
	p.changed()
	return t, nil
}

func (l *Library) setMarks(path string, m *Marks) (Track, error) {
	l.mu.Lock()
	t, ok := l.tracks[path]
	if !ok {
		l.mu.Unlock()
		return Track{}, ErrNoTrack
	}
	t.Marks = m
	l.tracks[path] = t
	t.Category = categoryOf(path, l.folders)
	l.mu.Unlock()
	return t, l.save()
}

// Wave is a track's waveform: the highest sample of every Step seconds, 0 to 255.
type Wave struct {
	Track  Track   `json:"track"`
	Length float64 `json:"length"` // seconds, as decoded (a tag's length may be wrong)
	Step   float64 `json:"step"`
	Peaks  []byte  `json:"peaks"` // base64 in JSON
}

// waves keeps the last waveforms asked for.
type waves struct {
	mu   sync.Mutex // held while one is made: one file at a time
	kept []Wave
}

// Wave decodes a library track for its waveform, and measures it on the way if it was not.
func (p *Player) Wave(path string) (Wave, error) {
	p.waves.mu.Lock()
	defer p.waves.mu.Unlock()
	t, ok := p.lib.Track(path)
	if !ok {
		return Wave{}, ErrNoTrack
	}
	for _, w := range p.waves.kept {
		if w.Track.Path == path && w.Track.Size == t.Size && w.Track.Mod == t.Mod {
			w.Track = t
			return w, nil
		}
	}
	a, err := analyzeFile(p.ctx, p.ffmpeg, path, t.Duration) // whole, also when the page that asked goes away
	if err != nil {
		return Wave{}, err
	}
	if !t.Analyzed {
		t.Analysis = a.result()
		p.lib.setAnalysis(path, t.Analysis)
	}
	peaks, every := a.wave()
	w := Wave{Track: t, Length: float64(a.frames) / Rate, Step: every, Peaks: peaks}
	p.waves.kept = append(p.waves.kept, w)
	if len(p.waves.kept) > keptWave {
		p.waves.kept = p.waves.kept[1:]
	}
	return w, nil
}

// wave is the peaks as bytes, and the seconds each one covers.
func (a *analyzer) wave() ([]byte, float64) {
	peaks := a.peaks
	if a.waveN > 0 {
		peaks = append(peaks[:len(peaks):len(peaks)], a.wavePeak)
	}
	join := (len(peaks) + maxWave - 1) / maxWave
	join = max(join, 1)
	out := make([]byte, 0, len(peaks)/join+1)
	for i := 0; i < len(peaks); i += join {
		var v float32
		for _, x := range peaks[i:min(i+join, len(peaks))] {
			v = max(v, x)
		}
		out = append(out, byte(math.Round(float64(min(v, 1))*255)))
	}
	return out, float64(join*waveStep) / Rate
}

// Clip is a piece of a track to listen to before it goes on the air.
type Clip struct {
	From, Len float64
	Trim      float64
	// Mix and Out give it the fade it has on the air, when Out is not 0.
	Mix, Out float64
}

// Preview is a piece of a library track as a WAV, with the volume (and the fade) it has on the air.
func (p *Player) Preview(ctx context.Context, path string, c Clip) ([]byte, error) {
	t, ok := p.lib.Track(path)
	if !ok {
		return nil, ErrNoTrack
	}
	if !(c.From >= 0 && c.From <= maxMark && c.Len > 0 && c.Mix >= 0 && c.Out >= 0 && math.Abs(c.Trim) <= maxTrim) {
		return nil, errors.New("bad piece of the track")
	}
	frames := int(math.Min(c.Len, maxClip) * Rate)
	if c.Out > 0 {
		frames = min(frames, max(0, int((c.Out-c.From)*Rate)))
	}
	t.Marks = &Marks{Trim: c.Trim}
	gain := math.Pow(10, t.gainDB()/20)

	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel() // ends FFmpeg once the piece is read
	cmd := exec.CommandContext(ctx, p.ffmpeg, decodeArgs(path, c.From)...)
	hideWindow(cmd)
	pipe, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	raw := make([]byte, frames*Channels*4)
	n, err := io.ReadFull(bufio.NewReaderSize(pipe, 64<<10), raw)
	cancel()
	_ = cmd.Wait()
	if err != nil && err != io.EOF && err != io.ErrUnexpectedEOF {
		return nil, err
	}
	frames = n / (Channels * 4)
	pcm := make([]byte, 0, 44+frames*Channels*2)
	pcm = wavHeader(pcm, frames)
	fade := math.Max(c.Out-c.Mix, 0.05) // as the deck's fadeOut
	for i := range frames {
		g := gain
		if at := c.From + float64(i)/Rate; c.Out > 0 && at > c.Mix {
			g *= math.Max(0, 1-(at-c.Mix)/fade)
		}
		for ch := range Channels {
			v := float64(math.Float32frombits(binary.LittleEndian.Uint32(raw[(i*Channels+ch)*4:]))) * g
			pcm = binary.LittleEndian.AppendUint16(pcm, uint16(int16(math.Round(math.Max(-1, math.Min(1, v))*32767))))
		}
	}
	return pcm, nil
}

// wavHeader starts a 16-bit WAV of the player's rate and channels.
func wavHeader(b []byte, frames int) []byte {
	size := uint32(frames * Channels * 2)
	le := binary.LittleEndian
	b = append(b, "RIFF"...)
	b = le.AppendUint32(b, 36+size)
	b = append(b, "WAVEfmt "...)
	b = le.AppendUint32(b, 16)
	b = le.AppendUint16(b, 1) // PCM
	b = le.AppendUint16(b, Channels)
	b = le.AppendUint32(b, Rate)
	b = le.AppendUint32(b, Rate*Channels*2)
	b = le.AppendUint16(b, Channels*2)
	b = le.AppendUint16(b, 16)
	b = append(b, "data"...)
	return le.AppendUint32(b, size)
}
