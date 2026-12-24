package playout

import (
	"bytes"
	"context"
	"embed"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"math"
	"os/exec"
	"path/filepath"
	"slices"
	"sync"
	"time"
)

// The voices that say the time come with the booth, a man's and a woman's, each: 24 hours and 60 minutes ("Son las diez de la mañana", "con
// treinta minutos"), one after another in one Opus file, and where each one is. voice/README.md tells how they are made.

// TimePath is the path of the time said by the booth's own voice, where a file's would be.
const TimePath = "nodo:hora"

// The voices: their names are those of their files in hora/.
const (
	VoiceMan   = "hombre"
	VoiceWoman = "mujer"
)

//go:embed hora/*.opus hora/*.json
var hoursFiles embed.FS

// span is a piece of the voice's file: where it starts and how long it is, in seconds.
type span [2]float64

// hours is where each piece of each voice is, of the voices that came with the booth.
var hours = sync.OnceValue(func() map[string]map[string]span {
	m := map[string]map[string]span{}
	for _, v := range []string{VoiceMan, VoiceWoman} {
		if b, err := hoursFiles.ReadFile("hora/" + v + ".json"); err == nil {
			at := map[string]span{}
			_ = json.Unmarshal(b, &at) // checked by TestTimeVoice
			m[v] = at
		}
	}
	return m
})

// TimeVoice is which voice says the time.
type TimeVoice struct {
	Voice string `json:"voice"`
	// Voices are the ones there are; not kept.
	Voices []string `json:"voices,omitempty"`
}

func (p *Player) voicePath() string { return filepath.Join(filepath.Dir(p.statePath), "time.json") }

// TimeVoice is the voice chosen: the man's until then.
func (p *Player) TimeVoice() TimeVoice {
	v, _ := p.voice.Load().(string)
	return TimeVoice{Voice: knownVoice(v), Voices: slices.Sorted(maps.Keys(hours()))}
}

// SetTimeVoice checks and saves it. What is already sounding goes on as it is.
func (p *Player) SetTimeVoice(v TimeVoice) error {
	if _, ok := hours()[v.Voice]; !ok {
		return errors.New("the booth does not have that voice for the time")
	}
	if err := saveJSON(p.voicePath(), TimeVoice{Voice: v.Voice}); err != nil {
		return err
	}
	p.voice.Store(v.Voice)
	return nil
}

func knownVoice(v string) string {
	if _, ok := hours()[v]; ok {
		return v
	}
	return VoiceMan
}

// timeTrack is a voice saying the time at. The voices' files are at the station's loudness (TestTimeVoiceIsLevel).
func timeTrack(at time.Time, voice string) Track {
	voice = knownVoice(voice)
	places := hours()[voice]
	say := [2]span{places["h"+at.Format("15")], places["m"+at.Format("04")]}
	secs := say[0][1] + say[1][1]
	return Track{Path: TimePath, Title: "La hora (" + at.Format("15:04") + ")", Duration: secs, say: say, voice: voice,
		Analysis: Analysis{Analyzed: true, CueOut: secs, Mix: secs}}
}

// timeCommand decodes a voice's file, which it gets from memory.
func timeCommand(ctx context.Context, ffmpeg, voice string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, ffmpeg, decodeArgs("pipe:0", 0)...)
	b, _ := hoursFiles.ReadFile("hora/" + knownVoice(voice) + ".opus")
	cmd.Stdin = bytes.NewReader(b)
	return cmd
}

// sayReader leaves of the decoded voice only the two pieces that say the time.
func sayReader(r io.Reader, say [2]span) io.Reader {
	at := func(s float64) int64 { return int64(math.Round(s*Rate)) * Channels * 4 }
	h, m := say[0], say[1]
	return io.MultiReader(&skip{r, at(h[0])}, io.LimitReader(r, at(h[1])),
		&skip{r, at(m[0]) - at(h[0]) - at(h[1])}, io.LimitReader(r, at(m[1])))
}

// skip reads n bytes of r and gives none.
type skip struct {
	r io.Reader
	n int64
}

func (s *skip) Read([]byte) (int, error) {
	n := s.n
	s.n = 0
	if _, err := io.CopyN(io.Discard, s.r, n); err != nil {
		return 0, err
	}
	return 0, io.EOF
}

// SayTime says the time now over the music, which goes down meanwhile.
func (p *Player) SayTime() { p.over(timeTrack(time.Now(), p.TimeVoice().Voice)) }

// over sounds a track over the music, like a key of the cart wall.
func (p *Player) over(t Track) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.ctx.Err() == nil {
		p.overLocked(t, cartPlay{page: -1, key: -1, duck: true, name: t.Name(), kind: KindTime})
	}
}
