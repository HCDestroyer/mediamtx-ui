package service

import (
	"time"

	"nodo/agent/internal/media"
	"nodo/agent/internal/stabilizer"
	"nodo/agent/internal/ts"
)

// InputStatus describes one input of a running service.
type InputStatus struct {
	Index    int     `json:"index"`
	URL      string  `json:"url"`
	Up       bool    `json:"up"`
	Active   bool    `json:"active"`
	Kbps     float64 `json:"kbps"`
	CCErrors uint64  `json:"ccErrors"`
	// LastDataMs is how long ago the last data arrived, or -1 if none yet.
	LastDataMs int64       `json:"lastDataMs"`
	LastError  string      `json:"lastError,omitempty"`
	Program    *ts.Program `json:"program,omitempty"`
	// Link describes the network link of an SRT input (loss, round-trip time, rate).
	Link *media.LinkStats `json:"link,omitempty"`
	// HLS describes an input read by the native HLS reader (the default for .m3u8; #native=0 uses FFmpeg): counters, or why FFmpeg reads it instead.
	HLS *media.HLSStats `json:"hls,omitempty"`
	// Quality is the verdict of the quality check (services with qualityFailover only).
	Quality *QualityStatus `json:"quality,omitempty"`
	// Descramble reports the softcam work for a service that asked for it.
	Descramble *DescrambleStatus `json:"descramble,omitempty"`
	// Compat says how this input would map onto the output PIDs (every input, not only the active one).
	Compat *stabilizer.Compat `json:"compat,omitempty"`
	// Live is the window of an event input.
	Live *LiveStatus `json:"live,omitempty"`
}

// QualityStatus says whether an input delivers a usable stream.
type QualityStatus struct {
	// State is "ok" or "degraded".
	State string `json:"state"`
	// Reason says what is wrong while degraded.
	Reason string `json:"reason,omitempty"`
}

// DescrambleStatus summarizes descrambling of one input.
type DescrambleStatus struct {
	Scrambled   bool   `json:"scrambled"`
	CAID        uint16 `json:"caid,omitempty"`
	Descrambled uint64 `json:"descrambled"`
	Dropped     uint64 `json:"dropped"`
	ECMs        uint64 `json:"ecms"`
	ECMFailed   uint64 `json:"ecmFailed"`
	KeyAgeMs    int64  `json:"keyAgeMs"`
	LastError   string `json:"lastError,omitempty"`
}

// OutputStatus describes one output.
type OutputStatus struct {
	Index     int    `json:"index"`
	URL       string `json:"url"`
	Up        bool   `json:"up"`
	Dropped   uint64 `json:"dropped"`
	LastError string `json:"lastError,omitempty"`
	// Link describes the network link of an SRT output, summed over its receivers.
	Link *media.LinkStats `json:"link,omitempty"`
}

// Status is a snapshot of a service.
type Status struct {
	State       string                `json:"state"` // running or stopped
	ActiveInput int                   `json:"activeInput"`
	UptimeSec   int64                 `json:"uptimeSec"`
	OutKbps     float64               `json:"outKbps"`
	PMTVersion  byte                  `json:"pmtVersion"`
	Inputs      []InputStatus         `json:"inputs"`
	Mapping     []stabilizer.MapEntry `json:"mapping"`
	Outputs     []OutputStatus        `json:"outputs"`
	Events      []Event               `json:"events"`
	// Viewers is the number of HTTP play clients watching right now.
	Viewers int `json:"viewers"`
	// CBRAuto is set when the constant bitrate is chosen by the agent; CBRKbps is the rate assigned so far (0 while it
	// is still measuring).
	CBRAuto bool `json:"cbrAuto,omitempty"`
	CBRKbps int  `json:"cbrKbps,omitempty"`
	// Buffer describes the continuity buffer of the active input; nil when the service has none.
	Buffer *BufferStatus `json:"buffer,omitempty"`
	// Pinned is set while an operator's choice of input holds; Release lets the backup policy move again.
	Pinned bool `json:"pinned,omitempty"`
	// Slate describes the waiting screen of a service that has one turned on.
	Slate *SlateStatus `json:"slate,omitempty"`
}

// BufferStatus is the state of the continuity buffer of the active input.
type BufferStatus struct {
	TargetMs int64 `json:"targetMs"`
	FillMs   int64 `json:"fillMs"`
	Playing  bool  `json:"playing"`
	// Underruns counts the times the buffer ran dry (a stall longer than it could cover).
	Underruns uint64 `json:"underruns"`
}

// stoppedStatus is what a service that is not running reports.
func stoppedStatus(s Service) Status {
	st := Status{State: "stopped", ActiveInput: -1, Inputs: []InputStatus{}, Mapping: []stabilizer.MapEntry{}, Outputs: []OutputStatus{}, Events: []Event{}}
	for i, in := range s.Inputs {
		st.Inputs = append(st.Inputs, InputStatus{Index: i, URL: redactURL(in.URL), LastDataMs: -1})
	}
	for i, out := range s.Outputs {
		st.Outputs = append(st.Outputs, OutputStatus{Index: i, URL: redactURL(out.URL)})
	}
	return st
}

func sinceMs(t, now time.Time) int64 {
	if t.IsZero() {
		return -1
	}
	return now.Sub(t).Milliseconds()
}
