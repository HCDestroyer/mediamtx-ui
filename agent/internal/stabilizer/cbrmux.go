package stabilizer

import (
	"fmt"
	"math"
	"time"

	"nodo/agent/internal/ts"
)

// A constant bitrate output is a sequence of packet slots at a fixed rate. Padding the stream with null packets
// whenever it runs short is not enough: a large picture arrives above the rate, its packets go out ahead of their
// place and every PCR inside it lands tens of milliseconds away from where a modulator expects it, which some of
// them answer by freezing. cbrMux schedules the stream instead:
//
//   - each packet gets the time it should be sent at by the source's own clock, interpolated between the PCRs around
//     it (ISO/IEC 13818-1, 2.4.2.2), and leaves the first free slot after that time plus muxDelay;
//   - the delay gives room to spread a burst over the slots after it and to see the next PCR before the packets
//     before it are due;
//   - every PCR is rewritten with the time of the slot it leaves in, so the clock in the output is exact for the
//     position of each packet, and a PCR-only packet fills a slot when the source carries them too far apart;
//   - the output clock runs on the system clock and follows the source's slowly (a few parts per million, within
//     the drift a decoder must accept), so it keeps the pictures' timestamps in step.
//
// A source whose clock does not keep time with its arrival (a file looped faster than its clock) cannot be
// scheduled by it: its packets go out in arrival order with their own PCR, as before.

const (
	clockHz       = 27_000_000
	muxDelay      = 200 * time.Millisecond
	pcrMaxGap     = 35 * time.Millisecond  // DVB asks for a PCR at least every 40 ms
	clockLost     = time.Second            // farther than this between arrival and clock: the source jumped
	clockBack     = 300 * time.Millisecond // a step back this small is a glitch of the same clock, not a new one
	followTime    = 1000.0                 // seconds; the clock corrects an error by 1/followTime of it per second
	maxFreq       = 30e-6                  // the output clock stays within 30 ppm of the system clock
	maxSlew       = 2e-9                   // and changes by at most 0.054 Hz per second (ISO allows 0.075)
	fastSlew      = 1e-7                   // except while a new time base settles, when the decoder is just locking
	settleTime    = 2 * time.Minute
	jumpsToGiveUp = 3 // jumps of the source clock within jumpWindow before playing by arrival
	jumpWindow    = time.Minute
	unclockedFor  = time.Minute
	maxQueue      = 2 * time.Second // more than this waiting means the stream does not fit the rate
)

var (
	muxDelayTicks = ticks(muxDelay)
	pcrGapTicks   = ticks(pcrMaxGap)
	lostTicks     = ticks(clockLost)
	backTicks     = ticks(clockBack)
)

func ticks(d time.Duration) float64 { return d.Seconds() * clockHz }

type muxEntry struct {
	p     [ts.PacketSize]byte
	t     float64 // when the source clock says this packet is due, in ticks of its epoch
	known bool    // t is set (from the PCRs on both sides of the packet)
	epoch int
	timed bool // scheduled by the clock; untimed packets go out in the next free slot
	pcr   bool // carries the program's PCR
}

type cbrMux struct {
	q    []muxEntry // waiting packets, oldest first, from q[head]
	head int
	seq  uint64 // sequence number of q[head]
	psi  [][ts.PacketSize]byte

	// The source clock: the last PCR of the program seen, and the packet that carried it.
	anchored   bool
	anchorSeq  uint64
	anchorRaw  uint64
	anchorT    float64
	perPacket  float64 // ticks per packet in the last PCR interval; 0 while unknown
	epoch      int     // a new one starts at each jump of the source clock
	jumps      []time.Time
	unclocked  time.Time // play by arrival until then
	errAvg     float64   // output clock minus source clock at the arrival of each PCR
	errSamples int

	// The output clock, in ticks of the epoch being played.
	running    bool
	curEpoch   int
	epochStart time.Time
	clock      float64
	freq       float64
	lastPCR    float64 // output clock of the last PCR sent
	needDisc   bool    // the next PCR sent starts a new time base
	ccPCR      byte    // continuity counter of the last packet sent on the PCR PID
	sentPCR    bool    // a packet of the PCR PID has gone out, so a PCR-only packet can repeat its counter
	lastRun    time.Time

	Overflow uint64 // packets sent above the rate because too many were waiting
	Jumps    uint64 // new time bases started because the source's clock stepped
	JumpWhy  string // why the last one started, for the log
}

func (m *cbrMux) waiting() int { return len(m.q) - m.head }

// addPSI queues tables, which have no time of their own: they take the next free slot.
func (m *cbrMux) addPSI(p []byte) {
	var b [ts.PacketSize]byte
	copy(b[:], p)
	m.psi = append(m.psi, b)
}

// add queues a packet of the stream. pcrPID tells that it is on the PID that carries the program's clock.
func (m *cbrMux) add(p []byte, pcrPID bool, now time.Time) {
	if len(m.q) == cap(m.q) && m.head > 0 && m.head >= len(m.q)/2 {
		n := copy(m.q, m.q[m.head:])
		m.q = m.q[:n]
		m.head = 0
	}
	m.q = append(m.q, muxEntry{})
	e := &m.q[len(m.q)-1]
	copy(e.p[:], p)
	seq := m.seq + uint64(len(m.q)-1-m.head)
	clocked := now.After(m.unclocked)
	e.epoch = m.epoch
	e.timed = clocked && m.anchored
	if !clocked {
		return
	}
	raw, ok := uint64(0), false
	if pcrPID {
		raw, ok = ts.PCR(e.p[:])
	}
	if !ok {
		return
	}
	e.pcr = true
	if m.anchored {
		step := ts.PCRStep(m.anchorRaw, raw) * clockHz
		if step > -backTicks && step < lostTicks {
			// A small step back (some packagers repeat a few milliseconds at a segment boundary) is the same clock:
			// the output's stays continuous and those packets simply leave a little early.
			t := m.anchorT + step
			pace := 0.0
			if step > 0 {
				m.perPacket = step / float64(seq-m.anchorSeq)
				pace = m.perPacket
			}
			// The packets between the two PCRs arrive at an even pace between them.
			for i := len(m.q) - 2; i >= m.head; i-- {
				s := m.seq + uint64(i-m.head)
				if s <= m.anchorSeq || m.q[i].epoch != m.epoch {
					break
				}
				m.q[i].t, m.q[i].known = m.anchorT+float64(s-m.anchorSeq)*pace, true
			}
			e.t, e.known, e.timed = t, true, true
			m.anchorSeq, m.anchorRaw, m.anchorT = seq, raw, t
			if m.running && m.curEpoch == m.epoch {
				err := m.clock - t
				if math.Abs(err) > lostTicks {
					// The source's clock and its arrival parted: start again from here.
					m.jump(e, seq, raw, now, fmt.Sprintf("la entrada llega %.0f ms fuera de su reloj", -err/27e3))
					return
				}
				m.errSamples++
				w := 0.02
				if m.errSamples < 50 {
					w = 1 / float64(m.errSamples)
				}
				m.errAvg += (err - m.errAvg) * w
			}
			return
		}
		m.jump(e, seq, raw, now, fmt.Sprintf("el PCR de la entrada saltó %+.0f ms", step/27e3))
		return
	}
	m.anchored = true
	m.epoch++
	e.epoch, e.t, e.known, e.timed = m.epoch, float64(raw), true, true
	m.anchorSeq, m.anchorRaw, m.anchorT, m.perPacket = seq, raw, float64(raw), 0
}

// jump starts a new epoch at entry e: the source clock stepped (a discontinuity, a switch of input or a source that
// stalled and came back).
func (m *cbrMux) jump(e *muxEntry, seq, raw uint64, now time.Time, why string) {
	m.Jumps++
	m.JumpWhy = why
	m.epoch++
	e.epoch, e.t, e.known, e.timed = m.epoch, float64(raw), true, true
	m.anchorSeq, m.anchorRaw, m.anchorT, m.perPacket = seq, raw, float64(raw), 0
	keep := m.jumps[:0]
	for _, t := range m.jumps {
		if now.Sub(t) < jumpWindow {
			keep = append(keep, t)
		}
	}
	m.jumps = append(keep, now)
	if len(m.jumps) >= jumpsToGiveUp {
		// The clock does not keep time with the arrival: play by arrival for a while.
		m.unclocked = now.Add(unclockedFor)
		m.jumps = m.jumps[:0]
		m.anchored, m.running = false, false
		for i := m.head; i < len(m.q); i++ {
			m.q[i].timed = false
		}
	}
}

// due says when the head of the queue can leave, and false if it cannot yet.
func (m *cbrMux) due(e *muxEntry) bool {
	if !e.timed {
		return true
	}
	if !m.running || e.epoch != m.curEpoch {
		if !e.known {
			return true // packets left over from an epoch that ended: no clock to wait for
		}
		// A new time base: it starts muxDelay from now, so the packets after this one have their delay too.
		m.running, m.curEpoch, m.clock, m.epochStart = true, e.epoch, e.t, m.lastRun
		m.needDisc, m.errAvg, m.errSamples = true, 0, 0
		m.lastPCR = m.clock - muxDelayTicks
	}
	t := e.t
	if !e.known {
		if m.perPacket <= 0 || e.epoch != m.epoch {
			return true
		}
		t = m.anchorT + float64(m.seq-m.anchorSeq)*m.perPacket // the next PCR is late: assume the same pace
	}
	return m.clock >= t+muxDelayTicks
}

// run fills `slots` slots with what is due and nulls, advancing the output clock by slotTicks each.
func (s *Stabilizer) runMux(slots uint64, slotTicks float64, now time.Time, emit func([]byte)) {
	m := s.mux
	if !m.lastRun.IsZero() && m.running {
		dt := now.Sub(m.lastRun).Seconds()
		target := math.Max(-maxFreq, math.Min(maxFreq, -m.errAvg/clockHz/followTime))
		step := maxSlew * dt
		if now.Sub(m.epochStart) < settleTime {
			step = fastSlew * dt
		}
		m.freq += math.Max(-step, math.Min(step, target-m.freq))
	}
	m.lastRun = now
	null := ts.NullPacket()
	for ; slots > 0; slots-- {
		if m.running {
			m.clock += slotTicks * (1 + m.freq)
		}
		switch {
		case m.running && m.sentPCR && m.clock-muxDelayTicks-m.lastPCR >= pcrGapTicks:
			// The clock is due before anything else, even in the middle of a burst.
			p := ts.PCRPacket(s.pcrOut, m.ccPCR, m.stamp())
			if m.needDisc {
				ts.SetDiscontinuity(p)
				m.needDisc = false
			}
			s.NullPackets++ // padding, as far as the measured rate is concerned
			s.send(p, emit)
		case len(m.psi) > 0:
			s.send(m.psi[0][:], emit)
			m.psi = m.psi[1:]
		case m.waiting() > 0 && m.due(&m.q[m.head]):
			s.muxSend(emit)
		default:
			s.NullPackets++
			s.send(null, emit)
		}
	}
	// A stream above the rate must not pile up without end: what does not fit goes out now, as it did before.
	limit := int(maxQueue.Seconds() * clockHz / slotTicks)
	for m.waiting() > limit {
		m.Overflow++
		s.muxSend(emit)
	}
	if len(m.psi) == 0 && cap(m.psi) > 64 {
		m.psi = nil
	}
}

// stamp is the PCR for the slot being filled. The clock runs muxDelay ahead so a packet sent on time carries the
// clock it had at the source.
func (m *cbrMux) stamp() uint64 {
	m.lastPCR = m.clock - muxDelayTicks
	v := math.Mod(m.lastPCR, float64(ts.PCRWrap))
	if v < 0 {
		v += float64(ts.PCRWrap)
	}
	return uint64(v)
}

// muxSend sends the head of the queue.
func (s *Stabilizer) muxSend(emit func([]byte)) {
	m := s.mux
	e := &m.q[m.head]
	p := e.p[:]
	if e.pcr && e.timed && m.running && e.epoch == m.curEpoch {
		ts.SetPCR(p, m.stamp())
		p[5] &^= 0x80 // the output clock is continuous unless it starts a new time base here
		if m.needDisc {
			ts.SetDiscontinuity(p)
			m.needDisc = false
		}
	}
	if ts.PID(p) == s.pcrOut {
		m.ccPCR, m.sentPCR = ts.CC(p), true
	}
	s.send(p, emit)
	m.head++
	m.seq++
	if m.head == len(m.q) {
		m.q, m.head = m.q[:0], 0
	}
}

// CBRJumps returns how many new time bases the constant rate started and why the last one did.
func (s *Stabilizer) CBRJumps() (uint64, string) {
	if s.mux == nil {
		return 0, ""
	}
	return s.mux.Jumps, s.mux.JumpWhy
}

// CBRByArrival tells that the constant rate is sending the stream in arrival order with its own PCR, because the
// source's clock did not keep time with its arrival.
func (s *Stabilizer) CBRByArrival(now time.Time) bool {
	return s.mux != nil && now.Before(s.mux.unclocked)
}

// flushMux sends everything waiting, when the constant rate is turned off.
func (s *Stabilizer) flushMux(emit func([]byte)) {
	m := s.mux
	for _, p := range m.psi {
		s.send(p[:], emit)
	}
	for m.waiting() > 0 {
		s.muxSend(emit)
	}
	s.mux = nil
}
