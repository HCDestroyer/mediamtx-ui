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
)

func newPacer(delay time.Duration) *pacer { return &pacer{delay: delay, pcrPID: -1} }

// push takes a batch of whole packets that arrived at now.
func (z *pacer) push(batch []byte, now time.Time) {
	if z.epoch.IsZero() {
		z.epoch = now
		z.lastSeen = now
	}
	arrival := now.Sub(z.epoch).Seconds()
	for off := 0; off+ts.PacketSize <= len(batch); off += ts.PacketSize {
		var pk paced
		copy(pk.p[:], batch[off:off+ts.PacketSize])
		pcr, has := ts.PCR(pk.p[:])
		if has && z.pcrPID < 0 {
			z.pcrPID = int(ts.PID(pk.p[:]))
		}
		if z.pcrPID < 0 {
			// No clock found yet (or none exists): the stream goes through untouched, never held back.
			z.enqueue(pk, arrival)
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

// pop returns the packets due at now, appended to dst.
func (z *pacer) pop(dst []byte, now time.Time) []byte {
	t := now.Sub(z.epoch).Seconds()
	for z.head < len(z.ready) && z.ready[z.head].at <= t {
		dst = append(dst, z.ready[z.head].p[:]...)
		z.head++
	}
	if z.head > 4096 && z.head*2 > len(z.ready) {
		z.ready = append(z.ready[:0], z.ready[z.head:]...)
		z.head = 0
	}
	return dst
}

// queued is the number of packets waiting to leave.
func (z *pacer) queued() int { return len(z.ready) - z.head + len(z.pending) }
