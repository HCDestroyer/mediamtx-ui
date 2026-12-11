package media

import (
	"context"
	"testing"
	"time"

	"nodo/agent/internal/ts"
)

// A source that delivers a second of video at once must leave the SRT stage spread out, not as one burst.
func TestPacedBatchesSpreadsABurst(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	in := make(chan []byte, 8)
	out := pacedBatches(ctx, in, 100*time.Millisecond)
	pk := make([]byte, 0, 1000*ts.PacketSize)
	for i := 0; i < 1000; i++ { // PCR PID 0x100, one PCR every 20 packets, 1 ms apart on the stream's clock
		p := make([]byte, ts.PacketSize)
		p[0], p[1], p[2], p[3] = 0x47, 0x01, 0x00, 0x30
		p[4], p[5] = 7, 0x10
		pcr := uint64(i/20) * 27000 // 27 MHz ticks, 1 ms per 20 packets
		base := pcr / 300
		p[6], p[7], p[8], p[9] = byte(base>>25), byte(base>>17), byte(base>>9), byte(base>>1)
		p[10], p[11] = byte(base<<7)|0x7e, 0
		pk = append(pk, p...)
	}
	in <- pk
	start := time.Now()
	first, total := time.Duration(0), 0
	for total < len(pk)/2 && time.Since(start) < 3*time.Second {
		select {
		case b := <-out:
			if total == 0 {
				first = time.Since(start)
			}
			total += len(b)
		case <-time.After(3 * time.Second):
		}
	}
	if total < len(pk)/2 {
		t.Fatalf("only %d of %d bytes came out", total, len(pk))
	}
	if first < 50*time.Millisecond {
		t.Fatalf("the first data left after %v: the burst was not held back", first)
	}
}
