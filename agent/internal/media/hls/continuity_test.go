package hls

import (
	"testing"

	"nodo/agent/internal/ts"
)

// mk builds packets of pid with counters from cc0; af puts an adaptation field on the first one; payload false
// makes adaptation-only packets (their counter does not advance).
func mk(pid uint16, cc0 byte, n int, af, payload bool) []byte {
	b := make([]byte, n*packetSize)
	for i := 0; i < n; i++ {
		p := b[i*packetSize : (i+1)*packetSize]
		p[0], p[1], p[2] = syncByte, byte(pid>>8)&0x1f, byte(pid)
		cc := cc0
		if payload {
			cc = (cc0 + byte(i)) & 0x0f
			p[3] = 0x10
		}
		p[3] |= cc
		if af && i == 0 {
			p[3] |= 0x20
			p[4] = 1
		}
	}
	return b
}

func feed(an *ts.Analyzer, b []byte) {
	for i := 0; i+packetSize <= len(b); i += packetSize {
		an.Feed(b[i : i+packetSize])
	}
}

func TestContinuityShiftsOnlyAtDiscontinuities(t *testing.T) {
	c := newContinuity()
	an := ts.NewAnalyzer(0)
	a := mk(0x100, 0, 10, true, true)
	c.apply(a, false)
	feed(an, a)
	if a[3]&0x0f != 0 || a[5]&0x80 != 0 {
		t.Fatal("first segment changed")
	}
	// After a skipped segment the origin's counters jump: they are made to follow, and the clock jump is flagged.
	b := append(mk(0x100, 7, 10, true, true), mk(0x101, 3, 4, false, true)...)
	c.apply(b, true)
	feed(an, b)
	if b[3]&0x0f != 10 || b[5]&0x80 == 0 {
		t.Fatalf("counter %d, flags %x", b[3]&0x0f, b[5])
	}
	if b[10*packetSize+3]&0x0f != 3 {
		t.Fatal("a PID never seen before was shifted")
	}
	if an.Stats.CCErrors != 0 {
		t.Fatalf("%d counter errors", an.Stats.CCErrors)
	}
	// Without a discontinuity the shift stays the same: a real loss inside the stream still shows.
	d := mk(0x100, 7+10, 3, false, true) // continues the origin's numbering after b
	c.apply(d, false)
	feed(an, d)
	if d[3]&0x0f != (10+10)&0x0f {
		t.Fatal(d[3] & 0x0f)
	}
	lost := mk(0x100, 7+10+3+2, 2, false, true) // two packets missing
	c.apply(lost, false)
	feed(an, lost)
	if an.Stats.CCErrors != 1 {
		t.Fatalf("a real loss is hidden: %d errors", an.Stats.CCErrors)
	}
}

func TestContinuityAdaptationOnlyAndNulls(t *testing.T) {
	c := newContinuity()
	c.apply(mk(0x100, 5, 2, false, true), false) // last = 6
	null := mk(0x1fff, 9, 1, false, true)
	afOnly := mk(0x100, 2, 1, true, false) // no payload: counter repeats, carries the flag
	seg := append(append(null, afOnly...), mk(0x100, 2, 2, false, true)...)
	c.apply(seg, true)
	if seg[3]&0x0f != 9 {
		t.Fatal("null packet changed")
	}
	p := seg[packetSize:]
	if p[5]&0x80 == 0 {
		t.Fatal("flag not set on the adaptation-only packet")
	}
	if got := seg[2*packetSize+3] & 0x0f; got != 7 {
		t.Fatalf("first payload packet after the jump has counter %d, want 7", got)
	}
}

func BenchmarkContinuity(b *testing.B) {
	c := newContinuity()
	seg := mk(0x100, 0, 5000, true, true) // about 1 MB, a 2 s segment at 4 Mbit/s
	b.SetBytes(int64(len(seg)))
	for i := 0; i < b.N; i++ {
		c.apply(seg, i%10 == 0)
	}
}
