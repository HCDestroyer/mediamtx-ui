// Package stabilizer rewrites a transport stream so its structure never changes:
// fixed PIDs and service number, regenerated PAT/PMT/SDT and its own continuity
// counters, whatever the source does.
package stabilizer

import (
	"fmt"
	"strings"

	"nodo/agent/internal/ts"
)

// Selector chooses which input stream feeds an output PID. It names a role
// (kind, language, codec) instead of a PID number, so it keeps working when the
// source renumbers its streams or reorders its languages.
type Selector struct {
	Kind  ts.Kind `json:"kind"`
	Lang  string  `json:"lang,omitempty"`
	Codec string  `json:"codec,omitempty"`
	// Index picks the Nth match (0 = first) among streams that satisfy the selector.
	Index int `json:"index,omitempty"`
	// FallbackAny allows taking the first stream of the same kind when none matches the language or codec.
	FallbackAny bool `json:"fallbackAny,omitempty"`
}

// OutStream is one PID of the output.
type OutStream struct {
	PID uint16 `json:"pid"`
	Selector
	// OutLang is the language the output PMT announces for this PID, whatever the source says: a 3-letter ISO 639-2
	// code, LangNone to announce none, or empty to follow the source (and, when the source names none, the
	// selector's Lang). A map rule of the active input can override it (MapRule.OutLang).
	OutLang string `json:"outLang,omitempty"`
}

// LangNone, as an output language, removes the language from the output PMT.
const LangNone = "none"

// validOutLang reports whether s can be used as an output language.
func validOutLang(s string) bool { return s == "" || s == LangNone || ts.ValidLanguage(s) }

// Profile is the fixed structure of the output.
type Profile struct {
	ServiceID uint16 `json:"serviceId"`
	PMTPID    uint16 `json:"pmtPid"`
	Name      string `json:"name,omitempty"`
	Provider  string `json:"provider,omitempty"`
	// LCN, when set, makes the stream carry a NIT (on PID 16, named in the PAT) that gives the service this logical
	// channel number, so television sets that scan the cable (through a modulator) or the multicast order the
	// channels by themselves. 0 sends no NIT.
	LCN uint16 `json:"lcn,omitempty"`
	// NetworkName is the network the NIT names; empty uses the provider, or "Nodo".
	NetworkName string `json:"networkName,omitempty"`
	// PCRPID is the output PID that carries the clock; 0 uses the first video PID, or the first stream.
	PCRPID uint16 `json:"pcrPid,omitempty"`
	// KeepPCRPID leaves the clock on the PID the source carries it on. By default a source that keeps it off the
	// video (on the audio, or on a PID of its own) gets it moved to the first video PID.
	KeepPCRPID bool `json:"keepPcrPid,omitempty"`
	// KeepRandomAccess leaves the keyframes as the source marks them. By default, when the source does not set the
	// random_access_indicator, it is set on the packet that starts each keyframe.
	KeepRandomAccess bool `json:"keepRandomAccess,omitempty"`
	// H264Level, when set (for example 40 for level 4.0), lowers the level an H.264 video declares in its sequence
	// parameter sets to this value when it declares more. Some hardware decoders refuse 1080p above level 4.0 or
	// 4.1 although the stream fits it; the pictures are not touched. Use it only when the stream really keeps
	// within the lower level (a 1080p30 picture rate fits 4.0).
	H264Level int         `json:"h264Level,omitempty"`
	Streams   []OutStream `json:"streams"`
	// CBRKbps pads with null packets up to a constant bitrate; 0 leaves the rate as it comes.
	CBRKbps int `json:"cbrKbps,omitempty"`
	// CBRAuto lets the service measure the stream and assign the constant bitrate by itself (CBRKbps must be 0).
	// The stabilizer only pads to the rate it is given; the service updates it with SetCBR.
	CBRAuto bool `json:"cbrAuto,omitempty"`
	// PaceByTimestamps (with a constant rate) schedules each picture a fixed time before it is decoded and each audio
	// frame a fixed time before it is played, interleaved by those times, instead of keeping the timing of the
	// source's clock. For sources whose clock drifts against their pictures or whose audio runs far behind the video
	// (some live HLS packagers): set-top boxes cope, some television sets stutter.
	PaceByTimestamps bool `json:"paceByTimestamps,omitempty"`
	// HideCaptions turns the closed captions (and AFD/bar data) an H.264 video carries in its SEI into data decoders
	// skip, without re-encoding. Some television sets glitch on the captions of some sources, even with them off.
	HideCaptions bool `json:"hideCaptions,omitempty"`
}

// Validate checks that the profile can be used.
func (p Profile) Validate() error {
	if p.ServiceID == 0 {
		return fmt.Errorf("serviceId is required")
	}
	if p.PMTPID < 0x20 || p.PMTPID > 0x1FFE {
		return fmt.Errorf("pmtPid must be between 32 and 8190")
	}
	if len(p.Streams) == 0 {
		return fmt.Errorf("at least one stream is required")
	}
	if p.H264Level != 0 && (p.H264Level < 10 || p.H264Level > 62) {
		return fmt.Errorf("h264Level must be a level such as 40 (4.0) or 41 (4.1)")
	}
	if p.CBRKbps < 0 {
		return fmt.Errorf("cbrKbps cannot be negative")
	}
	if p.PaceByTimestamps && p.CBRKbps == 0 && !p.CBRAuto {
		return fmt.Errorf("paceByTimestamps needs a constant rate (cbrKbps or cbrAuto)")
	}
	if p.CBRAuto && p.CBRKbps != 0 {
		return fmt.Errorf("cbrAuto and cbrKbps are exclusive: leave cbrKbps empty to let the agent choose")
	}
	if p.LCN > ts.MaxLCN {
		return fmt.Errorf("lcn must be between 1 and %d", ts.MaxLCN)
	}
	if len(p.NetworkName) > 200 {
		return fmt.Errorf("networkName is too long")
	}
	used := map[uint16]bool{p.PMTPID: true, ts.PIDPAT: true, ts.PIDSDT: true, ts.PIDNIT: true}
	for _, s := range p.Streams {
		if s.PID < 0x20 || s.PID > 0x1FFE {
			return fmt.Errorf("stream pid %d must be between 32 and 8190", s.PID)
		}
		if used[s.PID] {
			return fmt.Errorf("pid %d is used twice", s.PID)
		}
		used[s.PID] = true
		switch s.Kind {
		case ts.KindVideo, ts.KindAudio, ts.KindSubtitle, ts.KindData:
		default:
			return fmt.Errorf("stream %d: unknown kind %q", s.PID, s.Kind)
		}
		if s.Lang != "" && len(s.Lang) != 3 {
			return fmt.Errorf("stream %d: language must be a 3-letter code", s.PID)
		}
		if !validOutLang(s.OutLang) {
			return fmt.Errorf("stream %d: the output language must be a 3-letter code in lowercase or %q", s.PID, LangNone)
		}
	}
	if p.PCRPID != 0 && !used[p.PCRPID] {
		// A separate PCR PID is allowed as long as it does not collide.
		used[p.PCRPID] = true
	}
	return nil
}

// match reports whether an input stream satisfies the selector (language and codec included).
func (s Selector) match(st ts.Stream) bool {
	if st.Kind != s.Kind {
		return false
	}
	if s.Lang != "" && !strings.EqualFold(st.Lang, s.Lang) {
		return false
	}
	if s.Codec != "" && !strings.EqualFold(st.Codec, s.Codec) {
		return false
	}
	return true
}

// MapState says how an output PID is being fed.
type MapState string

const (
	// StateOK: a stream matching the selector feeds the PID.
	StateOK MapState = "ok"
	// StateFallback: no exact match, the first stream of the same kind feeds it.
	StateFallback MapState = "fallback"
	// StateMissing: the input has nothing for this PID; it stays listed but sends no packets.
	StateMissing MapState = "missing"
)

// MapEntry is one line of the live mapping.
type MapEntry struct {
	OutPID uint16   `json:"outPid"`
	InPID  uint16   `json:"inPid,omitempty"`
	State  MapState `json:"state"`
	Kind   ts.Kind  `json:"kind"`
	// Lang is the language the output PMT announces for this PID; SrcLang the one the source gives.
	Lang    string `json:"lang,omitempty"`
	SrcLang string `json:"srcLang,omitempty"`
}

// MapRule overrides how one output PID is fed from a particular input, for a source whose structure differs from
// what the selectors of the profile expect. It names either the input PID to use, or its own selector (kind,
// language, Nth match); an empty kind means the kind of the output stream. A rule may also only set the language
// the output announces while this input is on air (OutLang), and leave the choice of stream to the profile.
type MapRule struct {
	OutPID uint16 `json:"outPid"`
	// InPID feeds the output PID from this exact input PID. 0 uses the selector below.
	InPID uint16  `json:"inPid,omitempty"`
	Kind  ts.Kind `json:"kind,omitempty"`
	Lang  string  `json:"lang,omitempty"`
	Index int     `json:"index,omitempty"`
	// OutLang overrides the output language of OutStream.OutLang while this input is the one on air: for a source
	// whose audio carries no language, or a wrong one.
	OutLang string `json:"outLang,omitempty"`
}

// selects reports whether the rule chooses the input stream itself; a rule that only sets OutLang does not.
func (r MapRule) selects() bool { return r.InPID != 0 || r.Kind != "" || r.Lang != "" || r.Index != 0 }

// ValidateRules checks the rules of one input against the profile they feed.
func ValidateRules(rules []MapRule, profile Profile) error {
	outs := map[uint16]bool{}
	for _, st := range profile.Streams {
		outs[st.PID] = true
	}
	seenOut, seenIn := map[uint16]bool{}, map[uint16]bool{}
	for i, r := range rules {
		if !outs[r.OutPID] {
			return fmt.Errorf("map rule %d: output pid %d is not in the profile", i+1, r.OutPID)
		}
		if seenOut[r.OutPID] {
			return fmt.Errorf("map rule %d: output pid %d is mapped twice", i+1, r.OutPID)
		}
		seenOut[r.OutPID] = true
		if !validOutLang(r.OutLang) {
			return fmt.Errorf("map rule %d: the output language must be a 3-letter code in lowercase or %q", i+1, LangNone)
		}
		if !r.selects() && r.OutLang != "" {
			continue // only the language of the output
		}
		if r.InPID != 0 {
			if r.InPID < 0x10 || r.InPID > 0x1FFE {
				return fmt.Errorf("map rule %d: input pid %d must be between 16 and 8190", i+1, r.InPID)
			}
			if seenIn[r.InPID] {
				return fmt.Errorf("map rule %d: input pid %d is used twice", i+1, r.InPID)
			}
			seenIn[r.InPID] = true
			if r.Kind != "" || r.Lang != "" || r.Index != 0 {
				return fmt.Errorf("map rule %d: give an input pid or a kind/language, not both", i+1)
			}
			continue
		}
		switch r.Kind {
		case "", ts.KindVideo, ts.KindAudio, ts.KindSubtitle, ts.KindData:
		default:
			return fmt.Errorf("map rule %d: unknown kind %q", i+1, r.Kind)
		}
		if r.Lang != "" && len(r.Lang) != 3 {
			return fmt.Errorf("map rule %d: language must be a 3-letter code", i+1)
		}
		if r.Index < 0 || r.Index > 15 {
			return fmt.Errorf("map rule %d: index must be between 0 and 15", i+1)
		}
		if r.Kind == "" && r.Lang == "" && r.Index == 0 {
			return fmt.Errorf("map rule %d: give an input pid, a kind, language or index, or an output language", i+1)
		}
	}
	return nil
}

// resolve assigns an input stream to every output PID of the profile.
// A stream is never used twice, so two audio selectors take two different streams. Streams with a rule are
// assigned first, so a rule always gets the stream it names.
func resolve(profile Profile, program *ts.Program, rules []MapRule) []resolved {
	out := make([]resolved, len(profile.Streams))
	taken := map[uint16]bool{}
	ruled := map[uint16]MapRule{}
	for _, r := range rules {
		if r.selects() {
			ruled[r.OutPID] = r
		}
	}
	for i, want := range profile.Streams {
		out[i] = resolved{out: want, state: StateMissing}
	}
	if program != nil {
		for i, want := range profile.Streams {
			rule, ok := ruled[want.PID]
			if !ok {
				continue
			}
			var st ts.Stream
			var found bool
			if rule.InPID != 0 {
				for _, c := range program.Streams {
					if c.PID == rule.InPID && !taken[c.PID] {
						st, found = c, true
						break
					}
				}
			} else {
				sel := Selector{Kind: rule.Kind, Lang: rule.Lang, Index: rule.Index}
				if sel.Kind == "" {
					sel.Kind = want.Kind
				}
				st, found = pick(sel, program.Streams, taken, true)
			}
			if found {
				out[i].in, out[i].state, out[i].has = st, StateOK, true
				taken[st.PID] = true
			}
		}
		for i, want := range profile.Streams {
			if _, ok := ruled[want.PID]; ok {
				continue
			}
			if st, ok := pick(want.Selector, program.Streams, taken, true); ok {
				out[i].in, out[i].state, out[i].has = st, StateOK, true
				taken[st.PID] = true
			}
		}
	}
	// Second pass: fallbacks only take what the exact matches left over.
	for i, want := range profile.Streams {
		if out[i].has || program == nil || !want.FallbackAny {
			continue
		}
		loose := Selector{Kind: want.Kind}
		if st, ok := pick(loose, program.Streams, taken, false); ok {
			out[i].in, out[i].state, out[i].has = st, StateFallback, true
			taken[st.PID] = true
		}
	}
	return out
}

type resolved struct {
	out   OutStream
	in    ts.Stream
	has   bool
	state MapState
}

// pick takes the Nth stream (selector.Index) that matches and is still free.
func pick(sel Selector, streams []ts.Stream, taken map[uint16]bool, honorIndex bool) (ts.Stream, bool) {
	skip := 0
	if honorIndex {
		skip = sel.Index
	}
	for _, st := range streams {
		if taken[st.PID] || !sel.match(st) {
			continue
		}
		if skip > 0 {
			skip--
			continue
		}
		return st, true
	}
	return ts.Stream{}, false
}
