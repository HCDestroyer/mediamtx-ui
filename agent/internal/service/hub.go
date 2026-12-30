package service

import (
	"sync"
	"sync/atomic"
	"time"

	"nodo/agent/internal/ts"
)

// subscriberQueue is how many batches (7 packets each) a viewer may fall behind: about two seconds of a
// 5 Mbps stream. A viewer that falls further behind is dropped instead of slowing anyone down.
const subscriberQueue = 1024

// gopLimit caps the picture group kept for new viewers: about 6 s of a 5 Mbps stream. A longer group is not kept
// (a new viewer then waits for the next keyframe, as without the cache).
const gopLimit = 4 << 20

// backlogLimit caps the earlier picture groups a hub keeps for an HLS viewer: about 6 s of a 4 Mbps stream, 3 s of an
// 8 Mbps one. backlogFor is how long every hub keeps them after the last HLS viewer asked.
const (
	backlogLimit = 3 << 20
	backlogFor   = time.Hour
)

// stale is how long the kept pictures are good for once nothing more comes: whoever arrives later is not shown the end of
// what was on before, which a broadcast that begins would send to its viewers.
const stale = 3 * time.Second

// backlogUntil is when hubs stop keeping earlier picture groups (unix nanoseconds). Nodo TV zaps from channel to
// channel: once one viewer uses HLS on this agent, every channel keeps a few seconds, so the next channel it opens
// starts with a cushion at once instead of building it in real time while the picture stops.
var backlogUntil atomic.Int64

// Hub fans the output of a running service out to HTTP viewers.
//
// It also keeps the stream from its last keyframe on, with the latest PAT and PMT: a new viewer gets that first, so
// its player starts decoding at once instead of waiting up to a whole picture group for the next keyframe, and for
// the tables. That is most of the time a channel takes to appear when zapping.
type Hub struct {
	mu     sync.Mutex
	subs   map[*Subscription]struct{}
	closed bool

	pat, pmt []byte          // the last PAT and PMT packets (single-packet sections)
	pmtPID   uint16          // from the PAT
	video    map[uint16]byte // video PIDs and their stream types, from the PMT
	gop      [][]byte        // batches since the last keyframe
	gopBytes int
	past     [][][]byte // earlier whole picture groups, oldest first, while backlogUntil lasts
	pastSize int
	at       time.Time // when the last batch came
}

// Subscription is one viewer. Data is closed when the service stops or the viewer lags too far behind.
type Subscription struct {
	Data   <-chan []byte
	ch     chan []byte
	hub    *Hub
	lagged bool
}

func newHub() *Hub { return &Hub{subs: map[*Subscription]struct{}{}} }

// Subscribe adds a viewer; ok is false when the service has already stopped. A viewer starts with the tables and
// the picture group in progress, in one piece, when the hub has them.
func (h *Hub) Subscribe() (*Subscription, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return nil, false
	}
	ch := make(chan []byte, subscriberQueue)
	if start := h.startLocked(); start != nil {
		ch <- start
	}
	s := &Subscription{Data: ch, ch: ch, hub: h}
	h.subs[s] = struct{}{}
	return s, true
}

// SubscribeBacklog is Subscribe for an HLS segmenter: it also starts with the earlier picture groups the hub kept, so
// the first segments are ready at once, and it asks every hub to keep them from now on.
func (h *Hub) SubscribeBacklog() (*Subscription, bool) {
	backlogUntil.Store(time.Now().Add(backlogFor).UnixNano())
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return nil, false
	}
	ch := make(chan []byte, subscriberQueue)
	if start := h.startFrom(h.past); start != nil {
		ch <- start
	}
	s := &Subscription{Data: ch, ch: ch, hub: h}
	h.subs[s] = struct{}{}
	return s, true
}

// startLocked is what a new viewer gets first: PAT, PMT and the picture group from its keyframe on; nil when the hub
// has not seen them yet.
func (h *Hub) startLocked() []byte { return h.startFrom(nil) }

// startFrom is PAT, PMT, the groups in past and the one in progress.
func (h *Hub) startFrom(past [][][]byte) []byte {
	if h.pat == nil || h.pmt == nil || len(h.gop) == 0 || time.Since(h.at) > stale {
		return nil
	}
	n := len(h.pat) + len(h.pmt) + h.gopBytes
	for _, g := range past {
		for _, b := range g {
			n += len(b)
		}
	}
	out := make([]byte, 0, n)
	out = append(out, h.pat...)
	out = append(out, h.pmt...)
	for _, g := range past {
		for _, b := range g {
			out = append(out, b...)
		}
	}
	for _, b := range h.gop {
		out = append(out, b...)
	}
	return out
}

// Close removes the viewer; safe to call more than once and after the hub closed.
func (s *Subscription) Close() {
	s.hub.mu.Lock()
	defer s.hub.mu.Unlock()
	if _, ok := s.hub.subs[s]; ok {
		delete(s.hub.subs, s)
		close(s.ch)
	}
}

// Lagged reports whether the viewer was cut for falling behind (as opposed to the service stopping).
func (s *Subscription) Lagged() bool {
	s.hub.mu.Lock()
	defer s.hub.mu.Unlock()
	return s.lagged
}

// Publish gives data to every viewer without ever blocking. data is shared: viewers must not modify it.
func (h *Hub) Publish(data []byte) {
	h.mu.Lock()
	defer h.mu.Unlock()
	now := time.Now()
	if !h.at.IsZero() && now.Sub(h.at) > stale {
		h.gop, h.gopBytes, h.past, h.pastSize = nil, 0, nil, 0
	}
	h.at = now
	h.remember(data)
	for s := range h.subs {
		select {
		case s.ch <- data:
		default:
			s.lagged = true
			delete(h.subs, s)
			close(s.ch)
		}
	}
}

// remember follows the tables and keeps the batches since the last video keyframe (marked with the random access
// indicator, which the stabilizer sets, or found in the picture itself for a passthrough service). The batch that holds the keyframe starts the group; the packets before it in
// that batch do no harm to a decoder.
func (h *Hub) remember(data []byte) {
	keyframe := false
	for off := 0; off+ts.PacketSize <= len(data); off += ts.PacketSize {
		p := data[off : off+ts.PacketSize]
		if p[0] != 0x47 {
			continue
		}
		pid := ts.PID(p)
		switch {
		case pid == 0 && ts.PUSI(p):
			if sec := oneSection(p); sec != nil {
				if pat, err := ts.ParsePAT(sec); err == nil {
					for _, pmt := range pat.Programs {
						if pmt != h.pmtPID {
							h.pmtPID, h.pmt, h.video = pmt, nil, nil
						}
						break
					}
					h.pat = append(h.pat[:0], p...)
				}
			}
		case pid == h.pmtPID && pid != 0 && ts.PUSI(p):
			if sec := oneSection(p); sec != nil {
				if pmt, err := ts.ParsePMT(sec); err == nil {
					h.video = map[uint16]byte{}
					for _, es := range pmt.Streams {
						switch es.StreamType {
						case 0x01, 0x02, 0x1B, 0x24:
							h.video[es.PID] = es.StreamType
						}
					}
					h.pmt = append(h.pmt[:0], p...)
				}
			}
		case h.video[pid] != 0 && (ts.RandomAccess(p) || ts.StartsKeyframe(p, h.video[pid])):
			keyframe = true
		}
	}
	switch {
	case keyframe && len(h.gop) > 0 && time.Now().UnixNano() < backlogUntil.Load():
		h.past, h.pastSize = append(h.past, h.gop), h.pastSize+h.gopBytes
		for len(h.past) > 1 && h.pastSize > backlogLimit {
			for _, b := range h.past[0] {
				h.pastSize -= len(b)
			}
			h.past[0] = nil
			h.past = h.past[1:]
		}
		if h.pastSize > backlogLimit { // one group alone is too long
			h.past, h.pastSize = nil, 0
		}
		h.gop, h.gopBytes = [][]byte{data}, len(data)
	case keyframe:
		h.past, h.pastSize = nil, 0
		h.gop, h.gopBytes = append(h.gop[:0], data), len(data)
	case len(h.gop) > 0 && h.gopBytes+len(data) <= gopLimit:
		h.gop, h.gopBytes = append(h.gop, data), h.gopBytes+len(data)
	case len(h.gop) > 0:
		h.gop, h.gopBytes = h.gop[:0], 0 // too long a group: wait for the next keyframe
		h.past, h.pastSize = nil, 0
	}
}

// oneSection returns the PSI section a packet carries whole, or nil when it continues in another packet.
func oneSection(p []byte) []byte {
	off := ts.PayloadOffset(p)
	if off < 0 || off >= ts.PacketSize {
		return nil
	}
	ptr := int(p[off])
	start := off + 1 + ptr
	if start+3 > ts.PacketSize {
		return nil
	}
	sec := p[start:]
	n := 3 + (int(sec[1]&0x0F)<<8 | int(sec[2]))
	if n > len(sec) {
		return nil
	}
	return sec[:n]
}

// Viewers is the number of connected viewers.
func (h *Hub) Viewers() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.subs)
}

// Shutdown ends every viewer and refuses new ones.
func (h *Hub) Shutdown() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.closed = true
	h.gop, h.gopBytes = nil, 0
	for s := range h.subs {
		delete(h.subs, s)
		close(s.ch)
	}
}

// NewHubForTest exposes a hub to other packages' tests.
func NewHubForTest() *Hub { return newHub() }
