package playout

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"io"
	"math"
	"os/exec"
	"sync"
	"time"
)

// The voice that says the time comes with the booth: 24 hours and 60 minutes ("Son las diez de la mañana", "con
// treinta minutos"), one after another in one Opus file, and where each one is. voice/build.sh makes them.

// TimePath is the path of the time said by the booth's own voice, where a file's would be.
const TimePath = "nodo:hora"

// timeGain brings the voice to the station's loudness, like a measured track's gain (TestTimeVoiceIsLevel).
const timeGain = 3.7

//go:embed hora/hora.opus
var hoursOpus []byte

//go:embed hora/hora.json
var hoursJSON []byte

// span is a piece of the voice's file: where it starts and how long it is, in seconds.
type span [2]float64

var hours = sync.OnceValue(func() map[string]span {
	m := map[string]span{}
	_ = json.Unmarshal(hoursJSON, &m) // checked by TestTimeVoice
	return m
})

// timeTrack is the voice saying the time at.
func timeTrack(at time.Time) Track {
	say := [2]span{hours()["h"+at.Format("15")], hours()["m"+at.Format("04")]}
	secs := say[0][1] + say[1][1]
	return Track{Path: TimePath, Title: "La hora (" + at.Format("15:04") + ")", Duration: secs, say: say,
		Analysis: Analysis{Analyzed: true, CueOut: secs, Mix: secs, Gain: timeGain}}
}

// timeCommand decodes the voice's file, which it gets from memory.
func timeCommand(ctx context.Context, ffmpeg string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, ffmpeg, decodeArgs("pipe:0", 0)...)
	cmd.Stdin = bytes.NewReader(hoursOpus)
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
func (p *Player) SayTime() { p.over(timeTrack(time.Now())) }

// over sounds a track over the music, like a key of the cart wall.
func (p *Player) over(t Track) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.ctx.Err() == nil {
		p.overLocked(t, cartPlay{page: -1, key: -1, duck: true, name: t.Name(), kind: KindTime})
	}
}
