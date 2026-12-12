package media

import (
	"testing"
	"time"

	"nodo/agent/internal/ts"
)

// stream builds n packets of a constant-bitrate stream with a PCR every 7th packet on PID 256.
func pcrStream(start, n int, kbps int) []byte {
	out := make([]byte, 0, n*ts.PacketSize)
	perSec := float64(kbps*1000) / 8 / ts.PacketSize
	for i := start; i < start+n; i++ {
		p := make([]byte, ts.PacketSize)
		p[0], p[1], p[2], p[3] = 0x47, 0x01, 0x00, 0x30|byte(i&0x0F)
		p[4], p[5] = 183, 0
		for j := 6; j < ts.PacketSize; j++ {
			p[j] = 0xFF
		}
		if i%7 == 0 {
			pcr := uint64(float64(i) / perSec * 27e6)
			base, ext := pcr/300, pcr%300
			p[5] = 0x10
			p[6], p[7], p[8], p[9] = byte(base>>25), byte(base>>17), byte(base>>9), byte(base>>1)
			p[10], p[11] = byte(base&1)<<7|0x7E|byte(ext>>8), byte(ext)
		}
		out = append(out, p...)
	}
	return out
}

func TestPacerSmoothsBursts(t *testing.T) {
	const kbps = 4000
	z := newPacer(300 * time.Millisecond)
	t0 := time.Unix(1000, 0)
	perSec := kbps * 1000 / 8 / ts.PacketSize // ~2659 packets per second
	// The source delivers 100 ms at a time, in one burst each (a bursty network), for 12 seconds.
	var buf []byte
	var perStep []int
	next := 0
	step := 5 * time.Millisecond
	for now := t0; now.Sub(t0) < 12*time.Second; now = now.Add(step) {
		if now.Sub(t0)%(100*time.Millisecond) == 0 {
			z.push(pcrStream(next, perSec/10, kbps), now)
			next += perSec / 10
		}
		buf = z.pop(buf[:0], now)
		if now.Sub(t0) > 4*time.Second { // after the offset window has settled
			perStep = append(perStep, len(buf)/ts.PacketSize)
		}
	}
	// 5 ms of a 4 Mbps stream is ~13 packets. A burst source would show 266 at once.
	maxN, total := 0, 0
	for _, n := range perStep {
		total += n
		maxN = max(maxN, n)
	}
	avg := float64(total) / float64(len(perStep))
	if maxN > 40 || avg < 10 || avg > 16 {
		t.Fatalf("output is not smooth: max %d packets per 5 ms, average %.1f (want ~13)", maxN, avg)
	}
}

func TestPacerLetsAStreamWithoutPCRThrough(t *testing.T) {
	z := newPacer(300 * time.Millisecond)
	t0 := time.Unix(1000, 0)
	p := make([]byte, ts.PacketSize)
	p[0], p[1], p[2], p[3] = 0x47, 0x01, 0x00, 0x10
	for i := 0; i < 100; i++ {
		z.push(p, t0.Add(time.Duration(i)*50*time.Millisecond))
	}
	var out []byte
	out = z.pop(out, t0.Add(6*time.Second))
	if len(out) != 100*ts.PacketSize {
		t.Fatalf("a stream with no PCR must not be held back: got %d of 100 packets", len(out)/ts.PacketSize)
	}
}

func BenchmarkPacerBatch(b *testing.B) {
	z := newPacer(400 * time.Millisecond)
	now := time.Unix(1000, 0)
	var out []byte
	b.ReportAllocs()
	next := 0
	for i := 0; i < b.N; i++ {
		z.push(pcrStream(next, 7, 6000), now)
		next += 7
		now = now.Add(1750 * time.Microsecond) // 6 Mbps in 1316-byte datagrams
		out = z.pop(out[:0], now)
	}
}

// plainStream is n packets with no PCR at all.
func plainStream(n int) []byte {
	b := make([]byte, 0, n*ts.PacketSize)
	for i := 0; i < n; i++ {
		p := make([]byte, ts.PacketSize)
		p[0], p[1], p[2], p[3] = 0x47, 0x01, 0x00, 0x10|byte(i&0x0F)
		b = append(b, p...)
	}
	return b
}

// perStep drives a pacer with bursts every 100 ms and returns the packets released in each 5 ms step after warm-up.
func perStep(z *pacer, burst func(i int) []byte, seconds int, warm time.Duration) []int {
	t0 := time.Unix(1000, 0)
	var out []int
	var buf []byte
	i := 0
	for now := t0; now.Sub(t0) < time.Duration(seconds)*time.Second; now = now.Add(5 * time.Millisecond) {
		if now.Sub(t0)%(100*time.Millisecond) == 0 {
			z.push(burst(i), now)
			i++
		}
		buf = z.pop(buf[:0], now)
		if now.Sub(t0) > warm {
			out = append(out, len(buf)/ts.PacketSize)
		}
	}
	return out
}

func maxOf(v []int) int {
	m := 0
	for _, n := range v {
		m = max(m, n)
	}
	return m
}

func TestPacerExplicitRateSpreadsAStreamWithoutPCR(t *testing.T) {
	const kbps = 4000
	per100 := kbps * 1000 / 8 / ts.PacketSize / 10
	z := newRatePacer(300*time.Millisecond, kbps, false)
	steps := perStep(z, func(int) []byte { return plainStream(per100) }, 8, 2*time.Second)
	if m := maxOf(steps); m > 40 { // a burst source would show ~266
		t.Fatalf("a fixed rate must spread the bursts: %d packets in one 5 ms step", m)
	}
}

func TestPacerMeasuredRateSpreadsAStreamWithoutPCR(t *testing.T) {
	const kbps = 4000
	per100 := kbps * 1000 / 8 / ts.PacketSize / 10
	z := newRatePacer(300*time.Millisecond, 0, true)
	steps := perStep(z, func(int) []byte { return plainStream(per100) }, 10, 4*time.Second)
	if m := maxOf(steps); m > 60 {
		t.Fatalf("the measured rate must spread the bursts: %d packets in one 5 ms step", m)
	}
}

func TestPacerWithoutRateOrMeasureNeverHoldsAPCRlessStream(t *testing.T) {
	z := newRatePacer(300*time.Millisecond, 0, false)
	t0 := time.Unix(1000, 0)
	z.push(plainStream(500), t0)
	if got := len(z.pop(nil, t0)) / ts.PacketSize; got != 500 {
		t.Fatalf("released %d of 500 at once", got)
	}
}

// A rate far below what arrives must cost a bounded lag, not a growing queue.
func TestPacerWrongRateKeepsLagAndQueueBounded(t *testing.T) {
	z := newRatePacer(300*time.Millisecond, 500, false) // 0.5 Mbps for a 4 Mbps source
	per100 := 4000 * 1000 / 8 / ts.PacketSize / 10
	t0 := time.Unix(1000, 0)
	var buf []byte
	worst := 0
	for i := 0; i < 600; i++ { // 60 s
		now := t0.Add(time.Duration(i) * 100 * time.Millisecond)
		z.push(plainStream(per100), now)
		buf = z.pop(buf[:0], now)
		worst = max(worst, z.queued())
	}
	// delay + shapeMaxLag of a 4 Mbps stream is well under 3000 packets; unbounded growth would reach ~160000.
	if worst > 4000 {
		t.Fatalf("the queue grew to %d packets", worst)
	}
}

// A source clock that runs slower than ours would make the backlog grow for ever; past its bound it must leave at once.
func TestPacerSlowClockBacklogIsBounded(t *testing.T) {
	z := newPacer(300 * time.Millisecond)
	t0 := time.Unix(1000, 0)
	var buf []byte
	worst, sent, pushed := 0, 0, 0
	next := 0
	for i := 0; i < 1200; i++ { // 120 s; the stream's clock says 1 Mbps but 2 Mbps arrive
		now := t0.Add(time.Duration(i) * 100 * time.Millisecond)
		batch := pcrStream(next, 100, 1000) // 100 packets stamped as 1 Mbps = 0.15 s of clock, per 0.1 s
		next += 100
		z.push(batch, now)
		pushed += 100
		buf = z.pop(buf[:0], now)
		sent += len(buf) / ts.PacketSize
		worst = max(worst, z.queued())
	}
	if worst > 4000 {
		t.Fatalf("the backlog reached %d packets", worst)
	}
	if pushed-sent != z.queued() {
		t.Fatalf("packets were lost: pushed %d, sent %d, queued %d", pushed, sent, z.queued())
	}
}

// The backlog bound itself: packets scheduled far beyond delay + pacerMaxAhead leave at once, none are lost.
func TestPacerBacklogBoundLetsTheExcessOutAtOnce(t *testing.T) {
	z := newPacer(300 * time.Millisecond)
	t0 := time.Unix(1000, 0)
	z.epoch = t0
	var pk paced
	for i := 0; i < 1000; i++ {
		z.enqueue(pk, 60+float64(i)*0.001) // a minute ahead
	}
	out := z.pop(nil, t0.Add(time.Second))
	if len(out)/ts.PacketSize != 1000 || z.early != 1000 || z.queued() != 0 {
		t.Fatalf("released %d, early %d, queued %d", len(out)/ts.PacketSize, z.early, z.queued())
	}
	// A backlog inside the bound is untouched.
	for i := 0; i < 100; i++ {
		z.enqueue(pk, 1+0.5+float64(i)*0.001)
	}
	if out := z.pop(nil, t0.Add(time.Second)); len(out) != 0 {
		t.Fatalf("a normal backlog was released early: %d", len(out)/ts.PacketSize)
	}
}
