package service

import (
	"time"

	"nodo/agent/internal/ts"
)

// A playout buffer sits between an input and the stabilizer. It delays the stream by about Target and plays it back
// on the stream's own clock (its PCR), so a source that stalls for less than Target (an HLS playlist being fetched
// again, a TCP reconnect, a route flap) never reaches the outputs: they keep receiving the stream at its real pace
// while the buffer empties, and it refills when the source comes back. A stream without PCR is played at the rate
// the input has been delivering. Playing a variable-bitrate stream at a constant byte rate would put its clock up
// to a second off at every heavy picture, which a modulator shows as a freeze.
//
// Every input has one. Only the active input's buffer is played; the others are trimmed to Target, so a backup is
// ready with a full buffer when a failover happens.

const (
	// minBuffer and maxBuffer bound the configurable delay.
	minBuffer = 500 * time.Millisecond
	maxBuffer = 30 * time.Second
	// rateSpan is how much history the delivery rate is measured over.
	rateSpan = 10
	// maxTrim is how much the playback rate may deviate from the measured rate to steer the fill towards Target.
	// It is kept very small because the PCR values inside the stream are not rewritten.
	maxTrim = 0.005
)

type playItem struct {
	data []byte
	at   time.Time
	// program, when set, is the structure the stream took from this item on.
	program *ts.Program
}

type playout struct {
	target time.Duration

	items []playItem
	off   int // bytes of items[0] already played
	fill  int // bytes waiting

	// delivery rate: bytes per whole second, newest last
	buckets [rateSpan]int
	bsec    [rateSpan]int64
	first   time.Time
	rate    float64 // bytes/s, frozen while the source is silent
	lastIn  time.Time

	playing  bool
	credit   float64
	lastPlay time.Time

	// Playing by the stream's clock (pcrPID >= 0). vclock is how much stream time has been played since playback
	// started, in seconds; streamT is the stream time of the last PCR played on that scale.
	pcrPID    int
	pcrSeenAt time.Time // when a PCR of pcrPID last arrived; without one for pcrLost, the stream is played by rate
	// The clock is used only while it keeps time with the arrival (clockOK): a source pushed faster or slower than
	// its own clock (a looped file) would empty or overflow the buffer. Bursts (whole HLS segments) move the stream
	// time ahead of the arrival and back; a wrong clock moves it away for good.
	clockOK   bool
	clkStart  time.Time
	clkStream float64
	clkLast   uint64
	clkHave   bool
	anchored  bool
	lastPCR   uint64
	streamT   float64
	vclock    float64

	// counters for the status view
	underruns uint64
	dropped   uint64 // bytes discarded because the buffer grew far past its target
}

const (
	// pcrLost is how long a stream may go without a PCR before it is played by rate instead.
	pcrLost = 2 * time.Second
	// maxPCRStep is the largest forward step between two PCRs taken as the same clock; a bigger one, or a step
	// back, is a discontinuity (a new source behind the same input) and playback goes on from where it is.
	maxPCRStep = 1.0
	// clockTrim is how much faster or slower the stream's clock is played while the fill is far from its target
	// (0.1 %: a 10 s buffer 5 s off comes back in about 80 minutes, which a decoder follows without noticing).
	clockTrim = 0.001
	// clockSlack is how far the stream time may run from the arrival, on top of the target, before the clock is
	// not trusted; clockCheck is how long it must then keep time again to be trusted back.
	clockSlack = 4 * time.Second
	clockCheck = 30 * time.Second
)

func newPlayout(target time.Duration) *playout { return &playout{target: target, pcrPID: -1} }

// push stores a copy of data. program, when not nil, travels with it.
func (p *playout) push(data []byte, now time.Time, program *ts.Program) {
	if len(data) == 0 {
		return
	}
	buf := getChunk(data)
	if len(buf) == 0 {
		buf = append([]byte(nil), data...)
	}
	p.watchPCR(buf, now)
	p.items = append(p.items, playItem{data: buf, at: now, program: program})
	p.fill += len(buf)
	p.lastIn = now
	if p.first.IsZero() {
		p.first = now
	}
	sec := now.Unix()
	i := sec % rateSpan
	if p.bsec[i] != sec {
		p.bsec[i], p.buckets[i] = sec, 0
	}
	p.buckets[i] += len(buf)
	p.measure(now)
	// An input that is not being played keeps only the last Target, and nothing may grow without bound.
	limit := p.target + p.target/5
	if p.playing {
		limit = 3 * p.target
	}
	p.trim(now, limit)
}

// watchPCR finds the stream's clock and notices when it goes away.
func (p *playout) watchPCR(data []byte, now time.Time) {
	for off := 0; off+ts.PacketSize <= len(data); off += ts.PacketSize {
		pk := data[off : off+ts.PacketSize]
		if p.pcrPID >= 0 && int(ts.PID(pk)) != p.pcrPID {
			continue
		}
		if pcr, ok := ts.PCR(pk); ok {
			if p.pcrPID < 0 {
				p.pcrPID = int(ts.PID(pk))
				p.anchored, p.clkHave, p.clkStart, p.clkStream = false, false, now, 0
				p.clockOK = true // trusted until it proves wrong
			}
			p.pcrSeenAt = now
			if p.clkHave {
				if d := ts.PCRStep(p.clkLast, pcr); d >= 0 && d <= maxPCRStep {
					p.clkStream += d
				}
			}
			p.clkLast, p.clkHave = pcr, true
		}
	}
	if p.pcrPID >= 0 && now.Sub(p.pcrSeenAt) > pcrLost {
		p.pcrPID = -1 // the clock went away: play by rate until one shows up again
		p.setClockOK(false)
		return
	}
	if p.pcrPID >= 0 {
		el := now.Sub(p.clkStart)
		off := time.Duration(p.clkStream*float64(time.Second)) - el
		bound := p.target + clockSlack
		switch {
		case p.clockOK && (off > bound || off < -bound):
			p.setClockOK(false)
			p.clkStart, p.clkStream = now, 0
		case !p.clockOK && el >= clockCheck:
			p.setClockOK(off <= bound/2 && off >= -bound/2)
			p.clkStart, p.clkStream = now, 0
		}
	}
}

func (p *playout) setClockOK(ok bool) {
	if ok != p.clockOK {
		p.clockOK, p.anchored, p.credit = ok, false, 0
	}
}

// measure updates the delivery rate while data is arriving. Seconds without any data are left out: they are an
// outage, not a slow source, and counting them would make the playback run slow for the next ten seconds, which is
// exactly what a modulator downstream must not see.
func (p *playout) measure(now time.Time) {
	sec := now.Unix()
	first := p.first.Unix()
	has := func(s int64) bool {
		i := s % rateSpan
		return p.bsec[i] == s && p.buckets[i] > 0
	}
	total, covered, allTotal, allCovered := 0, 0, 0, 0
	for s := max(sec-rateSpan+1, first+1); s < sec; s++ { // whole seconds only
		if !has(s) {
			continue
		}
		b := p.buckets[s%rateSpan]
		allTotal += b
		allCovered++
		// The seconds on either side of an outage are partial (the data started or stopped part way through), so
		// they would read low. They are left out while enough full seconds remain.
		if (s-1 > first && !has(s-1)) || (s+1 < sec && !has(s+1)) {
			continue
		}
		total += b
		covered++
	}
	if covered == 0 { // a source that is always sparse has no full seconds: use what there is
		total, covered = allTotal, allCovered
	}
	if covered >= 1 {
		p.rate = float64(total) / float64(covered)
	}
}

// trim drops the oldest data while it is older than limit.
func (p *playout) trim(now time.Time, limit time.Duration) {
	for len(p.items) > 1 && now.Sub(p.items[0].at) > limit {
		it := p.items[0]
		drop := len(it.data) - p.off
		p.fill -= drop
		if p.playing {
			p.dropped += uint64(drop)
		}
		// The structure announced by a dropped item still applies to what follows.
		if it.program != nil && p.items[1].program == nil {
			p.items[1].program = it.program
		}
		putChunk(it.data)
		p.items[0] = playItem{}
		p.items = p.items[1:]
		p.off = 0
	}
}

// fillDuration is how much playing time is waiting.
func (p *playout) fillDuration() time.Duration {
	if p.rate <= 0 {
		return 0
	}
	return time.Duration(float64(p.fill) / p.rate * float64(time.Second))
}

// reset empties the buffer and stops playing.
func (p *playout) reset() {
	for _, it := range p.items {
		putChunk(it.data)
	}
	p.items, p.off, p.fill = nil, 0, 0
	p.playing, p.credit = false, 0
	p.anchored = false
}

// start begins playing at now when enough is waiting.
func (p *playout) ready(now time.Time, wait time.Duration) bool {
	return len(p.items) > 0 && p.rate > 0 && now.Sub(p.items[0].at) >= wait
}

// pull plays what is due at now: it calls play with consecutive slices (whole packets only) and the structure that
// applies from the first of them. The slices are valid only during the call.
func (p *playout) pull(now time.Time, play func(data []byte, program *ts.Program)) {
	if !p.playing {
		wait := p.target
		if p.underruns > 0 && p.fill > 0 {
			wait = p.target / 2 // after a stall, resume sooner than the first time
		}
		if !p.ready(now, wait) {
			return
		}
		p.playing, p.credit, p.lastPlay = true, 0, now
		p.anchored, p.vclock = false, 0
		return
	}
	dt := now.Sub(p.lastPlay)
	p.lastPlay = now
	if dt > 200*time.Millisecond {
		dt = 200 * time.Millisecond
	}
	// Steer the fill towards the target by a hair: faster when it is high, slower when low.
	trim := 0.0
	if p.target > 0 && p.rate > 0 {
		trim = float64(p.fillDuration()-p.target) / float64(p.target)
		trim = max(-1, min(1, trim)) * maxTrim
	}
	if p.pcrPID >= 0 && p.clockOK {
		// On the stream's clock the fill swings by a whole segment with HLS, and every correction changes the pace
		// of the clock a decoder locks to: only steer when the fill is far from its target, and gently.
		trim = 0
		if p.target > 0 && p.rate > 0 {
			switch off := p.fillDuration() - p.target; {
			case off > p.target/2:
				trim = clockTrim
			case off < -p.target/2:
				trim = -clockTrim
			}
		}
		p.vclock += dt.Seconds() * (1 + trim)
		p.playByClock(play)
	} else {
		p.playByRate(trim, dt, play)
	}
	if len(p.items) == 0 {
		p.playing, p.credit = false, 0
		p.underruns++
	}
}

// playByClock plays every packet up to the first PCR that is not due yet on vclock.
func (p *playout) playByClock(play func(data []byte, program *ts.Program)) {
	for len(p.items) > 0 {
		it := &p.items[0]
		start, end, stop := p.off, p.off, false
		for end+ts.PacketSize <= len(it.data) {
			pk := it.data[end : end+ts.PacketSize]
			if int(ts.PID(pk)) == p.pcrPID {
				if pcr, ok := ts.PCR(pk); ok {
					t := p.vclock // the first PCR after a start or a lost clock plays now
					if p.anchored {
						t = p.streamT // a discontinuity goes on from where playback is
						if d := ts.PCRStep(p.lastPCR, pcr); d >= 0 && d <= maxPCRStep {
							t += d
						}
					}
					if t > p.vclock {
						stop = true
						break
					}
					p.anchored, p.lastPCR, p.streamT = true, pcr, t
				}
			}
			end += ts.PacketSize
		}
		if end > start {
			prog := it.program
			it.program = nil
			play(it.data[start:end], prog)
			p.fill -= end - start
			p.off = end
		}
		if stop {
			return
		}
		// The item is played (a partial packet at its end is not playable).
		p.fill -= len(it.data) - p.off
		putChunk(it.data)
		p.items[0] = playItem{}
		p.items = p.items[1:]
		p.off = 0
	}
}

// playByRate plays at the measured delivery rate, for a stream without PCR.
func (p *playout) playByRate(trim float64, dt time.Duration, play func(data []byte, program *ts.Program)) {
	p.credit += p.rate * (1 + trim) * dt.Seconds()
	for p.credit >= ts.PacketSize && len(p.items) > 0 {
		it := &p.items[0]
		avail := (len(it.data) - p.off) / ts.PacketSize * ts.PacketSize
		if avail == 0 { // a partial packet at the end of a chunk: not playable, skip it
			p.fill -= len(it.data) - p.off
			putChunk(it.data)
			p.items[0] = playItem{}
			p.items = p.items[1:]
			p.off = 0
			continue
		}
		n := min(avail, int(p.credit)/ts.PacketSize*ts.PacketSize)
		if n == 0 {
			break
		}
		prog := it.program
		it.program = nil
		play(it.data[p.off:p.off+n], prog)
		p.off += n
		p.fill -= n
		p.credit -= float64(n)
		if p.off >= len(it.data) {
			putChunk(it.data)
			p.items[0] = playItem{}
			p.items = p.items[1:]
			p.off = 0
		}
	}
}
