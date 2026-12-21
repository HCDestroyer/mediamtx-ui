package service

import (
	"testing"
	"time"

	"nodo/agent/internal/ts"
)

func pkts(n int) []byte { return make([]byte, n*ts.PacketSize) }

// feed delivers rateKbps for dur in 20 ms slices starting at t0 and pulls every 5 ms, returning bytes played.
func simulate(p *playout, t0 time.Time, from, to time.Duration, kbps int, deliver func(at time.Duration) bool) int {
	played := 0
	perSlice := kbps * 1000 / 8 / 50 / ts.PacketSize * ts.PacketSize // 20 ms
	for at := from; at < to; at += 5 * time.Millisecond {
		now := t0.Add(at)
		if at%(20*time.Millisecond) == 0 && deliver(at) {
			p.push(make([]byte, perSlice), now, nil)
		}
		p.pull(now, func(d []byte, _ *ts.Program) { played += len(d) })
	}
	return played
}

func TestPlayoutHidesAStallShorterThanItsTarget(t *testing.T) {
	t0 := time.Unix(1_700_000_000, 0)
	p := newPlayout(3 * time.Second)
	const kbps = 4000
	// 12 s of steady input, then a 2 s outage, then input again until 20 s.
	var gaps []time.Duration
	last := time.Duration(0)
	steady := 0
	for at := time.Duration(0); at < 20*time.Second; at += 5 * time.Millisecond {
		now := t0.Add(at)
		if at%(20*time.Millisecond) == 0 && !(at >= 12*time.Second && at < 14*time.Second) {
			p.push(make([]byte, kbps*1000/8/50/ts.PacketSize*ts.PacketSize), now, nil)
		}
		p.pull(now, func(d []byte, _ *ts.Program) {
			if last != 0 && at-last > 300*time.Millisecond {
				gaps = append(gaps, at-last)
			}
			last = at
			steady += len(d)
		})
	}
	if len(gaps) != 0 {
		t.Fatalf("the output stalled: %v", gaps)
	}
	if p.underruns != 0 {
		t.Fatalf("underruns: %d", p.underruns)
	}
	want := 18 * kbps * 1000 / 8 // 20 s minus the 2 s outage, minus what still waits
	if steady < want*85/100 {
		t.Fatalf("played %d bytes, expected about %d", steady, want)
	}
}

func TestPlayoutUnderrunsOnALongStallAndRecovers(t *testing.T) {
	t0 := time.Unix(1_700_000_000, 0)
	p := newPlayout(1 * time.Second)
	got := simulate(p, t0, 0, 30*time.Second, 2000, func(at time.Duration) bool { return !(at >= 10*time.Second && at < 16*time.Second) })
	if p.underruns == 0 {
		t.Fatal("a 6 s stall with a 1 s buffer must underrun")
	}
	if !p.playing {
		t.Fatal("it must resume once data returns")
	}
	if got < 2000*1000/8*15 {
		t.Fatalf("only %d bytes played", got)
	}
}

func TestPlayoutKeepsBackupTrimmedAndCarriesProgram(t *testing.T) {
	t0 := time.Unix(1_700_000_000, 0)
	p := newPlayout(time.Second)
	prog := &ts.Program{}
	p.push(pkts(7), t0, prog)
	for i := 1; i < 400; i++ { // 20 s of data that is never played
		p.push(pkts(7), t0.Add(time.Duration(i)*50*time.Millisecond), nil)
	}
	if age := t0.Add(400 * 50 * time.Millisecond).Sub(p.items[0].at); age > 2*time.Second {
		t.Fatalf("a waiting input must hold only about its target, holds %v", age)
	}
	if p.items[0].program != prog {
		t.Fatal("the structure of a dropped item must reach the next one")
	}
}

func TestPlayoutPlaysWholePacketsInOrder(t *testing.T) {
	t0 := time.Unix(1_700_000_000, 0)
	p := newPlayout(500 * time.Millisecond)
	for i := 0; i < 400; i++ {
		c := pkts(7)
		for j := 0; j < 7; j++ {
			c[j*ts.PacketSize] = 0x47
			c[j*ts.PacketSize+1] = byte((i*7 + j) >> 8)
			c[j*ts.PacketSize+2] = byte(i*7 + j)
		}
		p.push(c, t0.Add(time.Duration(i)*20*time.Millisecond), nil)
		p.pull(t0.Add(time.Duration(i)*20*time.Millisecond), func(d []byte, _ *ts.Program) {
			if len(d)%ts.PacketSize != 0 {
				t.Fatalf("partial packet: %d", len(d))
			}
		})
	}
	next := 0
	for at := 8 * time.Second; at < 20*time.Second; at += 5 * time.Millisecond {
		p.pull(t0.Add(at), func(d []byte, _ *ts.Program) {
			for o := 0; o < len(d); o += ts.PacketSize {
				seq := int(d[o+1])<<8 | int(d[o+2])
				if seq < next {
					t.Fatalf("out of order: %d after %d", seq, next)
				}
				next = seq
			}
		})
	}
}

// vbrSegments builds a variable-bitrate stream with a PCR every 40 ms: 40 packets per interval, 400 in the first
// interval of every 2 s (a large picture), cut into segments of segDur.
func vbrSegments(total, segDur time.Duration) [][]byte {
	pcrPkt := func(pcr uint64) []byte {
		p := make([]byte, ts.PacketSize)
		p[0], p[1], p[2], p[3] = 0x47, 0x01, 0x00, 0x20 // PID 0x100, adaptation only
		p[4], p[5] = 183, 0x10
		base, ext := pcr/300, pcr%300
		p[6], p[7], p[8], p[9] = byte(base>>25), byte(base>>17), byte(base>>9), byte(base>>1)
		p[10] = byte(base&1)<<7 | 0x7e | byte(ext>>8)
		p[11] = byte(ext)
		return p
	}
	data := make([]byte, ts.PacketSize)
	data[0], data[1], data[2], data[3] = 0x47, 0x01, 0x01, 0x10 // PID 0x101, payload
	var segs [][]byte
	var cur []byte
	step := 40 * time.Millisecond
	for at := time.Duration(0); at < total; at += step {
		if at > 0 && at%segDur == 0 {
			segs, cur = append(segs, cur), nil
		}
		cur = append(cur, pcrPkt(uint64(at.Seconds()*27e6))...)
		n := 40
		if at%(2*time.Second) == 0 {
			n = 400
		}
		for i := 0; i < n; i++ {
			cur = append(cur, data...)
		}
	}
	return append(segs, cur)
}

// A variable-bitrate stream delivered in whole segments must come out on its own clock: every PCR leaves at its
// time, not spread evenly over the bytes (which put the clock off by hundreds of milliseconds at every large
// picture and showed as a freeze on a modulator).
func TestPlayoutPlaysAVariableBitrateStreamOnItsClock(t *testing.T) {
	t0 := time.Unix(1_700_000_000, 0)
	p := newPlayout(8 * time.Second)
	segs := vbrSegments(40*time.Second, 6*time.Second)
	var lat []float64
	for at := time.Duration(0); at < 40*time.Second; at += 5 * time.Millisecond {
		now := t0.Add(at)
		if at%(6*time.Second) == 0 && at > 0 && int(at/(6*time.Second))-1 < len(segs) {
			p.push(segs[int(at/(6*time.Second))-1], now, nil) // a segment is available once it is complete
		}
		p.pull(now, func(d []byte, _ *ts.Program) {
			for o := 0; o+ts.PacketSize <= len(d); o += ts.PacketSize {
				if pcr, ok := ts.PCR(d[o : o+ts.PacketSize]); ok {
					lat = append(lat, at.Seconds()-float64(pcr)/27e6)
				}
			}
		})
	}
	if len(lat) < 400 {
		t.Fatalf("only %d PCRs played", len(lat))
	}
	lo, hi := lat[0], lat[0]
	for _, l := range lat {
		lo, hi = min(lo, l), max(hi, l)
	}
	if spread := hi - lo; spread > 0.05 { // a 5 ms tick and a gentle steer of the fill; before: seconds
		t.Fatalf("the stream's clock strays %.0f ms from the wall clock", spread*1000)
	}
	if p.underruns != 0 {
		t.Fatalf("underruns: %d", p.underruns)
	}
}

// After an outage that starts and ends part way through a second, the measured rate must stay at the source's rate:
// the partial seconds on either side of the gap are not whole seconds of data.
func TestPlayoutRateIgnoresPartialSecondsAroundAnOutage(t *testing.T) {
	t0 := time.Unix(1_700_000_000, 0).Add(300 * time.Millisecond) // not aligned to a second
	p := newPlayout(3 * time.Second)
	const kbps = 4000
	want := float64(kbps * 1000 / 8)
	slice := make([]byte, kbps*1000/8/50/ts.PacketSize*ts.PacketSize)
	worst := 0.0
	for at := time.Duration(0); at < 40*time.Second; at += 20 * time.Millisecond {
		if at >= 12*time.Second+400*time.Millisecond && at < 14*time.Second+700*time.Millisecond {
			continue // the outage
		}
		now := t0.Add(at)
		p.push(slice, now, nil)
		p.pull(now, func([]byte, *ts.Program) {})
		if at > 15*time.Second {
			if d := (want - p.rate) / want; d > worst {
				worst = d
			}
		}
	}
	if worst > 0.03 {
		t.Fatalf("the rate read %.1f%% low after the outage", worst*100)
	}
}

func TestPlayoutRateOfASparseSourceIsStillMeasured(t *testing.T) {
	t0 := time.Unix(1_700_000_000, 0)
	p := newPlayout(3 * time.Second)
	for at := time.Duration(0); at < 30*time.Second; at += 2 * time.Second { // one burst every other second
		p.push(make([]byte, 100*ts.PacketSize), t0.Add(at), nil)
	}
	if p.rate <= 0 {
		t.Fatal("no rate measured for a bursty source")
	}
}
