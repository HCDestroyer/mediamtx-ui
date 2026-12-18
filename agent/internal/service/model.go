// Package service runs transport-stream services: one or more inputs with automatic backup,
// a stabilizer that fixes the structure, and outputs. It is the agent's counterpart of an Astra stream.
package service

import (
	"fmt"
	"regexp"
	"strings"
	"time"

	"nodo/agent/internal/addr"
	"nodo/agent/internal/media"
	"nodo/agent/internal/slate"
	"nodo/agent/internal/stabilizer"
)

// Input is one source of a service. Address options: pnr (program number to follow), timeout is below.
type Input struct {
	URL string `json:"url"`
	// TimeoutSec is how long without data marks the input as down. Default: 5 for sockets and files, 10 otherwise.
	TimeoutSec int `json:"timeoutSec,omitempty"`
	// Map overrides how this input feeds the fixed output PIDs when its structure differs from what the profile's
	// selectors expect (an extra audio, other languages, unusual PIDs). Empty follows the profile.
	Map []stabilizer.MapRule `json:"map,omitempty"`
	// Live marks an event input (see Live). Nil is an ordinary input.
	Live *Live `json:"live,omitempty"`
}

// Live marks an event input: a "transmission signal" that bypasses the normal rules. As soon as it has flow (up,
// delivering a program that fits the output exactly, clean) and the flow has been there for TakeAfterSec, it takes
// the channel whatever its position in the list and whatever the backup mode ("active" or "manual"). It overrides
// every AUTOMATIC rule (priority order, failback delay, quality preference). Two things still win: an operator's
// manual choice, until "Soltar" releases it, and the window: outside From..To it is never taken by itself (an empty
// window is always armed).
//
// Leaving: when the window closes, or the flow drops, it stays on air HoldSec more seconds (default 5) before the
// normal order applies again, so a flaky link does not make the channel flap. A degraded stream leaves at once.
//
// A live input is always kept warm: it has to be detected the moment flow appears, so it is exempt from any future
// tepid/cold standby mode of the other backup inputs.
type Live struct {
	Enabled bool `json:"enabled"`
	// From and To bound the window (RFC 3339); empty means no limit on that side.
	From string `json:"from,omitempty"`
	To   string `json:"to,omitempty"`
	// TakeAfterSec is how long the flow must be present and clean before it takes the channel (0-30, default 2). It
	// is not the backup return delay.
	TakeAfterSec *int `json:"takeAfterSec,omitempty"`
	// HoldSec is how long it stays after the window closes or the flow drops (0-3600, default 5).
	HoldSec *int `json:"holdSec,omitempty"`
}

const (
	maxLiveHold     = 3600
	maxLiveTake     = 30
	defaultLiveTake = 2
	defaultLiveHold = 5
)

func (l *Live) takeAfter() time.Duration {
	if l == nil || l.TakeAfterSec == nil {
		return defaultLiveTake * time.Second
	}
	return time.Duration(*l.TakeAfterSec) * time.Second
}

func (l *Live) hold() time.Duration {
	if l == nil || l.HoldSec == nil {
		return defaultLiveHold * time.Second
	}
	return time.Duration(*l.HoldSec) * time.Second
}

// window returns the parsed bounds; a zero time is unbounded.
func (l *Live) window() (from, to time.Time, err error) {
	if l == nil {
		return
	}
	if l.From != "" {
		if from, err = time.Parse(time.RFC3339, l.From); err != nil {
			return from, to, fmt.Errorf("live.from must be an RFC 3339 date and time")
		}
	}
	if l.To != "" {
		if to, err = time.Parse(time.RFC3339, l.To); err != nil {
			return from, to, fmt.Errorf("live.to must be an RFC 3339 date and time")
		}
	}
	if !from.IsZero() && !to.IsZero() && !to.After(from) {
		return from, to, fmt.Errorf("live.to must be after live.from")
	}
	return
}

// Backup mode: "active" watches every input and switches on failure and back when the preferred one
// has been healthy for ReturnDelaySec; "manual" only switches on request.
type Backup struct {
	Mode           string `json:"mode"`
	ReturnDelaySec int    `json:"returnDelaySec,omitempty"`
}

// Output is a destination of the stabilized stream.
type Output struct {
	URL string `json:"url"`
}

// Service is the saved definition of a service.
type Service struct {
	ID      string             `json:"id"`
	Name    string             `json:"name"`
	Enabled bool               `json:"enabled"`
	Inputs  []Input            `json:"inputs"`
	Backup  Backup             `json:"backup"`
	Profile stabilizer.Profile `json:"profile"`
	Outputs []Output           `json:"outputs"`
	// Number is the channel number shown to people (101, 102…). Optional; when set it is unique, orders the lists and
	// goes into the playlist as tvg-chno. It never reaches the transport stream.
	Number int `json:"number,omitempty"`
	// NoPlay keeps the service out of HTTP play (/play/<id>), which is otherwise open to every service.
	NoPlay bool `json:"noPlay,omitempty"`
	// Descramble removes the DVB-CSA scrambling with control words from the configured card servers (softcam).
	Descramble bool `json:"descramble,omitempty"`
	// Cam picks the card server (its id in the softcam settings) that answers for this service; empty tries every
	// server in order.
	Cam string `json:"cam,omitempty"`
	// Passthrough forwards the stream as it arrives, without rebuilding its structure: no PID mapping, no regenerated
	// PAT/PMT, no continuity counters, no constant bitrate. Meant for a source that is already stable (another
	// stabilizer sits upstream). It costs a fraction of the CPU; switching between inputs is not seamless. The output
	// language of the audio (outLang) needs a rebuilt PMT, so it does not apply: the profile is ignored and a map rule
	// is refused.
	Passthrough bool `json:"passthrough,omitempty"`
	// BufferMs delays the stream by about that long and plays it back at the rate it arrives, so a source that stalls
	// for less than that (a flaky HLS, a reconnect) is not noticed by the outputs. 0 turns it off.
	BufferMs int `json:"bufferMs,omitempty"`
	// QualityFailover also treats an input that still delivers data but a broken stream (many continuity errors, no
	// clock, no video or audio) as failed, and moves to a backup that is clean. Off by default.
	QualityFailover bool `json:"qualityFailover,omitempty"`
	// Slate is the waiting screen played while every input is down. Nil follows the agent's default, which is off
	// unless the user turned it on.
	Slate *slate.Channel `json:"slate,omitempty"`
}

const (
	ModeActive = "active"
	ModeManual = "manual"

	MaxNumber          = 9999
	DefaultReturnDelay = 30
	maxInputs          = 8
	maxOutputs         = 8
)

var idPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,39}$`)

// Normalize fills the defaults.
func (s *Service) Normalize() {
	s.ID = strings.TrimSpace(s.ID)
	s.Name = strings.TrimSpace(s.Name)
	s.Cam = strings.TrimSpace(s.Cam)
	if s.Backup.Mode == "" {
		s.Backup.Mode = ModeActive
	}
	if s.Backup.ReturnDelaySec == 0 {
		s.Backup.ReturnDelaySec = DefaultReturnDelay
	}
	if s.Profile.Name == "" {
		s.Profile.Name = s.Name
	}
	// Empty lists are sent as [] and not null: the panel iterates them.
	if s.Inputs == nil {
		s.Inputs = []Input{}
	}
	if s.Outputs == nil {
		s.Outputs = []Output{}
	}
}

// InputTimeout is the time without data after which an input counts as down.
func (in Input) InputTimeout(a addr.Address) time.Duration {
	if in.TimeoutSec > 0 {
		return time.Duration(in.TimeoutSec) * time.Second
	}
	switch a.Scheme {
	case "card":
		return time.Second // it never brings data: the waiting screen should come at once
	case "udp", "rtp", "file":
		return 5 * time.Second
	case "dvb":
		return 15 * time.Second // the card may have to tune first
	}
	return 10 * time.Second
}

// Validate checks that the definition can run. It builds every input and output, so an unsupported
// address or a bad option is reported here rather than when the service starts.
func (s Service) Validate(cfg media.Config) error {
	if !idPattern.MatchString(s.ID) {
		return fmt.Errorf("id must be 1-40 characters: lowercase letters, digits, - and _")
	}
	if s.Name == "" {
		return fmt.Errorf("name is required")
	}
	if s.Cam != "" && !idPattern.MatchString(s.Cam) {
		return fmt.Errorf("the card server id is not valid")
	}
	if s.Number < 0 || s.Number > MaxNumber {
		return fmt.Errorf("the channel number must be between 1 and %d", MaxNumber)
	}
	if len(s.Inputs) == 0 || len(s.Inputs) > maxInputs {
		return fmt.Errorf("a service needs between 1 and %d inputs", maxInputs)
	}
	// Zero outputs is valid: the service can be watched through HTTP play only.
	if len(s.Outputs) > maxOutputs {
		return fmt.Errorf("a service can have at most %d outputs", maxOutputs)
	}
	for i, in := range s.Inputs {
		a, err := addr.Parse(in.URL)
		if err != nil {
			return fmt.Errorf("input %d: %w", i+1, err)
		}
		if _, err := media.NewInput(a, cfg); err != nil {
			return fmt.Errorf("input %d: %w", i+1, err)
		}
		if _, err := a.Int("pnr", 0); err != nil {
			return fmt.Errorf("input %d: %w", i+1, err)
		}
		if in.TimeoutSec < 0 {
			return fmt.Errorf("input %d: timeoutSec cannot be negative", i+1)
		}
		if len(in.Map) > 0 {
			if s.Passthrough {
				return fmt.Errorf("input %d: a PID map cannot be used in a passthrough service", i+1)
			}
			if err := stabilizer.ValidateRules(in.Map, s.Profile); err != nil {
				return fmt.Errorf("input %d: %w", i+1, err)
			}
		}
		if in.Live != nil {
			if _, _, err := in.Live.window(); err != nil {
				return fmt.Errorf("input %d: %w", i+1, err)
			}
			if h := in.Live.HoldSec; h != nil && (*h < 0 || *h > maxLiveHold) {
				return fmt.Errorf("input %d: live.holdSec must be between 0 and %d", i+1, maxLiveHold)
			}
			if a := in.Live.TakeAfterSec; a != nil && (*a < 0 || *a > maxLiveTake) {
				return fmt.Errorf("input %d: live.takeAfterSec must be between 0 and %d", i+1, maxLiveTake)
			}
		}
	}
	for i, out := range s.Outputs {
		a, err := addr.Parse(out.URL)
		if err != nil {
			return fmt.Errorf("output %d: %w", i+1, err)
		}
		if _, err := media.NewOutput(a, cfg); err != nil {
			return fmt.Errorf("output %d: %w", i+1, err)
		}
	}
	if err := s.Slate.Validate(); err != nil {
		return err
	}
	if s.builtFromCard() && (s.Slate == nil || s.Slate.Mode != "on") {
		return fmt.Errorf("a channel built from a card (card://) needs its own waiting screen (slate mode \"on\")")
	}
	if s.BufferMs != 0 && (time.Duration(s.BufferMs)*time.Millisecond < minBuffer || time.Duration(s.BufferMs)*time.Millisecond > maxBuffer) {
		return fmt.Errorf("bufferMs must be 0 (off) or between %d and %d", minBuffer.Milliseconds(), maxBuffer.Milliseconds())
	}
	switch s.Backup.Mode {
	case ModeActive, ModeManual:
	default:
		return fmt.Errorf("backup mode must be %q or %q", ModeActive, ModeManual)
	}
	if s.Backup.ReturnDelaySec < 0 {
		return fmt.Errorf("returnDelaySec cannot be negative")
	}
	if !s.Passthrough {
		if err := s.Profile.Validate(); err != nil {
			return fmt.Errorf("profile: %w", err)
		}
	}
	return nil
}

// builtFromCard reports a channel the operator builds from its waiting screen: an input card:// carries no signal.
func (s Service) builtFromCard() bool {
	for _, in := range s.Inputs {
		if a, err := addr.Parse(in.URL); err == nil && a.Scheme == "card" {
			return true
		}
	}
	return false
}
