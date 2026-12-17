package stabilizer

import (
	"encoding/binary"
	"math"
	"testing"
	"time"

	"nodo/agent/internal/ts"
)

// vbrSource is a variable bitrate stream like the HLS sources that froze a modulator: 25 pictures a second, a large
// one every second sent far above the average rate, a PCR every 33 ms on the video PID. Each packet has the time the
// source clock gives it (ISO 13818-1: its PCR, or the pace between two PCRs) and carries its sequence number in the
// last four bytes.
type vbrSource struct {
	cc       map[uint16]byte
	seq      uint32
	pcrEvery time.Duration
	peakPPS  float64 // packets per second while a picture is being sent
	clock    float64 // how fast the PCR runs compared with the arrival (1 = a live source)
	pcrBase  float64 // seconds added to every PCR

	pcrOf map[uint32]uint64 // the PCR each packet carried, by sequence number
}

type timed struct {
	p  []byte
	at time.Duration // when it arrives
}

func newVBR() *vbrSource {
	return &vbrSource{cc: map[uint16]byte{}, pcrEvery: 33 * time.Millisecond, peakPPS: 6000, clock: 1, pcrBase: 100, pcrOf: map[uint32]uint64{}}
}

func (s *vbrSource) packet(pid uint16, pcr bool, v uint64, payload bool) []byte {
	var p []byte
	if payload {
		p = make([]byte, ts.PacketSize)
		p[0], p[1], p[2], p[3] = ts.SyncByte, byte(pid>>8)&0x1F, byte(pid), 0x10|s.cc[pid]
		s.cc[pid] = (s.cc[pid] + 1) & 0x0F
		if pcr {
			p[3] |= 0x20
			p[4], p[5] = 7, 0x10
			ts.SetPCR(p, v)
		}
	} else {
		p = ts.PCRPacket(pid, (s.cc[pid]+15)&0x0F, v)
	}
	s.seq++
	binary.BigEndian.PutUint32(p[184:], s.seq)
	if pcr {
		s.pcrOf[s.seq] = v
	}
	return p
}

// generate returns the packets of the given duration in arrival order.
func (s *vbrSource) generate(d time.Duration) []timed {
	var out []timed
	var pending []uint16 // PIDs of the packets waiting to be sent
	slot := time.Duration(float64(time.Second) / s.peakPPS)
	lastPCR := -time.Hour
	frame := 0
	for at := time.Duration(0); at < d; at += slot {
		for at >= time.Duration(frame)*40*time.Millisecond {
			n := 40
			if frame%25 == 0 {
				n = 400
			}
			for i := 0; i < 10; i++ {
				pending = append(pending, 1336)
			}
			for i := 0; i < n; i++ {
				pending = append(pending, 1331)
			}
			frame++
		}
		v := uint64((s.pcrBase + at.Seconds()*s.clock) * 27e6)
		needPCR := at-lastPCR >= s.pcrEvery
		switch {
		case len(pending) > 0:
			pid := pending[0]
			pending = pending[1:]
			pcr := needPCR && pid == 1331
			if pcr {
				lastPCR = at
			}
			out = append(out, timed{s.packet(pid, pcr, v, true), at})
		case needPCR:
			lastPCR = at
			out = append(out, timed{s.packet(1331, true, v, false), at})
		}
	}
	return out
}

// play feeds the packets at their arrival times, in 5 ms steps like the service loop, and returns the output.
func playVBR(t *testing.T, p Profile, pkts []timed, jitter func(i int) time.Duration) *run {
	t.Helper()
	r := newRun(t, p)
	r.s.SetProgram(program(1331, video(1331), audio(1336, "spa")), false)
	start := r.now
	i := 0
	end := pkts[len(pkts)-1].at + time.Second
	for el := time.Duration(0); el <= end; el += 5 * time.Millisecond {
		for i < len(pkts) && pkts[i].at+jitter(i) <= el {
			r.feed(pkts[i].p)
			i++
		}
		r.now = start.Add(el)
		r.advance(0)
	}
	return r
}

func noJitter(int) time.Duration { return 0 }

type outPCR struct {
	idx int
	v   uint64
	seq uint32
	pkt []byte
}

func (r *run) pcrs(pid uint16) []outPCR {
	var out []outPCR
	for i, p := range r.out {
		if ts.PID(p) != pid {
			continue
		}
		if v, ok := ts.PCR(p); ok {
			out = append(out, outPCR{i, v, binary.BigEndian.Uint32(p[184:]), p})
		}
	}
	return out
}

const slots3008 = 2000.0 // packets per second at 3008 kbps

func TestCBRMuxPutsEveryPCRWhereItsPositionSays(t *testing.T) {
	src := newVBR()
	pkts := src.generate(20 * time.Second)
	p := profile
	p.CBRKbps = 3008
	r := playVBR(t, p, pkts, func(i int) time.Duration { return time.Duration(i*7919%5) * time.Millisecond })

	if r.s.mux.Overflow != 0 {
		t.Fatalf("%d packets went out above the rate", r.s.mux.Overflow)
	}
	if b := r.ccBreaks(256); b != 0 {
		t.Fatalf("%d continuity breaks on the video PID", b)
	}
	if b := r.ccBreaks(257); b != 0 {
		t.Fatalf("%d continuity breaks on the audio PID", b)
	}
	pcrs := r.pcrs(256)
	if len(pcrs) < 500 {
		t.Fatalf("only %d PCRs in the output", len(pcrs))
	}
	slotTicks := 27e6 / slots3008
	worstPos, worstLate, worstGap := 0.0, 0.0, 0.0
	minLate := math.Inf(1)
	for k := 1; k < len(pcrs); k++ {
		a, b := pcrs[k-1], pcrs[k]
		step := ts.PCRStep(a.v, b.v) * 27e6
		// The clock between two PCRs must match the number of slots between them (a few ppm of correction aside).
		dev := math.Abs(step - float64(b.idx-a.idx)*slotTicks)
		if dev > worstPos {
			worstPos = dev
		}
		if g := step / 27e3; g > worstGap {
			worstGap = g
		}
		// A PCR the source sent keeps the time it had at the source, late by the time it waited in a burst.
		if in, ok := src.pcrOf[b.seq]; ok && ts.PID(b.pkt) == 256 && ts.HasPayload(b.pkt) {
			late := ts.PCRStep(in, b.v) * 1000
			worstLate = math.Max(worstLate, late)
			minLate = math.Min(minLate, late)
		}
	}
	t.Logf("PCR vs position: worst %.1f ticks; lateness %.1f..%.1f ms; widest PCR gap %.1f ms", worstPos, minLate, worstLate, worstGap)
	if worstPos > 13 { // ±500 ns, the accuracy ISO 13818-1 asks of a PCR
		t.Fatalf("a PCR is %.1f ticks (%.2f µs) away from its position", worstPos, worstPos/27)
	}
	if minLate < -0.1 || worstLate > 150 {
		t.Fatalf("PCRs must keep the source's timing: lateness %.1f..%.1f ms", minLate, worstLate)
	}
	if worstGap > 40 {
		t.Fatalf("a %.1f ms gap between PCRs is above DVB's 40 ms", worstGap)
	}
}

func TestCBRMuxKeepsTheRateExact(t *testing.T) {
	src := newVBR()
	pkts := src.generate(10 * time.Second)
	p := profile
	p.CBRKbps = 3008
	r := newRun(t, p)
	r.s.SetProgram(program(1331, video(1331), audio(1336, "spa")), false)
	start := r.now
	i := 0
	var counts []int
	last := 0
	for el := time.Duration(0); el <= 10*time.Second; el += 5 * time.Millisecond {
		for i < len(pkts) && pkts[i].at <= el {
			r.feed(pkts[i].p)
			i++
		}
		r.now = start.Add(el)
		r.advance(0)
		if el > 0 && el%time.Second == 0 {
			counts = append(counts, len(r.out)-last)
			last = len(r.out)
		}
	}
	for k, n := range counts {
		if n < 1999 || n > 2001 {
			t.Fatalf("second %d had %d packets, want 2000: %v", k+1, n, counts)
		}
	}
}

func TestCBRMuxMarksAJumpOfTheSourceClock(t *testing.T) {
	src := newVBR()
	first := src.generate(3 * time.Second)
	src.pcrBase += 50 // the source restarts its clock 50 s ahead (a new input, a looped file)
	second := src.generate(3 * time.Second)
	pkts := append([]timed(nil), first...)
	for _, x := range second {
		pkts = append(pkts, timed{x.p, x.at + 3*time.Second})
	}
	p := profile
	p.CBRKbps = 3008
	r := playVBR(t, p, pkts, noJitter)

	pcrs := r.pcrs(256)
	jumps, flagged := 0, 0
	for k := 1; k < len(pcrs); k++ {
		if math.Abs(ts.PCRStep(pcrs[k-1].v, pcrs[k].v)) > 1 {
			jumps++
			if pcrs[k].pkt[5]&0x80 != 0 {
				flagged++
			}
		}
	}
	if jumps != 1 || flagged != 1 {
		t.Fatalf("want one jump of the output clock with the discontinuity flag, got %d jumps, %d flagged", jumps, flagged)
	}
	if r.s.mux.Overflow != 0 || r.ccBreaks(256) != 0 {
		t.Fatalf("overflow %d, continuity breaks %d", r.s.mux.Overflow, r.ccBreaks(256))
	}
}

func TestCBRMuxPlaysByArrivalWhenTheClockDoesNotKeepTime(t *testing.T) {
	src := newVBR()
	src.clock = 0.5 // a file pushed at twice its own pace
	src.peakPPS = 3000
	pkts := src.generate(15 * time.Second)
	// Thin it out so it fits the rate even at twice the pace.
	var thin []timed
	for i, x := range pkts {
		if ts.PID(x.p) != 1331 || i%2 == 0 || func() bool { _, ok := ts.PCR(x.p); return ok }() {
			thin = append(thin, x)
		}
	}
	p := profile
	p.CBRKbps = 3008
	r := playVBR(t, p, thin, noJitter)
	if r.s.mux.unclocked.IsZero() {
		t.Fatal("a source ahead of its clock must be played by arrival")
	}
	if r.s.mux.waiting() > 100 {
		t.Fatalf("%d packets still waiting: a stream ahead of its clock must not be held back", r.s.mux.waiting())
	}
	if r.s.mux.Overflow != 0 {
		t.Fatalf("%d packets overflowed", r.s.mux.Overflow)
	}
	in, out := 0, r.pids()[256]
	for _, x := range thin {
		if ts.PID(x.p) == 1331 {
			in++
		}
	}
	if out < in {
		t.Fatalf("%d of %d video packets came out", out, in)
	}
}

func TestCBRMuxAddsPCRsWhenTheSourceSpacesThemOut(t *testing.T) {
	src := newVBR()
	src.pcrEvery = 100 * time.Millisecond
	pkts := src.generate(5 * time.Second)
	p := profile
	p.CBRKbps = 3008
	r := playVBR(t, p, pkts, noJitter)
	pcrs := r.pcrs(256)
	worst := 0.0
	for k := len(pcrs) / 4; k < len(pcrs); k++ {
		worst = math.Max(worst, ts.PCRStep(pcrs[k-1].v, pcrs[k].v)*1000)
	}
	if worst > 40 {
		t.Fatalf("PCRs %.1f ms apart in the output", worst)
	}
	if r.ccBreaks(256) != 0 {
		t.Fatal("the PCR-only packets must not break the continuity counter")
	}
}

func TestCBROffSendsWhatWasWaiting(t *testing.T) {
	src := newVBR()
	pkts := src.generate(time.Second)
	p := profile
	p.CBRKbps = 3008
	r := newRun(t, p)
	r.s.SetProgram(program(1331, video(1331), audio(1336, "spa")), false)
	for _, x := range pkts[:500] {
		r.feed(x.p)
	}
	r.s.SetCBR(0)
	r.advance(time.Millisecond)
	if r.s.mux != nil {
		t.Fatal("the queue must be gone without a constant rate")
	}
	if got := r.pids()[256] + r.pids()[257]; got < 450 {
		t.Fatalf("only %d of the queued packets came out", got)
	}
}

func TestCBRMuxFollowsASourceClockThatDrifts(t *testing.T) {
	src := newVBR()
	src.clock = 1 + 5e-6 // the source's clock runs 5 ppm fast against the system clock
	pkts := src.generate(180 * time.Second)
	p := profile
	p.CBRKbps = 3008
	r := playVBR(t, p, pkts, noJitter)
	m := r.s.mux
	t.Logf("after 3 min: frequency correction %.2f ppm, clock error %.2f ms, %d waiting", m.freq*1e6, m.errAvg/27e3, m.waiting())
	if m.epoch != 1 {
		t.Fatalf("the output clock jumped %d times", m.epoch-1)
	}
	if m.freq <= 0 || m.freq > 15e-6 {
		t.Fatalf("the output clock should be speeding up to follow the source, correction %.2f ppm", m.freq*1e6)
	}
	if math.Abs(m.errAvg) > ticks(20*time.Millisecond) {
		t.Fatalf("the output clock is %.1f ms away from the source", m.errAvg/27e3)
	}
	pcrs := r.pcrs(256)
	worst := 0.0
	for k := 1; k < len(pcrs); k++ {
		step := ts.PCRStep(pcrs[k-1].v, pcrs[k].v) * 27e6
		worst = math.Max(worst, math.Abs(step-float64(pcrs[k].idx-pcrs[k-1].idx)*27e6/slots3008))
	}
	if worst > 13 {
		t.Fatalf("a PCR is %.1f ticks away from its position while following the drift", worst)
	}
}

// segmentFlags sets the discontinuity flag on the first PCR of every 3 s, as the HLS packager of the source that
// froze the modulator does at each segment while its clock goes on.
func segmentFlags(pkts []timed) []timed {
	next := time.Second // the first PCR of all keeps a flag: nothing was locked to before it
	for _, x := range pkts {
		if _, ok := ts.PCR(x.p); ok && x.at >= next {
			x.p[5] |= 0x80
			next += 3 * time.Second
		}
	}
	return pkts
}

func flaggedPCRs(r *run) int {
	n := 0
	for _, p := range r.pcrs(256) {
		if p.pkt[5]&0x80 != 0 {
			n++
		}
	}
	return n
}

func TestStrayDiscontinuityFlagsOfTheSourceAreDropped(t *testing.T) {
	for _, cbr := range []int{0, 3008} {
		src := newVBR()
		pkts := segmentFlags(src.generate(12 * time.Second))
		p := profile
		p.CBRKbps = cbr
		r := playVBR(t, p, pkts, noJitter)
		want := 0
		if cbr > 0 {
			want = 1 // the mux marks the start of its own time base
		}
		if n := flaggedPCRs(r); n != want {
			t.Fatalf("cbr %d: %d PCRs flagged as a discontinuity, want %d", cbr, n, want)
		}
		if r.s.StrayDiscontinuities < 3 {
			t.Fatalf("cbr %d: only %d stray flags counted", cbr, r.s.StrayDiscontinuities)
		}
	}
}

func TestARealJumpOfTheClockKeepsItsFlag(t *testing.T) {
	src := newVBR()
	first := src.generate(2 * time.Second)
	src.pcrBase += 50
	second := src.generate(2 * time.Second)
	for _, x := range second {
		if _, ok := ts.PCR(x.p); ok {
			x.p[5] |= 0x80 // the source flags its new clock, on its first PCR
			break
		}
	}
	pkts := append([]timed(nil), first...)
	for _, x := range second {
		pkts = append(pkts, timed{x.p, x.at + 2*time.Second})
	}
	r := playVBR(t, profile, pkts, noJitter)
	if n := flaggedPCRs(r); n != 1 {
		t.Fatalf("%d PCRs flagged, want the one where the clock jumps", n)
	}
}

func TestCBRMuxAbsorbsASmallStepBackOfTheSourceClock(t *testing.T) {
	src := newVBR()
	first := src.generate(4 * time.Second)
	src.pcrBase += 4 - 0.040 // the next segment starts 40 ms behind where the last one ended
	second := src.generate(4 * time.Second)
	pkts := append([]timed(nil), first...)
	for _, x := range second {
		pkts = append(pkts, timed{x.p, x.at + 4*time.Second})
	}
	p := profile
	p.CBRKbps = 3008
	r := playVBR(t, p, pkts, noJitter)
	if r.s.mux.Jumps != 0 {
		t.Fatalf("a 40 ms step back started a new time base: %s", r.s.mux.JumpWhy)
	}
	if n := flaggedPCRs(r); n != 1 {
		t.Fatalf("%d PCRs flagged, want only the first", n)
	}
	pcrs := r.pcrs(256)
	for k := 1; k < len(pcrs); k++ {
		step := ts.PCRStep(pcrs[k-1].v, pcrs[k].v) * 27e6
		if dev := math.Abs(step - float64(pcrs[k].idx-pcrs[k-1].idx)*27e6/slots3008); dev > 13 {
			t.Fatalf("the output clock broke by %.1f ticks at PCR %d", dev, k)
		}
	}
}

func TestWithoutCBRAPCRThatStepsBackIsLeftOut(t *testing.T) {
	src := newVBR()
	first := src.generate(4 * time.Second)
	src.pcrBase += 4 - 0.040 // the next segment starts 40 ms behind where the last one ended
	second := src.generate(4 * time.Second)
	pkts := append([]timed(nil), first...)
	for _, x := range second {
		pkts = append(pkts, timed{x.p, x.at + 4*time.Second})
	}
	r := playVBR(t, profile, pkts, noJitter)
	pcrs := r.pcrs(256)
	for k := 1; k < len(pcrs); k++ {
		if step := ts.PCRStep(pcrs[k-1].v, pcrs[k].v); step <= 0 || step > 0.1 {
			t.Fatalf("PCR %d steps %.1f ms", k, step*1000)
		}
	}
	if r.s.BackPCRs == 0 {
		t.Fatal("the PCR that stepped back should have been left out")
	}
	if n := flaggedPCRs(r); n != 0 {
		t.Fatalf("%d PCRs flagged as a discontinuity, want none", n)
	}
	if r.ccBreaks(256) != 0 {
		t.Fatal("continuity counters must not break")
	}
	// The packet that lost its PCR is still a valid packet: adaptation field intact, payload where it was.
	for _, p := range r.out {
		if ts.PID(p) == 256 && ts.HasAdaptation(p) && p[5]&0x10 == 0 && p[4] >= 7 {
			for i := 6; i < 5+int(p[4]); i++ {
				if p[i] != 0xFF {
					t.Fatalf("stuffing byte %d is %02x", i, p[i])
				}
			}
		}
	}
}
