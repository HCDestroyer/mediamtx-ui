package media

import (
	"time"

	"nodo/agent/internal/ts"
)

// pacer smooths a transport stream that arrives in bursts into one that leaves at the rate its own clock says. It
// reads the PCR (the stream's clock, 27 MHz) of the PCR PID, gives every packet a position on that clock by
// interpolating between two PCRs, and releases it at that position plus a fixed delay. The offset between the
// stream's clock and ours is the smallest (arrival - PCR time) seen in the last few seconds, so a source whose clock
// runs a little fast or slow is followed instead of overflowing or starving the buffer. This is what Astra calls
// "sync" on a UDP output.
type pacer struct {
	delay time.Duration

	epoch  time.Time // arrival of the first packet; every time below is seconds since then
	pcrPID int       // -1 until a PCR is seen

	pending []paced // packets after the last PCR, waiting for the next one to learn their time
	ready   []paced // timed, in release order
	head    int

	haveLast bool
	lastPCR  float64 // seconds on the stream clock
	lastSeen time.Time

	window []sample // (arrival seconds, arrival - pcr) of the last few seconds

	// Rate shaping, used instead of the PCR clock when the address gives a rate (#rate=) or, with measure set, when
	// the stream has no PCR: packets leave one packet time apart at that rate. The lag it may build is bounded by
	// shapeMaxLag, so a wrong rate costs a little latency and never an unbounded queue.
	rate    float64 // bytes per second; 0 = none
	measure bool    // measure the delivery rate when there is no PCR and no explicit rate
	free    float64 // earliest time the next packet may leave
	mWin    []mark  // bytes that arrived over the last measureWindow seconds
	mBytes  int
	early   uint64 // packets released ahead of schedule because the backlog passed its bound

	// Burst cap. Packets that arrive late (after a stall of the source, a whole HLS segment at once, a jump of the
	// clock) are already due and would all leave in the same tick: tens of Mbps for a fraction of a second, which
	// overflows the buffer of a modulator whose carrier is near its capacity and corrupts every program on it. The
	// release rate is held to a multiple of the stream's average rate instead, so the backlog drains smoothly.
	avgWin   []mark  // bytes pushed over the last pacerWindow seconds
	avgBytes int
	credit   float64 // bytes that may still leave now
	lastPop  float64 // seconds since epoch of the previous pop; -1 before the first
	capped   uint64  // ticks in which the cap held packets back
}

// mark is a batch of bytes that arrived at a time (seconds since epoch).
type mark struct {
	at float64
	n  int
}

type paced struct {
	at float64 // release time, seconds since epoch
	p  [ts.PacketSize]byte
}

type sample struct{ arrival, offset float64 }

const (
	pacerWindow    = 10.0 // seconds of history for the clock offset
	pacerMaxGap    = 2.0  // seconds of stream clock between two PCRs before it counts as a discontinuity
	pacerGiveUp    = 2 * time.Second
	pacerMaxQueued = 200000 // packets (~37 MB); beyond this the pacer drops the oldest to stay bounded
	// pacerMaxAhead is how far past its delay the backlog may grow (a clock running slower than ours) before the
	// excess is let out at once instead of waiting.
	pacerMaxAhead = 500 * time.Millisecond
	// shapeMaxLag bounds the lag of the rate shaper, and measureWindow is the history its measured rate comes from.
	shapeMaxLag   = 300 * time.Millisecond
	measureWindow = 2.0
	// burstFactor is the release rate allowed over the stream's average; past burstLate seconds behind schedule the
	// backlog may drain at burstCatchUp times the average so the latency does not keep growing. burstSlack is how
	// many seconds of release at the capped rate may accumulate while nothing is due, and burstMinHistory how much
	// history the average needs before the cap applies.
	burstFactor     = 1.5
	burstCatchUp    = 2.5
	burstLate       = 2.0
	burstSlack      = 0.005
	burstMinHistory = 2.0
)

func newPacer(delay time.Duration) *pacer { return &pacer{delay: delay, pcrPID: -1, lastPop: -1} }

// newRatePacer paces at a fixed rate in kbps (0 follows the stream's PCR). With measure, a stream without PCR is
// paced at the rate it has been arriving at.
func newRatePacer(delay time.Duration, kbps int, measure bool) *pacer {
	z := newPacer(delay)
	z.rate = float64(kbps) * 1000 / 8
	z.measure = measure
	return z
}

// shape schedules a packet that arrived at arrival (seconds) on the rate clock. rate <= 0 means unknown: the packet
// leaves at once.
func (z *pacer) shape(arrival float64, rate float64) float64 {
	if rate <= 0 {
		return arrival
	}
	at := max(arrival, z.free)
	if lag := shapeMaxLag.Seconds(); at > arrival+lag {
		at = arrival + lag // the rate is too low for what arrives: never build more lag than this
	}
	z.free = at + ts.PacketSize/rate
	return at
}

// measured returns the delivery rate of the last measureWindow seconds (0 until a full second of history).
func (z *pacer) measured(arrival float64, n int) float64 {
	z.mWin = append(z.mWin, mark{arrival, n})
	z.mBytes += n
	for len(z.mWin) > 0 && arrival-z.mWin[0].at > measureWindow {
		z.mBytes -= z.mWin[0].n
		z.mWin = z.mWin[1:]
	}
	if span := arrival - z.mWin[0].at; span >= 1 {
		return float64(z.mBytes) / span
	}
	return 0
}

// push takes a batch of whole packets that arrived at now.
func (z *pacer) push(batch []byte, now time.Time) {
	if z.epoch.IsZero() {
		z.epoch = now
		z.lastSeen = now
	}
	arrival := now.Sub(z.epoch).Seconds()
	z.avgWin = append(z.avgWin, mark{arrival, len(batch)})
	z.avgBytes += len(batch)
	for len(z.avgWin) > 1 && arrival-z.avgWin[0].at > pacerWindow {
		z.avgBytes -= z.avgWin[0].n
		z.avgWin = z.avgWin[1:]
	}
	measured := 0.0
	if z.measure && z.rate <= 0 {
		measured = z.measured(arrival, len(batch))
	}
	for off := 0; off+ts.PacketSize <= len(batch); off += ts.PacketSize {
		var pk paced
		copy(pk.p[:], batch[off:off+ts.PacketSize])
		pcr, has := ts.PCR(pk.p[:])
		if z.rate > 0 {
			z.enqueue(pk, z.shape(arrival, z.rate)+z.delay.Seconds())
			continue
		}
		if has && z.pcrPID < 0 {
			z.pcrPID = int(ts.PID(pk.p[:]))
		}
		if z.pcrPID < 0 {
			// No clock found yet (or none exists): without a measured rate the stream goes through untouched,
			// never held back.
			z.enqueue(pk, z.shape(arrival, measured))
			continue
		}
		if !has || int(ts.PID(pk.p[:])) != z.pcrPID {
			z.pending = append(z.pending, pk)
			continue
		}
		z.lastSeen = now
		t := float64(pcr) / 27e6
		if z.haveLast && (t < z.lastPCR || t-z.lastPCR > pacerMaxGap) {
			z.reset(arrival) // the clock jumped: start over, releasing what is waiting as it is
		}
		z.window = append(z.window, sample{arrival, arrival - t})
		for len(z.window) > 0 && arrival-z.window[0].arrival > pacerWindow {
			z.window = z.window[1:]
		}
		offset := z.window[0].offset
		for _, s := range z.window {
			if s.offset < offset {
				offset = s.offset
			}
		}
		release := func(clock float64) float64 { return clock + offset + z.delay.Seconds() }
		n := len(z.pending)
		for j := range z.pending {
			clock := t
			if z.haveLast {
				clock = z.lastPCR + (t-z.lastPCR)*float64(j+1)/float64(n+1)
			}
			z.enqueue(z.pending[j], release(clock))
		}
		z.pending = z.pending[:0]
		z.enqueue(pk, release(t))
		z.haveLast, z.lastPCR = true, t
	}
	// The clock stopped: do not hold the stream back for a PCR that is not coming; look for one again.
	if len(z.pending) > 0 && now.Sub(z.lastSeen) > pacerGiveUp {
		z.pcrPID = -1
		z.haveLast = false
		for _, pk := range z.pending {
			z.enqueue(pk, arrival)
		}
		z.pending = z.pending[:0]
	}
	if over := len(z.ready) - z.head - pacerMaxQueued; over > 0 {
		z.head += over
	}
}

// reset forgets the clock after a discontinuity; the packets still waiting for a time leave at once.
func (z *pacer) reset(arrival float64) {
	for _, pk := range z.pending {
		z.enqueue(pk, arrival)
	}
	z.pending = z.pending[:0]
	z.haveLast = false
	z.window = z.window[:0]
}

// enqueue adds a packet to leave at time at (seconds since epoch). The queue stays in release order: a packet is
// never scheduled before the one ahead of it.
func (z *pacer) enqueue(pk paced, at float64) {
	if n := len(z.ready); n > z.head && at < z.ready[n-1].at {
		at = z.ready[n-1].at
	}
	pk.at = at
	z.ready = append(z.ready, pk)
}

// averageRate is the stream's average arrival rate in bytes per second, 0 while there is too little history.
func (z *pacer) averageRate() float64 {
	if len(z.avgWin) < 2 {
		return 0
	}
	span := z.avgWin[len(z.avgWin)-1].at - z.avgWin[0].at
	if span < burstMinHistory {
		return 0
	}
	return float64(z.avgBytes) / span
}

// pop returns the packets due at now, appended to dst. No more leaves than the burst cap allows.
func (z *pacer) pop(dst []byte, now time.Time) []byte {
	t := now.Sub(z.epoch).Seconds()
	limit := -1.0 // bytes that may leave in this call; negative means no cap
	if avg := z.averageRate(); avg > 0 && z.lastPop >= 0 {
		factor := burstFactor
		if z.head < len(z.ready) && t-z.ready[z.head].at > burstLate {
			factor = burstCatchUp
		}
		rate := avg * factor
		// What this call may send: the time since the last one at the capped rate, plus at most burstSlack of
		// unused allowance carried over (so a slow caller is not starved and a fast one cannot save up a burst).
		z.credit = min(z.credit, rate*burstSlack+ts.PacketSize) + rate*max(t-z.lastPop, 0)
		limit = z.credit
	}
	z.lastPop = t
	sent := 0.0
	room := func() bool { return limit < 0 || sent+ts.PacketSize <= limit }
	held := false
	// A clock that runs slower than ours would let the backlog grow without end: past its bound the excess leaves
	// ahead of time (it is sent, not dropped, so the stream stays whole).
	bound := z.delay.Seconds() + pacerMaxAhead.Seconds()
	for z.head < len(z.ready) && z.ready[len(z.ready)-1].at-t > bound {
		if !room() {
			held = true
			break
		}
		dst = append(dst, z.ready[z.head].p[:]...)
		z.head++
		z.early++
		sent += ts.PacketSize
	}
	for z.head < len(z.ready) && z.ready[z.head].at <= t {
		if !room() {
			held = true
			break
		}
		dst = append(dst, z.ready[z.head].p[:]...)
		z.head++
		sent += ts.PacketSize
	}
	if limit >= 0 {
		z.credit -= sent
	}
	if held {
		z.capped++
	}
	if z.head > 4096 && z.head*2 > len(z.ready) {
		z.ready = append(z.ready[:0], z.ready[z.head:]...)
		z.head = 0
	}
	return dst
}

// queued is the number of packets waiting to leave.
func (z *pacer) queued() int { return len(z.ready) - z.head + len(z.pending) }
