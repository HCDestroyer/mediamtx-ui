package booth

import (
	"encoding/binary"
	"errors"
	"io"
	"math"
	"net/http"
	"sync"
	"time"

	"nodo/radioenc/capture"
)

// The voice of a phone on the air: the page takes its microphone and sends it in small pieces, and the booth puts it
// over whatever its input is (the automation, or the console's line), which goes down meanwhile. A network does not
// bring the pieces as evenly as a sound card, so the voice waits a moment before it starts and keeps that cushion.

const (
	voiceRate    = 48000 // mono, 16 bits
	voiceCushion = voiceRate / 5
	voiceKeep    = voiceRate // at most; past it, back to the cushion, to stay close to live
	voiceQuiet   = 3 * time.Second
	voiceDuck    = 0.25 // -12 dB, as the booth's own microphone
	voiceDown    = 0.3  // seconds the rest takes to go down, and to come back
	voiceUp      = 0.8
	voiceMax     = 2 * voiceRate // bytes of one piece: a second
)

// ErrVoiceTaken refuses a second phone.
var ErrVoiceTaken = errors.New("another phone is on the air")

// ErrVoiceOver answers a piece of a voice that ended.
var ErrVoiceOver = errors.New("the voice is off")

// VoiceStatus is who speaks from a phone.
type VoiceStatus struct {
	On   bool    `json:"on"`
	Who  string  `json:"who,omitempty"`
	Mine bool    `json:"mine,omitempty"` // the one who asks
	Peak float64 `json:"peak"`           // dBFS of the last moment
}

type voice struct {
	micOn func() bool // the booth's own microphone, which already lowered the music

	mu        sync.Mutex
	session   string
	phone     string // its id; "" in the cloud booth
	who       string
	buf       []float32
	ready     bool // the cushion is full
	heard     time.Time
	peak      float32
	gain      float32 // of what is under the voice
	last, now float32 // resampling: the sample before and the one after the position
	frac      float64
}

func newVoice(micOn func() bool) *voice { return &voice{micOn: micOn, gain: 1} }

// begin opens the voice for a phone and gives its session. The same phone may begin again, after losing the network.
func (v *voice) begin(phone, who string) (string, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.expireLocked()
	if v.session != "" && (phone == "" || phone != v.phone) {
		return "", ErrVoiceTaken
	}
	v.session, v.phone, v.who, v.heard = randomHex(16), phone, who, time.Now()
	v.buf, v.ready, v.peak, v.frac, v.last, v.now = nil, false, 0, 0, 0, 0
	return v.session, nil
}

func (v *voice) endLocked() { v.session, v.phone, v.who, v.buf, v.ready = "", "", "", nil, false }

// expireLocked ends a voice whose phone went away.
func (v *voice) expireLocked() {
	if v.session != "" && time.Since(v.heard) > voiceQuiet {
		v.endLocked()
	}
}

func (v *voice) end(session string) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if session != "" && session == v.session {
		v.endLocked()
	}
}

// endOf ends the voice of a phone that is no longer welcome.
func (v *voice) endOf(phone string) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.session != "" && v.phone == phone {
		v.endLocked()
	}
}

func (v *voice) on() bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.expireLocked()
	return v.session != ""
}

// status says who speaks, and which phone it is. The level is the highest since the last look.
func (v *voice) status() (VoiceStatus, string) {
	st, phone := v.peek()
	v.mu.Lock()
	defer v.mu.Unlock()
	v.peak = 0
	return st, phone
}

// peek is status without taking the level.
func (v *voice) peek() (VoiceStatus, string) {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.expireLocked()
	st := VoiceStatus{On: v.session != "", Who: v.who, Peak: -100}
	if v.peak > 0 {
		st.Peak = math.Max(-100, 20*math.Log10(float64(v.peak)))
	}
	return st, v.phone
}

// give takes a piece: little-endian 16-bit samples.
func (v *voice) give(session string, pcm []byte) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.expireLocked()
	if session == "" || session != v.session {
		return ErrVoiceOver
	}
	v.heard = time.Now()
	for i := 0; i+1 < len(pcm); i += 2 {
		s := float32(int16(binary.LittleEndian.Uint16(pcm[i:]))) / 32768
		v.buf = append(v.buf, s)
		v.peak = max(v.peak, s, -s)
	}
	if len(v.buf) > voiceKeep {
		v.buf = append([]float32(nil), v.buf[len(v.buf)-voiceCushion:]...)
	}
	return nil
}

// mix puts the voice over a block, in place.
func (v *voice) mix(b []float32, f capture.Format) {
	under := float32(1)
	own := v.micOn != nil && v.micOn()
	v.mu.Lock()
	defer v.mu.Unlock()
	v.expireLocked()
	if v.session != "" && !own {
		under = voiceDuck
	}
	step := float32((1 - voiceDuck) / (voiceUp * float64(f.Rate)))
	if under < v.gain {
		step = float32((1 - voiceDuck) / (voiceDown * float64(f.Rate)))
	}
	if !v.ready && len(v.buf) >= voiceCushion {
		v.ready = true
	}
	ratio := voiceRate / float64(f.Rate)
	at := 0
	for i := 0; i+f.Channels <= len(b); i += f.Channels {
		if v.gain > under {
			v.gain = max(under, v.gain-step)
		} else if v.gain < under {
			v.gain = min(under, v.gain+step)
		}
		var s float32
		if v.ready {
			for v.frac >= 1 {
				if at >= len(v.buf) { // the network fell behind: fill the cushion again
					v.ready = false
					break
				}
				v.last, v.now = v.now, v.buf[at]
				at++
				v.frac--
			}
			if v.ready {
				s = v.last + (v.now-v.last)*float32(v.frac)
				v.frac += ratio
			}
		}
		for c := range f.Channels {
			b[i+c] = b[i+c]*v.gain + s
		}
	}
	v.buf = v.buf[at:]
}

// idle says that mix would leave a block as it is.
func (v *voice) idle() bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.expireLocked()
	return v.session == "" && v.gain == 1
}

// voiceOver is an input with the phones' voice over it.
type voiceOver struct {
	capture.Source
	v   *voice
	out []float32
}

func (s *voiceOver) Read() ([]float32, error) {
	b, err := s.Source.Read()
	if err != nil || s.v.idle() {
		return b, err
	}
	s.out = append(s.out[:0], b...) // the block belongs to the source
	s.v.mix(s.out, s.Source.Format())
	return s.out, nil
}

// voiceAPI answers a phone that speaks; false for any other path.
func (s *Server) voiceAPI(w http.ResponseWriter, r *http.Request) bool {
	v, phone, who := s.b.voice, "", "Cabina en la nube"
	if p := phoneIn(r.Context()); p != nil {
		phone, who = p.ID, p.Name
	}
	if !s.cloud && phone == "" && r.URL.Path != "/api/talk/audio" && r.Method != http.MethodGet {
		return false // the computer's window has its own microphone
	}
	switch r.Method + " " + r.URL.Path {
	case "GET /api/talk":
		st, of := v.status()
		st.Mine = st.On && phone != "" && of == phone
		writeJSON(w, st)
	case "POST /api/talk":
		session, err := v.begin(phone, who)
		if err != nil {
			http.Error(w, err.Error(), http.StatusConflict)
			return true
		}
		if p := s.b.player.Load(); p != nil {
			p.LogMic(who, "phone")
		}
		writeJSON(w, map[string]any{"session": session, "rate": voiceRate})
	case "DELETE /api/talk":
		var q struct{ Session string }
		if !readJSON(w, r, &q) {
			return true
		}
		v.end(q.Session)
		writeJSON(w, map[string]bool{"ok": true})
	case "POST /api/talk/audio":
		pcm, err := io.ReadAll(http.MaxBytesReader(w, r.Body, voiceMax))
		if err != nil {
			http.Error(w, "bad request", http.StatusBadRequest)
			return true
		}
		if err := v.give(r.Header.Get("X-Talk"), pcm); err != nil {
			http.Error(w, err.Error(), http.StatusGone)
			return true
		}
		w.WriteHeader(http.StatusNoContent)
	default:
		return false
	}
	return true
}
