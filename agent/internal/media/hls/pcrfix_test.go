package hls

import (
	"testing"

	"nodo/agent/internal/ts"
)

const ms = 27000 // PCR ticks in a millisecond

// segWithPCRs builds n video packets on PID 256 with counting continuity counters; pcrs puts a PCR on a packet,
// marked lists the packets whose PCR carries the discontinuity indicator.
func segWithPCRs(n int, cc0 byte, pcrs map[int]uint64, marked ...int) []byte {
	b := make([]byte, 0, n*packetSize)
	for i := 0; i < n; i++ {
		p := make([]byte, packetSize)
		p[0], p[1], p[2] = 0x47, 0x01, 0x00
		p[3] = 0x10 | (cc0+byte(i))&0x0f
		if v, ok := pcrs[i]; ok {
			p[3] |= 0x20
			p[4], p[5] = 7, 0x10
			ts.SetPCR(p, v)
		}
		b = append(b, p...)
	}
	for _, i := range marked {
		b[i*packetSize+5] |= 0x80
	}
	return b
}

type part struct {
	b    []byte
	disc bool
}

// stream sends segments through the fix like the reader does and returns everything that goes out, the held end
// included (as at the end of a playlist).
func stream(f *pcrFix, parts ...part) []byte {
	var out []byte
	for _, p := range parts {
		before, b := f.apply(p.b, p.disc)
		out = append(append(out, before...), b...)
	}
	end, _ := f.apply(nil, true)
	return append(out, end...)
}

type seenPCR struct {
	idx    int
	v      uint64
	marked bool
}

func pcrsIn(b []byte) []seenPCR {
	var out []seenPCR
	for i := 0; i*packetSize < len(b); i++ {
		p := b[i*packetSize : (i+1)*packetSize]
		if v, ok := ts.PCR(p); ok {
			out = append(out, seenPCR{i, v, p[5]&0x80 != 0})
		}
	}
	return out
}

// The packager of channels 105 and 106 marks the first PCR of every segment although the clock goes on (+5 to
// +8 ms): a modulator resets its clock at each mark. The mark must go.
func TestTheMarkOnAPCRThatFollowsTheClockIsRemoved(t *testing.T) {
	f := newPCRFix()
	out := stream(f,
		part{segWithPCRs(100, 0, map[int]uint64{2: 1000 * ms, 90: 1030 * ms}), false},
		part{segWithPCRs(100, 4, map[int]uint64{2: 1038 * ms, 90: 1068 * ms}, 2), false})
	for _, p := range pcrsIn(out) {
		if p.marked {
			t.Fatalf("PCR at %d still marked", p.idx)
		}
	}
	if len(out) != 200*packetSize {
		t.Fatalf("%d packets", len(out)/packetSize)
	}
	if f.Stray != 1 {
		t.Fatalf("stray = %d, want 1 (the very first PCR has nothing to follow)", f.Stray)
	}
}

func TestAMarkOnARealJumpOfTheClockStays(t *testing.T) {
	f := newPCRFix()
	out := stream(f,
		part{segWithPCRs(100, 0, map[int]uint64{2: 1000 * ms, 90: 1030 * ms}), false},
		part{segWithPCRs(100, 4, map[int]uint64{2: 9000 * ms}, 2), false},
		// A jump of the reader (skip, restart, #EXT-X-DISCONTINUITY) takes the next PCR as it comes.
		part{segWithPCRs(100, 8, map[int]uint64{2: 9010 * ms}, 2), true})
	p := pcrsIn(out)
	if len(p) != 4 || p[0].marked || p[1].marked || !p[2].marked || !p[3].marked || len(out) != 300*packetSize {
		t.Fatalf("marks: %+v", p)
	}
}

// A PCR a few milliseconds behind the previous one is taken out; its packet and everything else stays.
func TestAPCRALittleBehindIsTakenOut(t *testing.T) {
	f := newPCRFix()
	in := segWithPCRs(100, 4, map[int]uint64{2: 1023 * ms, 50: 1036 * ms}, 2)
	out := stream(f,
		part{segWithPCRs(100, 0, map[int]uint64{2: 1000 * ms, 90: 1030 * ms}), false},
		part{append([]byte(nil), in...), false})
	if len(out) != 200*packetSize {
		t.Fatalf("length changed: %d packets", len(out)/packetSize)
	}
	p := pcrsIn(out)
	if len(p) != 3 || p[2].v != 1036*ms {
		t.Fatalf("PCRs left: %+v", p)
	}
	q := out[102*packetSize : 103*packetSize]
	if q[3]&0x30 != 0x30 || q[4] != 7 || q[5]&0x90 != 0 || q[188-1] != in[3*packetSize-1] {
		t.Fatalf("packet not kept as it was, apart from the PCR: % x", q[:12])
	}
	if f.Dropped != 1 {
		t.Fatalf("dropped = %d", f.Dropped)
	}
}

// PCRs 400 ms apart get PCR-only packets between them, each with the value its position in the new stream gives,
// so every PCR lies on the line between the two around it and none is more than 40 ms from the next.
func TestPCRsTooFarApartGetPCRsBetweenThem(t *testing.T) {
	const n = 1001
	f := newPCRFix()
	out := stream(f, part{segWithPCRs(n, 3, map[int]uint64{0: 5000 * ms, 1000: 5400 * ms}), false})
	p := pcrsIn(out)
	if f.Added != 11 || len(p) != 13 || len(out) != (n+11)*packetSize {
		t.Fatalf("added %d, PCRs %d, packets %d", f.Added, len(p), len(out)/packetSize)
	}
	first, last := p[0], p[len(p)-1]
	for k, q := range p {
		if k > 0 {
			if gap := float64(q.v-p[k-1].v) / ms; gap <= 0 || gap > 40 {
				t.Fatalf("PCR %d: gap %.1f ms", k, gap)
			}
		}
		want := float64(first.v) + float64(last.v-first.v)*float64(q.idx-first.idx)/float64(last.idx-first.idx)
		if d := float64(q.v) - want; d > 1 || d < -1 {
			t.Fatalf("PCR at %d is %v ticks off its position", q.idx, d)
		}
		pk := out[q.idx*packetSize : (q.idx+1)*packetSize]
		if k == 0 || k == len(p)-1 {
			continue
		}
		// Adaptation only, with the counter of the packet of the PID before it, so nothing looks lost.
		prev := out[(q.idx-1)*packetSize:]
		if pk[3]&0x30 != 0x20 || pk[3]&0x0f != prev[3]&0x0f || ts.PID(pk) != 256 || q.marked {
			t.Fatalf("added packet at %d: % x (prev cc %d)", q.idx, pk[:6], prev[3]&0x0f)
		}
	}
}

func TestNothingIsAddedAcrossAJump(t *testing.T) {
	f := newPCRFix()
	out := stream(f,
		part{segWithPCRs(100, 0, map[int]uint64{0: 5000 * ms, 99: 7000 * ms}), false}, // a second or more: a jump
		part{segWithPCRs(3, 0, map[int]uint64{0: 8000 * ms, 1: 9300 * ms}), true})
	if f.Added != 0 {
		t.Fatalf("added %d", f.Added)
	}
	if len(out) != 103*packetSize {
		t.Fatalf("length %d", len(out))
	}
}

// Channel 104 puts its last PCR well before the end of a segment and the next one well after the start of the
// next: the interval across the boundary is filled too, on the line between those two PCRs.
func TestTheIntervalAcrossSegmentsIsFilledToo(t *testing.T) {
	f := newPCRFix()
	out := stream(f,
		part{segWithPCRs(100, 0, map[int]uint64{0: 5000 * ms, 30: 5030 * ms}), false},
		part{segWithPCRs(100, 4, map[int]uint64{60: 5130 * ms, 90: 5160 * ms}), false})
	p := pcrsIn(out)
	if f.Added != 2 || len(p) != 6 || len(out) != 202*packetSize {
		t.Fatalf("added %d, PCRs %+v, %d packets", f.Added, p, len(out)/packetSize)
	}
	a, z := p[1], p[4]
	for _, q := range p[2:4] {
		want := float64(a.v) + float64(z.v-a.v)*float64(q.idx-a.idx)/float64(z.idx-a.idx)
		if d := float64(q.v) - want; d > 1 || d < -1 {
			t.Fatalf("added PCR at %d: %d ticks off", q.idx, int(d))
		}
	}
	for k := 1; k < len(p); k++ {
		if gap := float64(p[k].v-p[k-1].v) / ms; gap > 40 {
			t.Fatalf("gap %.1f ms at %d", gap, p[k].idx)
		}
	}
}

// Channel 104 has two PCRs 100 ms apart on neighbouring packets (the encoder paused): new ones go between them.
func TestNeighbouringPCRsFarApartGetPCRsBetweenThem(t *testing.T) {
	f := newPCRFix()
	out := stream(f, part{segWithPCRs(10, 0, map[int]uint64{4: 5000 * ms, 5: 5100 * ms}), false})
	p := pcrsIn(out)
	if f.Added != 2 || len(p) != 4 || len(out) != 12*packetSize {
		t.Fatalf("added %d, PCRs %+v", f.Added, p)
	}
	for k, want := range []uint64{5000 * ms, 5000*ms + 100*ms/3, 5000*ms + 200*ms/3, 5100 * ms} {
		if d := int64(p[k].v) - int64(want); d > 1 || d < -1 || p[k].idx != 4+k {
			t.Fatalf("PCR %d: %+v, want %d", k, p[k], want)
		}
	}
}
