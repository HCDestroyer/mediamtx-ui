package ts

import (
	"sort"
	"time"
)

// The EIT schedule of the actual transport stream (EN 300 468 §5.2.4): up to 16 tables, each section with a few
// events, together the days ahead of a service. Many satellite and cable feeds send a week of it.
const (
	TableEITScheduleFirst = 0x50
	TableEITScheduleLast  = 0x5F
)

// How much of the schedule a reader keeps: what ended up to scheduleBehind ago and what starts within scheduleAhead,
// at most scheduleMax events (a week of a busy channel is a few hundred).
const (
	scheduleBehind = 3 * time.Hour
	scheduleAhead  = 8 * 24 * time.Hour
	scheduleMax    = 3000
)

type scheduled struct {
	Event
	seq uint64 // when it was read: a later reading wins when two events start at once
}

// ScheduleReader keeps the EIT schedule of one service from the packets of PID 0x12.
type ScheduleReader struct {
	asm     Assembler
	service uint16
	seen    map[uint16]byte // table<<8|section → version+1 kept
	events  map[uint16]scheduled
	seq     uint64
	now     func() time.Time
}

// NewScheduleReader reads the EIT schedule of the service (program number).
func NewScheduleReader(service uint16) *ScheduleReader {
	return &ScheduleReader{
		asm: Assembler{Table: TableEITScheduleFirst, TableTo: TableEITScheduleLast}, service: service,
		seen: map[uint16]byte{}, events: map[uint16]scheduled{}, now: time.Now,
	}
}

// Service is the program number the reader follows.
func (r *ScheduleReader) Service() uint16 { return r.service }

// Feed takes a packet of PID 0x12 and tells whether the schedule changed.
func (r *ScheduleReader) Feed(p []byte) bool {
	changed := false
	for _, sec := range r.asm.Push(p) {
		// Most sections are other services' or already read: skip them before parsing.
		if len(sec) < 7 || uint16(sec[3])<<8|uint16(sec[4]) != r.service {
			continue
		}
		key := uint16(sec[0])<<8 | uint16(sec[6])
		if r.seen[key] == sec[5]>>1&0x1F+1 {
			continue
		}
		s, err := ParseEIT(sec)
		if err != nil {
			continue
		}
		r.seen[key] = s.Version + 1
		for _, e := range s.Events {
			if e.Start.IsZero() || e.Duration <= 0 || e.Name == "" {
				continue
			}
			r.seq++
			r.events[e.ID] = scheduled{e, r.seq}
			changed = true
		}
	}
	if changed && len(r.events) > scheduleMax {
		r.prune()
	}
	return changed
}

// prune drops what is out of the window, then the farthest events while there are too many.
func (r *ScheduleReader) prune() {
	t := r.now()
	for id, e := range r.events {
		if e.Start.Add(e.Duration).Before(t.Add(-scheduleBehind)) || e.Start.After(t.Add(scheduleAhead)) {
			delete(r.events, id)
		}
	}
	if len(r.events) <= scheduleMax {
		return
	}
	all := make([]scheduled, 0, len(r.events))
	for _, e := range r.events {
		all = append(all, e)
	}
	sort.Slice(all, func(i, j int) bool { return all[i].Start.Before(all[j].Start) })
	for _, e := range all[scheduleMax:] {
		delete(r.events, e.ID)
	}
}

// Events is the schedule in order of start, within the window. When two events overlap (the broadcaster moved a
// programme and the old one is still in a table not sent again yet), the one read last wins.
func (r *ScheduleReader) Events() []Event {
	t := r.now()
	all := make([]scheduled, 0, len(r.events))
	for _, e := range r.events {
		if e.Start.Add(e.Duration).After(t.Add(-scheduleBehind)) && e.Start.Before(t.Add(scheduleAhead)) {
			all = append(all, e)
		}
	}
	sort.Slice(all, func(i, j int) bool {
		if !all[i].Start.Equal(all[j].Start) {
			return all[i].Start.Before(all[j].Start)
		}
		return all[i].seq > all[j].seq
	})
	out := make([]Event, 0, len(all))
	var keptEnd time.Time
	var keptSeq uint64
	for _, e := range all {
		if n := len(out); n > 0 && e.Start.Before(keptEnd) {
			if e.seq < keptSeq {
				continue // an older reading overlapping a newer one
			}
			out = out[:n-1] // a newer reading replaces the older one it overlaps
		}
		out = append(out, e.Event)
		keptEnd, keptSeq = e.Start.Add(e.Duration), e.seq
	}
	return out
}
