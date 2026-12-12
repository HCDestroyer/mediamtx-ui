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
	b := make([]byte, 0)
	for i := 0; i < 400; i++ {
		c := pkts(7)
		for j := 0; j < 7; j++ {
			c[j*ts.PacketSize] = 0x47
			c[j*ts.PacketSize+1] = byte((i*7 + j) >> 8)
			c[j*ts.PacketSize+2] = byte(i*7 + j)
		}
		b = append(b, c...)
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
