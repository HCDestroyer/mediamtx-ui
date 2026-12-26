package uplink

import (
	"encoding/binary"
	"errors"
	"net"
	"syscall"
	"time"
)

const (
	firstWindow = 24.0
	minWindow   = 12.0 // the server confirms them ten by ten
	unsaid      = 20.0 // packets without an answer that mean nothing: a lost confirmation takes ten with it, two may meet
	maxWindow   = 6000.0
	lostKept    = 512
	lossOver    = 64                    // packets the loss is averaged over
	lossFine    = 0.04                  // up to here it goes on growing
	lossFull    = 0.08                  // from here it shrinks
	burst       = 10 * time.Millisecond // how much of its pace a link may take at once
)

// packet is one on its way. Its bytes are kept to send it again by another link if this one dies.
type packet struct {
	seq uint32
	at  time.Time
	b   []byte
	// twice: it was sent before without the flag of the repeated.
	twice bool
}

// repeated says whether the caller sent it before (a flag of its header).
func (p packet) repeated() bool { return p.b[4]&0x04 != 0 }

// link is a path in use. The sender's lock covers it.
type link struct {
	p     Path
	conn  net.Conn
	gone  bool
	ready bool // the server took it
	err   string

	since, heard, tried, asked, kept time.Time

	// window is how many packets it may well have on the way. It grows while they arrive and shrinks when they are lost
	// or start to queue, so it follows what the link really gives.
	window float64
	slow   bool // it met its limit once: from then on it grows little by little
	cut    time.Time
	flight map[uint32]packet
	again  []uint32         // of those on the way, the ones sent more than once
	loss   float64          // 0..1, of its last packets
	lost   [lostKept]uint32 // the last it lost
	nLost  int

	next       time.Time // when the pace lets the next one go
	rtt, least time.Duration
	leastAt    time.Time

	bytes, sent, missed uint64
	got                 uint64 // packets the server said it has
	pastSent, pastMiss  [10]uint64
	ticks               int
	rate                meter
	history             []float64
}

func newLink(p Path) *link {
	return &link{p: p, window: firstWindow, flight: map[uint32]packet{}}
}

func (l *link) close() {
	l.gone = true
	l.shut()
}

func (l *link) shut() {
	if l.conn != nil {
		l.conn.Close()
		l.conn = nil
	}
	l.reset()
}

func (l *link) reset() {
	l.ready, l.slow, l.loss = false, false, 0
	l.window, l.rtt, l.least = firstWindow, 0, 0
	clear(l.flight)
}

func (l *link) write(p []byte) {
	if l.conn != nil {
		_, _ = l.conn.Write(p)
	}
}

func (l *link) send(p packet, now time.Time) {
	l.write(p.b)
	p.at = now
	l.pace(now)
	l.flight[p.seq] = p
	if p.repeated() {
		l.again = append(l.again, p.seq)
	}
	l.bytes += uint64(len(p.b))
	l.sent++
}

// patience is how long the link may be silent before it is left alone. The keepalives come back as steadily as they
// leave, however long the way is.
func (l *link) patience() time.Duration { return 3*keepEvery + min(l.rtt/2, 500*time.Millisecond) }

func (l *link) usable(now time.Time) bool {
	return l.ready && l.p.Use != UseOff && now.Sub(l.heard) < l.patience()
}

func (l *link) room(now time.Time) bool {
	return float64(len(l.flight)) < l.window && now.Add(burst).After(l.next)
}

// pace spreads what the link takes over its round trip: a full window at once would overflow the first small queue on
// the way, even in a link with plenty of room.
func (l *link) pace(now time.Time) {
	gain := 1.25
	if !l.slow {
		gain = 2
	}
	gap := time.Duration(float64(max(l.rtt, 10*time.Millisecond)) / l.window / gain)
	if l.next.Before(now) {
		l.next = now
	}
	l.next = l.next.Add(gap)
}

func (l *link) lostSeq(seq uint32) bool {
	for i := range min(l.nLost, lostKept) {
		if l.lost[i] == seq {
			return true
		}
	}
	return false
}

// acked: the server says which packets came by this link. It returns the repeated ones that did not come while later ones
// did: the receiver would take too long to ask for them again.
func (l *link) acked(p []byte, now time.Time) (lost []packet) {
	busy := float64(len(l.flight)) > l.window/2
	n := 0
	var last time.Time
	clean := false
	for i := 4; i+4 <= len(p); i += 4 {
		seq := binary.BigEndian.Uint32(p[i:])
		if x, ok := l.flight[seq]; ok {
			delete(l.flight, seq)
			if clean = !x.repeated() && !x.twice; clean {
				last = x.at
			}
			n++
		}
	}
	// The server answers as the last of them arrives. Of one that was sent twice, nobody knows which of the two arrived: a
	// long way would seem a very short one, and full all the time.
	if n > 0 && clean {
		l.measure(now.Sub(last), now)
	}
	if !last.IsZero() {
		lost = l.overtaken(last, now)
	}
	l.gave(n, busy)
	return lost
}

// known: the receiver has everything before upTo, which it may say before the server confirms the packets of each link.
func (l *link) known(upTo uint32) {
	busy, n := float64(len(l.flight)) > l.window/2, 0
	for seq := range l.flight {
		if before(seq, upTo) {
			delete(l.flight, seq)
			n++
		}
	}
	l.gave(n, busy)
}

// gave counts what arrived by this link, and lets it take more if it was busy and loses little.
func (l *link) gave(n int, busy bool) {
	l.got += uint64(n)
	for range n {
		l.loss -= l.loss / lossOver
	}
	if !busy || n == 0 || l.loss > lossFine {
		return
	}
	if l.slow {
		// A twentieth more every round trip, or every 100 ms in a shorter one.
		l.window += float64(n) / l.window * max(2, l.window/20) * min(1, float64(l.least)/float64(100*time.Millisecond))
	} else {
		l.window += float64(n)
	}
	l.window = min(l.window, maxWindow)
}

// overtaken takes away the repeated packets that left well before one that has arrived.
func (l *link) overtaken(arrived, now time.Time) (lost []packet) {
	left := l.again[:0]
	for _, seq := range l.again {
		x, ok := l.flight[seq]
		if !ok {
			continue
		}
		if arrived.Sub(x.at) < max(50*time.Millisecond, l.rtt/4) {
			left = append(left, seq)
			continue
		}
		l.failed(seq, now)
		lost = append(lost, x)
	}
	l.again = left
	return lost
}

// missing: the server has not got a packet. One that is still travelling by a long way is not lost.
func (l *link) missing(seq uint32, now time.Time) {
	x, ok := l.flight[seq]
	if !ok || now.Sub(x.at) < l.rtt*5/4 {
		return
	}
	l.failed(seq, now)
}

func (l *link) failed(seq uint32, now time.Time) {
	delete(l.flight, seq)
	l.lost[l.nLost%lostKept] = seq
	l.nLost++
	l.missed++
	// Radio links lose some without being full: only a good part lost says that it is too much for this one.
	if l.loss += (1 - l.loss) / lossOver; l.loss > lossFull {
		l.shrink(1-l.loss/2, now)
	}
}

func (l *link) shrink(by float64, now time.Time) {
	if now.Sub(l.cut) < max(l.rtt, 100*time.Millisecond) {
		return // it is the same setback
	}
	l.cut, l.slow = now, true
	l.window = max(minWindow, l.window*by)
}

// measure takes the time of a round trip. When it grows well over the shortest one, packets are queueing in the link
// (a mobile network keeps seconds of them): it gets fewer before it loses any.
func (l *link) measure(d time.Duration, now time.Time) {
	if d <= 0 || d > 10*time.Second {
		return
	}
	if l.rtt == 0 {
		l.rtt = d
	}
	l.rtt = (7*l.rtt + d) / 8
	if l.least == 0 || d < l.least || now.Sub(l.leastAt) > time.Minute {
		l.least, l.leastAt = d, now
	}
	if !l.slow && d > l.least*5/4+30*time.Millisecond {
		// It begins to queue: what it gives is what fits without that.
		l.slow = true
		l.window = max(minWindow, l.window*float64(l.least)/float64(d))
	}
	if l.rtt > l.least*3/2+80*time.Millisecond {
		l.shrink(0.85, now)
	}
}

// expire forgets the packets that nobody said a word about. They would take the room of others, and all of it in a link
// with little.
func (l *link) expire(now time.Time) {
	old := 500*time.Millisecond + 3*l.rtt
	stale := 0
	for seq, x := range l.flight {
		if now.Sub(x.at) > old {
			delete(l.flight, seq)
			stale++
		}
	}
	l.missed += uint64(stale)
	if float64(stale) > max(l.window/8, unsaid) {
		l.shrink(0.7, now)
	}
}

// tick runs once a second.
func (l *link) tick(now time.Time) {
	l.rate.tick(l.bytes)
	i := l.ticks % len(l.pastSent)
	l.pastSent[i], l.pastMiss[i] = l.sent, l.missed
	if l.ticks++; l.ticks%5 == 0 {
		if l.history = append(l.history, l.rate.mbps()); len(l.history) > maxHistory {
			l.history = append(l.history[:0], l.history[1:]...)
		}
	}
}

// lossPct is the share it lost of what it took in the last ten seconds.
func (l *link) lossPct() float64 {
	if l.ticks == 0 {
		return 0
	}
	old := 0
	if l.ticks >= len(l.pastSent) {
		old = l.ticks % len(l.pastSent)
	}
	sent, missed := l.sent-l.pastSent[old], l.missed-l.pastMiss[old]
	if l.ticks < len(l.pastSent) {
		sent, missed = l.sent, l.missed
	}
	if sent == 0 {
		return 0
	}
	return min(100, 100*float64(missed)/float64(sent))
}

// meter is the rate of the last seconds.
type meter struct {
	prev   uint64
	recent [4]uint64
	n      int
}

func (m *meter) tick(total uint64) {
	m.recent[m.n%len(m.recent)] = total - m.prev
	m.prev = total
	m.n++
}

func (m *meter) mbps() float64 {
	var sum uint64
	for _, b := range m.recent {
		sum += b
	}
	return float64(sum) * 8 / 1e6 / float64(max(1, min(m.n, len(m.recent))))
}

// refused says whether nobody listens there now: the next packet may find somebody.
func refused(err error) bool {
	return errors.Is(err, syscall.ECONNREFUSED) || errors.Is(err, errPortUnreachable)
}
