package stabilizer

import "nodo/agent/internal/ts"

// States of an input against the output structure. The stabilizer rewrites every PID, so PID numbers and stream
// order never matter: only streams that are really absent from the input count.
const (
	// CompatOK: the input carries every stream the output asks for.
	CompatOK = "ok"
	// CompatMissing: some streams are absent from the input (an audio language, say); their output PIDs stay empty.
	CompatMissing = "missing"
	// CompatEmpty: nothing of the input can feed the output.
	CompatEmpty = "empty"
	// CompatUnknown: no program seen yet.
	CompatUnknown = "unknown"
)

// Missing is an output PID that an input would leave empty.
type Missing struct {
	OutPID uint16  `json:"outPid"`
	Kind   ts.Kind `json:"kind"`
	Lang   string  `json:"lang,omitempty"`
}

// Link says which input PID would feed an output PID.
type Link struct {
	OutPID uint16 `json:"outPid"`
	InPID  uint16 `json:"inPid"`
}

// Compat describes how well one input fits the fixed structure of the output.
type Compat struct {
	// State is ok (every output PID is fed), missing (some stay empty because the input lacks that stream), empty
	// (nothing would be fed) or unknown (no program yet).
	State   string    `json:"state"`
	Missing []Missing `json:"missing,omitempty"`
	Map     []Link    `json:"map,omitempty"`
	// Fed is how many output PIDs would carry data.
	Fed int `json:"fed"`
}

// Check computes how an input's program would map onto the profile, without touching any stabilizer state.
func Check(profile Profile, program *ts.Program, rules []MapRule) Compat {
	if program == nil {
		return Compat{State: CompatUnknown}
	}
	c := Compat{}
	for _, r := range resolve(profile, program, rules) {
		if r.has {
			c.Fed++
			c.Map = append(c.Map, Link{OutPID: r.out.PID, InPID: r.in.PID})
			continue
		}
		c.Missing = append(c.Missing, Missing{OutPID: r.out.PID, Kind: r.out.Kind, Lang: r.out.Lang})
	}
	switch {
	case len(c.Missing) == 0:
		c.State = CompatOK
	case c.Fed == 0:
		c.State = CompatEmpty
	default:
		c.State = CompatMissing
	}
	return c
}
