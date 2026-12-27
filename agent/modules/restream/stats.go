package restream

import (
	"slices"
	"time"
)

// Point is how a broadcast was doing at a moment.
type Point struct {
	T int64 `json:"t"`           // unix seconds
	K int   `json:"k"`           // kbps sent, all the destinations together
	V int   `json:"v,omitempty"` // people watching, where the platform says
	D int   `json:"d"`           // destinations on the air
	B bool  `json:"b,omitempty"` // with the backup
}

const (
	statsEvery  = 10 * time.Second
	livePoints  = 720 // two hours, for the control room
	savedPoints = 180 // what the history keeps of a session
)

// stats is what a broadcast has done since it started.
type stats struct {
	recent []Point // the last two hours
	all    []Point // the whole session, with less detail the longer it is
	step   int     // how many samples each point of all sums up
	pend   []Point
	past   map[string]tally // destinations that were taken out while it was on
	peaks  map[string]int   // viewers per destination

	from     string
	since    time.Time
	backup   time.Duration // time on the air with the backup
	lost     time.Duration // time with nothing to send
	switches int           // times it went to the backup
}

func newStats() stats { return stats{step: 1, past: map[string]tally{}, peaks: map[string]int{}} }

// source notes a change of what is playing; "" is nothing.
func (s *stats) source(from string, now time.Time) {
	if from == s.from && !s.since.IsZero() {
		return
	}
	s.count(now)
	if (from == fromSpare || from == fromClip) && s.from != fromSpare && s.from != fromClip {
		s.switches++
	}
	s.from, s.since = from, now
}

func (s *stats) count(now time.Time) {
	if s.since.IsZero() {
		return
	}
	switch s.from {
	case fromSpare, fromClip:
		s.backup += now.Sub(s.since)
	case "":
		s.lost += now.Sub(s.since)
	}
	s.since = now
}

func (s *stats) left(dest string, t tally) { s.past[dest] = s.past[dest].plus(t) }

func (t tally) plus(o tally) tally {
	return tally{Seconds: t.Seconds + o.Seconds, Bytes: t.Bytes + o.Bytes, Retries: t.Retries + o.Retries, Error: o.Error}
}

func (s *stats) add(p Point) {
	s.recent = append(s.recent, p)
	if n := len(s.recent) - livePoints; n > 0 {
		s.recent = slices.Clone(s.recent[n:])
	}
	s.pend = append(s.pend, p)
	if len(s.pend) < s.step {
		return
	}
	s.all = append(s.all, sum(s.pend))
	s.pend = s.pend[:0]
	if len(s.all) >= 2*savedPoints { // half the detail, twice the time
		half := make([]Point, 0, savedPoints)
		for i := 0; i+1 < len(s.all); i += 2 {
			half = append(half, sum(s.all[i:i+2]))
		}
		s.all, s.step = half, s.step*2
	}
}

// sum makes one point of several: the average bitrate, and the most people and destinations.
func sum(list []Point) Point {
	out := Point{T: list[0].T}
	k := 0
	for _, p := range list {
		k += p.K
		out.V, out.D, out.B = max(out.V, p.V), max(out.D, p.D), out.B || p.B
	}
	out.K = k / len(list)
	return out
}

// sample takes a point of a broadcast that is on.
func (r *runner) sample(now time.Time) {
	r.mu.Lock()
	defer r.mu.Unlock()
	p := Point{T: now.Unix(), B: r.from == fromSpare || r.from == fromClip}
	for id, push := range r.pushers {
		v := push.snapshot(now)
		if v.State != pushLive {
			continue
		}
		p.D++
		p.K += v.Kbps
		if look := r.looks[id]; look.Viewers > 0 {
			p.V += look.Viewers
			r.stats.peaks[id] = max(r.stats.peaks[id], look.Viewers)
		}
	}
	r.stats.add(p)
}

// session sums up a broadcast for the history: one that ends, or that is still on.
func (r *runner) session(now time.Time, st *state) Session {
	r.mu.Lock()
	defer r.mu.Unlock()
	wall := time.Now()
	r.stats.count(wall)
	s := Session{ID: r.id + "-" + r.began.UTC().Format("060102150405"), Broadcast: r.id, Owner: r.b.Owner, Name: r.b.Name, Source: r.b.Source, By: r.by, From: r.began, To: now,
		Backup: int64(r.stats.backup.Seconds()), Lost: int64(r.stats.lost.Seconds()), Switches: r.stats.switches,
		Points: slices.Concat(r.stats.all, r.stats.pend), Targets: []SessionTarget{}}
	if s.Points == nil {
		s.Points = []Point{}
	}
	for _, p := range s.Points {
		s.Peak = max(s.Peak, p.V)
	}
	seen := map[string]bool{}
	add := func(id string) {
		t, on := r.stats.past[id]
		if p := r.pushers[id]; p != nil {
			t, on = t.plus(p.tally(wall)), true
		}
		if !on || seen[id] {
			return
		}
		seen[id] = true
		out := SessionTarget{Dest: id, Peak: r.stats.peaks[id], tally: t}
		if i, err := st.destination(id); err == nil {
			out.Name, out.Platform = st.Destinations[i].Name, st.Destinations[i].Platform
		}
		s.Targets = append(s.Targets, out)
	}
	for _, t := range r.b.Targets {
		add(t.ID)
	}
	for id := range r.stats.past { // those that are no longer in the list
		add(id)
	}
	return s
}
