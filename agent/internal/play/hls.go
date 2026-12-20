package play

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"sync"
	"time"

	"nodo/agent/internal/service"
	"nodo/agent/internal/ts"
)

// HLS play: a channel is also offered as an HLS media playlist (index.m3u8) with MPEG-TS segments kept in memory.
// A segmenter starts on the first request for a channel and stops when nobody has asked for it for hlsIdle; every
// viewer of the channel shares it.
//
// Segments start at a keyframe (the packet with random_access_indicator, which the stabilizer sets when the source
// leaves it out) once hlsTarget has passed, and each one begins with the PAT and PMT so it can be decoded alone.
//
// Segments are short, about one picture group: the first viewer of a channel starts on the group the service kept,
// as far behind live as that first segment is long, and no later segment may be longer than that or the picture
// stops until it is complete (with 4 s segments after a 1 s one, it froze for 3 to 6 s right after the channel
// opened). The playlist and the memory are measured in seconds, so a player can still keep a large cushion.

const (
	hlsTarget     = time.Second              // shortest segment; it ends at the first keyframe after this
	hlsForce      = 12 * time.Second         // a segment this long ends at the next picture even without a keyframe
	hlsListedFor  = 24 * time.Second         // the playlist covers at least this much
	hlsKeptFor    = 32 * time.Second         // kept: a player may still fetch the segments just left out of the playlist
	hlsMaxSegs    = 96                       // a cap on both, whatever the durations
	hlsIdle       = 60 * time.Second         // a channel nobody asked for this long stops; zapping back to it stays quick
	hlsViewerIdle = 30 * time.Second         // a viewer who asked nothing for this long has left
	hlsWaitFor    = hlsForce + 3*time.Second // a first playlist request waits this long for the first segment
)

type hlsSegment struct {
	seq  uint64
	dur  float64 // seconds
	data []byte
}

type hlsSession struct {
	id  string
	sub *service.Subscription

	mu       sync.Mutex
	segs     []hlsSegment
	changed  chan struct{} // closed and replaced when a segment is added or the session ends
	ended    bool
	starting bool // the first piece (the seconds the service kept) is being cut: a first playlist waits for all of it
	lastUsed time.Time

	// Segmenter state, used only by run.
	asm       ts.Assembler
	pmtPID    uint16
	videoPID  uint16
	pcrPID    uint16
	pat, pmt  [][]byte // the last complete PAT and PMT, as packets
	pmtNext   [][]byte
	cur       []byte
	started   bool // cur holds a segment that began at a cut point
	curStart  time.Time
	curPCR    float64 // PCR at the start of cur, in seconds; -1 unknown
	lastPCR   float64
	nextSeq   uint64
	published int // segments added by this session
	leftover  []byte
	aligners  map[uint16]*ts.ADTSAligner // AAC audio PIDs whose PES packets are realigned on frames
	timeNow   func() time.Time
	onSegment func() // tests
}

func newHLSSession(id string, sub *service.Subscription, now func() time.Time) *hlsSession {
	s := &hlsSession{id: id, sub: sub, changed: make(chan struct{}), lastUsed: now(), curPCR: -1, lastPCR: -1, timeNow: now}
	// Sequence numbers go on from the wall clock, so a playlist that restarts (the session ended and a new one
	// began) never goes back to numbers a player has already played.
	s.nextSeq = uint64(now().Unix())
	return s
}

// run consumes the channel until the subscription ends.
func (s *hlsSession) run() {
	first := true
	for data := range s.sub.Data {
		if first {
			s.setStarting(true)
			s.feed(data)
			s.setStarting(false)
			first = false
			continue
		}
		s.feed(data)
	}
	s.mu.Lock()
	s.ended = true
	close(s.changed)
	s.changed = make(chan struct{})
	s.mu.Unlock()
}

func (s *hlsSession) feed(data []byte) {
	if len(s.leftover) > 0 {
		data = append(s.leftover, data...)
		s.leftover = nil
	}
	n := len(data) / ts.PacketSize * ts.PacketSize
	for off := 0; off < n; off += ts.PacketSize {
		if data[off] == ts.SyncByte {
			s.packet(data[off : off+ts.PacketSize])
		}
	}
	if n < len(data) {
		s.leftover = append([]byte(nil), data[n:]...)
	}
}

func (s *hlsSession) packet(p []byte) {
	pid := ts.PID(p)
	now := s.timeNow()
	switch {
	case pid == ts.PIDPAT:
		s.table(p, true)
		return
	case pid == s.pmtPID && s.pmtPID != 0:
		s.table(p, false)
		return
	}
	if v, ok := ts.PCR(p); ok && pid == s.pcrPID {
		s.lastPCR = float64(v) / 27e6
	}
	if s.cutHere(p, pid, now) {
		s.cut(now)
	}
	if a := s.aligners[pid]; a != nil {
		for _, q := range a.Feed(p) {
			if s.started {
				s.cur = append(s.cur, q...)
			}
		}
		return
	}
	if s.started {
		s.cur = append(s.cur, p...)
	}
}

// table keeps the last complete PAT or PMT and learns the PIDs from them.
func (s *hlsSession) table(p []byte, pat bool) {
	cp := append([]byte(nil), p...)
	if pat {
		if ts.PUSI(p) {
			s.pat = nil
		}
		s.pat = append(s.pat, cp)
	} else {
		if ts.PUSI(p) {
			s.pmtNext = nil
		}
		s.pmtNext = append(s.pmtNext, cp)
	}
	for _, sec := range s.asm.Push(p) {
		if pt, err := ts.ParsePAT(sec); err == nil {
			for _, pmt := range pt.Programs {
				s.pmtPID = pmt
				break
			}
			continue
		}
		pm, err := ts.ParsePMT(sec)
		if err != nil {
			continue
		}
		s.pmt = s.pmtNext
		s.pcrPID = pm.PCRPID
		s.videoPID = 0
		// AAC audio is realigned so every PES starts on a frame (a player opening the channel needs it; see
		// ts.ADTSAligner), except on the PID that carries the clock, whose packets must stay as they are.
		aligners := map[uint16]*ts.ADTSAligner{}
		for _, es := range pm.Streams {
			if es.StreamType == 0x0F && es.PID != pm.PCRPID {
				if a := s.aligners[es.PID]; a != nil {
					aligners[es.PID] = a
				} else {
					aligners[es.PID] = ts.NewADTSAligner(es.PID)
				}
			}
		}
		s.aligners = aligners
		for _, es := range pm.Streams {
			switch es.StreamType {
			case 0x01, 0x02, 0x1B, 0x24:
				if s.videoPID == 0 {
					s.videoPID = es.PID
				}
			}
		}
	}
	if s.started {
		s.cur = append(s.cur, p...)
	}
}

// cutHere tells that packet p starts a new segment.
func (s *hlsSession) cutHere(p []byte, pid uint16, now time.Time) bool {
	if s.pmt == nil || !ts.PUSI(p) {
		return false
	}
	elapsed := now.Sub(s.curStart)
	if s.curPCR >= 0 && s.lastPCR >= s.curPCR {
		elapsed = time.Duration((s.lastPCR - s.curPCR) * float64(time.Second))
	}
	if s.videoPID == 0 {
		// Audio only: any start of a PES of the clock PID will do.
		return pid == s.pcrPID && (!s.started || elapsed >= hlsTarget)
	}
	if pid != s.videoPID {
		return false
	}
	if !s.started {
		if s.curStart.IsZero() {
			s.curStart = now // waiting for the first keyframe starts now
		}
		return ts.RandomAccess(p) || now.Sub(s.curStart) >= hlsForce
	}
	return (ts.RandomAccess(p) && elapsed >= hlsTarget) || elapsed >= hlsForce
}

func (s *hlsSession) cut(now time.Time) {
	if s.started && len(s.cur) > 0 {
		dur := now.Sub(s.curStart).Seconds()
		if s.curPCR >= 0 && s.lastPCR > s.curPCR && s.lastPCR-s.curPCR < 2*hlsForce.Seconds() {
			dur = s.lastPCR - s.curPCR
		}
		s.add(hlsSegment{seq: s.nextSeq, dur: dur, data: s.cur})
		s.nextSeq++
		s.published++
	}
	s.cur = make([]byte, 0, 2<<20)
	for _, t := range s.pat {
		s.cur = append(s.cur, t...)
	}
	for _, t := range s.pmt {
		s.cur = append(s.cur, t...)
	}
	s.started = true
	s.curStart = now
	s.curPCR = s.lastPCR
}

func (s *hlsSession) add(seg hlsSegment) {
	s.mu.Lock()
	s.segs = append(s.segs, seg)
	if from := firstCovering(s.segs, hlsKeptFor); from > 0 {
		s.segs = append([]hlsSegment(nil), s.segs[from:]...)
	}
	close(s.changed)
	s.changed = make(chan struct{})
	s.mu.Unlock()
	if s.onSegment != nil {
		s.onSegment()
	}
}

func (s *hlsSession) setStarting(v bool) {
	s.mu.Lock()
	s.starting = v
	if !v {
		close(s.changed)
		s.changed = make(chan struct{})
	}
	s.mu.Unlock()
}

// touch records a request, keeping the session alive.
func (s *hlsSession) touch() {
	s.mu.Lock()
	s.lastUsed = s.timeNow()
	s.mu.Unlock()
}

// playlist writes the media playlist; ok is false while there is no segment yet. Segment URIs are prefix + the
// sequence number + ".ts" + query (the token of the request, for players that do not carry it over).
func (s *hlsSession) playlist(prefix, query string) (string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.segs) == 0 {
		return "", false
	}
	list := s.segs[firstCovering(s.segs, hlsListedFor):]
	target := hlsTarget.Seconds()
	for _, g := range list {
		target = math.Max(target, g.dur)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "#EXTM3U\n#EXT-X-VERSION:3\n#EXT-X-TARGETDURATION:%d\n#EXT-X-MEDIA-SEQUENCE:%d\n", int(math.Ceil(target)), list[0].seq)
	for _, g := range list {
		fmt.Fprintf(&b, "#EXTINF:%.3f,\n%s%d.ts%s\n", g.dur, prefix, g.seq, query)
	}
	return b.String(), true
}

// firstCovering is the first of the last segments that together last at least d (and are at most hlsMaxSegs).
func firstCovering(segs []hlsSegment, d time.Duration) int {
	total := 0.0
	for i := len(segs) - 1; i >= 0; i-- {
		total += segs[i].dur
		if total >= d.Seconds() || len(segs)-i >= hlsMaxSegs {
			return i
		}
	}
	return 0
}

func (s *hlsSession) segment(seq uint64) ([]byte, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, g := range s.segs {
		if g.seq == seq {
			return g.data, true
		}
	}
	return nil, false
}

// wait blocks until there is a segment, the session ends or the deadline passes.
func (s *hlsSession) wait(deadline time.Time, done <-chan struct{}) {
	for {
		s.mu.Lock()
		ready, ended, ch := len(s.segs) > 0 && !s.starting, s.ended, s.changed
		s.mu.Unlock()
		if ready || ended {
			return
		}
		d := time.Until(deadline)
		if d <= 0 {
			return
		}
		t := time.NewTimer(d)
		select {
		case <-ch:
		case <-done:
			t.Stop()
			return
		case <-t.C:
			return
		}
		t.Stop()
	}
}

func (s *hlsSession) isEnded() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.ended
}

func (s *hlsSession) idleSince() time.Time {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.lastUsed
}

// ---- sessions of the handler ----

// hlsFor returns the running session of a channel, starting one if needed.
func (h *Handler) hlsFor(id string) (*hlsSession, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if s, ok := h.hls[id]; ok && !s.isEnded() {
		return s, nil
	}
	// The segmenter starts with the seconds the service kept, when it can: the first playlist then lists several
	// segments and the player starts with a cushion instead of stopping while it builds one.
	subscribe := h.streams.Subscribe
	if b, ok := h.streams.(interface {
		SubscribeBacklog(string) (*service.Subscription, error)
	}); ok {
		subscribe = b.SubscribeBacklog
	}
	sub, err := subscribe(id)
	if err != nil {
		return nil, err
	}
	s := newHLSSession(id, sub, h.now)
	h.hls[id] = s
	go s.run()
	return s, nil
}

// reapHLS ends the sessions nobody asked for lately and forgets HLS viewers that left.
func (h *Handler) reapHLS() {
	now := h.now()
	h.mu.Lock()
	defer h.mu.Unlock()
	for id, s := range h.hls {
		if s.isEnded() || now.Sub(s.idleSince()) > hlsIdle {
			s.sub.Close()
			delete(h.hls, id)
		}
	}
	for k, v := range h.hlsViewers {
		if now.Sub(time.Unix(0, v.seen.Load())) > hlsViewerIdle {
			delete(h.clients, v.ID)
			delete(h.hlsViewers, k)
		}
	}
}

// parseHLSPath splits /play/<id>/index.m3u8, /play/<id>.m3u8 and /play/<id>/<seq>.ts. kind is "playlist" or
// "segment", or "" when the path is not HLS.
func parseHLSPath(name string) (id, kind string, seq uint64) {
	if dir, file, ok := strings.Cut(name, "/"); ok {
		switch {
		case file == "index.m3u8":
			return dir, "playlist", 0
		case strings.HasSuffix(file, ".ts"):
			n, err := strconv.ParseUint(strings.TrimSuffix(file, ".ts"), 10, 64)
			if err == nil {
				return dir, "segment", n
			}
		}
		return "", "", 0
	}
	if id, ok := strings.CutSuffix(name, ".m3u8"); ok {
		return id, "playlist", 0
	}
	return "", "", 0
}
