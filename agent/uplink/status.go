package uplink

import "time"

// What a link is doing.
const (
	StateOff        = "off"
	StateError      = "error"      // it cannot be opened: no way out by it
	StateConnecting = "connecting" // the server has not answered by it yet
	StateLive       = "live"
	StateIdle       = "idle"   // ready, with nothing to send
	StateSilent     = "silent" // it was working and stopped answering
)

// LinkStatus is a link as people see it.
type LinkStatus struct {
	ID      string    `json:"id"`
	Name    string    `json:"name"`
	Kind    string    `json:"kind"`
	Use     string    `json:"use"`
	State   string    `json:"state"`
	Error   string    `json:"error,omitempty"`
	Mbps    float64   `json:"mbps"`
	Share   float64   `json:"share"` // % of what is sent now
	RTTMs   float64   `json:"rttMs"`
	LossPct float64   `json:"lossPct"`
	Bytes   uint64    `json:"bytes"`
	History []float64 `json:"history"` // Mbps every five seconds, oldest first
}

// Status is the sender as a whole.
type Status struct {
	Listen string `json:"listen"`
	// Connected: at least one link reaches the server. Source: an SRT caller is sending.
	Connected bool         `json:"connected"`
	Source    bool         `json:"source"`
	Since     int64        `json:"since,omitempty"` // unix seconds the caller began
	Mbps      float64      `json:"mbps"`
	Bytes     uint64       `json:"bytes"`
	Error     string       `json:"error,omitempty"` // "dns: …" or "full"
	Links     []LinkStatus `json:"links"`
	// BehindMs is how long packets waited for room in the last seconds: with more than a few hundred the links do not
	// give enough for the stream. Late are those that waited until they were of no use.
	BehindMs float64 `json:"behindMs"`
	// WaitMs is how long the first packet of the queue has waited, now.
	WaitMs    float64 `json:"waitMs"`
	Late      uint64  `json:"late"`
	Measuring bool    `json:"measuring"`
	// TakenMbps is what the server says it has got in the last second: when the links are full, what they give.
	TakenMbps float64 `json:"takenMbps"`
}

type mark struct {
	at  time.Time
	got uint64
}

func (s *Sender) tick(now time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.rate.tick(s.count.bytes)
	copy(s.past[1:], s.past[:])
	s.past[0], s.behind = s.behind, 0
	for _, l := range s.links {
		l.tick(now)
	}
}

// weigh keeps what the server had, to know what it takes now.
func (s *Sender) weigh(now time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if now.Sub(s.taken[0].at) < 200*time.Millisecond {
		return
	}
	copy(s.taken[1:], s.taken[:])
	s.taken[0] = mark{at: now}
	for _, l := range s.links {
		s.taken[0].got += l.got
	}
}

// Status tells how it goes.
func (s *Sender) Status() Status {
	now := time.Now()
	s.mu.Lock()
	defer s.mu.Unlock()
	st := Status{Listen: s.Addr(), Source: s.caller != nil && now.Sub(s.heard) < sourceGone, Mbps: s.rate.mbps(), Bytes: s.count.bytes, Links: []LinkStatus{},
		BehindMs: float64(max(s.behind, s.past[0], s.past[1], s.past[2]).Milliseconds()), Late: s.late, Measuring: s.measure != nil}
	if len(s.wait) > 0 {
		st.WaitMs = float64(now.Sub(s.wait[0].at).Milliseconds())
	}
	if a, b := s.taken[len(s.taken)-1], s.taken[0]; !a.at.IsZero() && b.got > a.got {
		st.TakenMbps = float64(b.got-a.got) * measureSize * 8 / 1e6 / b.at.Sub(a.at).Seconds()
	}
	if st.Source {
		st.Since = s.since.Unix()
	}
	switch {
	case s.dns != "":
		st.Error = "dns: " + s.dns
	case now.Sub(s.full) < 5*time.Second:
		st.Error = "full"
	}
	var total float64
	for _, l := range s.links {
		total += l.rate.mbps()
	}
	for _, l := range s.links {
		x := LinkStatus{ID: l.p.ID, Name: l.p.Name, Kind: l.p.Kind, Use: l.p.Use, State: l.state(now), Error: l.err, Mbps: l.rate.mbps(),
			RTTMs: float64(l.rtt.Microseconds()) / 1000, LossPct: l.lossPct(), Bytes: l.bytes, History: append([]float64{}, l.history...)}
		if total > 0 {
			x.Share = 100 * x.Mbps / total
		}
		st.Connected = st.Connected || x.State == StateLive || x.State == StateIdle
		st.Links = append(st.Links, x)
	}
	return st
}

func (l *link) state(now time.Time) string {
	switch {
	case l.p.Use == UseOff:
		return StateOff
	case l.err != "" && !l.ready:
		return StateError
	case !l.ready:
		return StateConnecting
	case now.Sub(l.heard) > l.patience():
		return StateSilent
	case l.rate.mbps() > 0:
		return StateLive
	}
	return StateIdle
}
