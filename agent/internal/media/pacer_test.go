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
