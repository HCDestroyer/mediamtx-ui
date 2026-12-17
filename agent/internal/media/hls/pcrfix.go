package hls

import (
	"math"
	"time"

	"nodo/agent/internal/ts"
)

// pcrFix repairs the clock of each segment the way a decoder downstream (a DVB modulator) needs it, without changing
// the media. Some packagers mark the first PCR of every segment as a discontinuity although the clock goes on; a
// modulator that takes the mark at its word resets its clock at every segment and the picture freezes. Some step
// the clock back by a few milliseconds at a segment's start, and some leave hundreds of milliseconds between PCRs
// (ISO 13818-1 allows 100, DVB asks for 40). So, on the PID that carries the clock:
//   - a discontinuity mark on a PCR that follows the previous one (forward, less than a second) is removed;
//   - a PCR a little behind the previous one (less than pcrBackLimit) is taken out, its packet kept;
//   - where two PCRs of a segment are more than pcrGapMax apart, PCR-only packets are added between them, each with
//     the value its position gives: ISO defines the arrival time of a byte by linear interpolation between the PCRs
//     around it, so the added values are exact for the stream as it leaves.
//
// So that the interval between the last PCR of a segment and the first of the next can be filled too, the end of
// each segment from its last PCR on is held back and sent at the start of the next one (a fraction of a PCR
// interval later). A jump of the reader itself (a skipped segment, a restart, #EXT-X-DISCONTINUITY) starts over:
// what was held goes out first as it is, and the next PCR is taken as it comes.
type pcrFix struct {
	pid  int // PID of the clock, -1 until the first PCR
	last uint64
	have bool
	tail []byte // the end of the previous segment, from its last PCR on

	Stray, Dropped, Added uint64
}

const (
	pcrGapMax    = 40 * time.Millisecond
	pcrSpacing   = 35 * time.Millisecond // spacing of the added PCRs
	pcrBackLimit = 300 * time.Millisecond
	pcrJump      = time.Second
)

func newPCRFix() *pcrFix { return &pcrFix{pid: -1} }

type pcrAt struct {
	idx int // packet index in the segment
	v   uint64
}

// apply fixes a segment of whole packets (in place, and longer when PCRs were added). It returns what goes out
// now: before, the held end of the previous segment when the clock does not go on from it (a jump of the reader),
// to be sent first and on its own; then the segment, less its own end, which is held for the next call.
func (f *pcrFix) apply(seg []byte, disc bool) (before, b []byte) {
	carried := 0 // packets at the start of b that come from the previous segment
	if disc {
		before, b = f.tail, seg
		f.have = false
	} else {
		carried = len(f.tail) / packetSize
		b = seg
		if carried > 0 {
			b = append(f.tail, seg...)
		}
	}
	f.tail = nil
	n := len(b) / packetSize
	var kept []pcrAt
	for i := 0; i < n; i++ {
		p := b[i*packetSize : (i+1)*packetSize]
		v, ok := ts.PCR(p)
		if !ok {
			continue
		}
		if i == 0 && carried > 0 {
			kept = append(kept, pcrAt{0, v}) // the held PCR: already checked and counted
			continue
		}
		pid := int(ts.PID(p))
		if f.pid < 0 {
			f.pid = pid
		}
		if pid != f.pid {
			continue
		}
		if f.have {
			step := ts.PCRStep(f.last, v)
			if step <= 0 && step > -pcrBackLimit.Seconds() {
				p[5] &^= 0x90 // no PCR, no mark: the adaptation field keeps its length
				for k := 6; k < 12; k++ {
					p[k] = 0xFF
				}
				f.Dropped++
				continue
			}
			if step > 0 && step < pcrJump.Seconds() && p[5]&0x80 != 0 {
				p[5] &^= 0x80
				f.Stray++
			}
		}
		f.last, f.have = v, true
		kept = append(kept, pcrAt{i, v})
	}
	b = f.fill(b, kept)
	if len(kept) > 0 {
		// Hold from the last PCR on. Counting back from the end is safe: nothing was added after it.
		cut := len(b) - (n-kept[len(kept)-1].idx)*packetSize
		f.tail = append([]byte(nil), b[cut:]...)
		b = b[:cut]
	}
	return before, b
}

// fill adds PCR-only packets where two PCRs of the segment are too far apart.
func (f *pcrFix) fill(b []byte, kept []pcrAt) []byte {
	type ins struct {
		before int // index of the packet the new one goes in front of
		v      uint64
	}
	var adds []ins
	for k := 1; k < len(kept); k++ {
		a, z := kept[k-1], kept[k]
		gap := ts.PCRStep(a.v, z.v)
		span := z.idx - a.idx
		if gap <= pcrGapMax.Seconds() || gap >= pcrJump.Seconds() {
			continue
		}
		// Even two neighbouring packets can take new ones between them: the stream simply ran slower there.
		m := int(math.Ceil(gap/pcrSpacing.Seconds())) - 1
		ticks := float64((z.v + ts.PCRWrap - a.v) % ts.PCRWrap)
		total := float64(span + m) // packets from a to z once the new ones are in
		for q := 1; q <= m; q++ {
			before := max(a.idx+1, a.idx+int(math.Round(float64(span*q)/float64(m+1))))
			pos := float64(before-a.idx) + float64(q-1) // its place counted from a, in the new stream
			adds = append(adds, ins{before, (a.v + uint64(math.Round(ticks*pos/total))) % ts.PCRWrap})
		}
	}
	if len(adds) == 0 {
		return b
	}
	out := make([]byte, 0, len(b)+len(adds)*packetSize)
	var cc byte
	next := 0
	for i := 0; i*packetSize < len(b); i++ {
		for next < len(adds) && adds[next].before == i {
			out = append(out, ts.PCRPacket(uint16(f.pid), cc, adds[next].v)...)
			next++
			f.Added++
		}
		p := b[i*packetSize : (i+1)*packetSize]
		if int(ts.PID(p)) == f.pid {
			cc = p[3] & 0x0f // an adaptation-only packet repeats the counter of the one before it
		}
		out = append(out, p...)
	}
	return out
}
