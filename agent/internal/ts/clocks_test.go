package ts

import (
	"bytes"
	"testing"
)

// frame is the first packet of a picture, with its time and, now and then, a clock.
func frame(cc byte, t uint64, clock bool) []byte {
	p := bytes.Repeat([]byte{0xFF}, PacketSize)
	p[0], p[1], p[2], p[3] = SyncByte, 0x41, 0, 0x10|cc
	at := 4
	if clock {
		p[3] |= 0x20
		p[4], p[5] = 7, 0x10
		SetPCR(p, t*300+3000)
		at = 12
	}
	copy(p[at:], []byte{0, 0, 1, 0xE0, 0, 0, 0x80, 0x80, 5, 0x21 | byte(t>>29)&0x0E, byte(t >> 22), byte(t>>14) | 1, byte(t >> 7), byte(t<<1) | 1})
	return p
}

func TestClocks(t *testing.T) {
	for _, first := range []uint64{90000, 1<<33 - 45000} { // the second goes round in the middle
		var c Clocks
		var in, out []byte
		for i := range uint64(60) { // two seconds at 30 a second, a clock each second
			b := frame(byte(i)&15, (first+i*3000)%(1<<33), i%30 == 0)
			in, out = append(in, b...), append(out, c.Add(b)...)
		}
		last, n, kept := uint64(0), 0, []byte(nil)
		for i := 0; i < len(out); i += PacketSize {
			p := out[i : i+PacketSize]
			if v, ok := PCR(p); ok {
				if step := PCRStep(last, v); n > 0 && (step <= 0 || step > 0.1) {
					t.Errorf("a clock %.3f s after the one before", step)
				}
				last, n = v, n+1
			}
			if HasPayload(p) {
				kept = append(kept, p...)
			} else if i > 0 && p[3]&15 != out[i-PacketSize+3]&15 {
				t.Error("the count of the packets is broken")
			}
		}
		if n < 25 || !bytes.Equal(kept, in) {
			t.Errorf("%d clocks, and what was there is the same: %v", n, bytes.Equal(kept, in))
		}
	}
	// One with enough clocks, or with none, is left as it is, and a jump is not filled.
	var full, none, jump Clocks
	for i := range uint64(30) {
		if b := frame(byte(i)&15, i*3000, true); &full.Add(b)[0] != &b[0] {
			t.Error("it had its clocks")
		}
		if b := frame(byte(i)&15, i*3000, false); &none.Add(b)[0] != &b[0] {
			t.Error("it has no clock to follow")
		}
	}
	jump.Add(frame(0, 900000, true))
	for _, at := range []uint64{0, 90000 * 60} {
		if b := frame(1, at, false); len(jump.Add(b)) != PacketSize {
			t.Error("a jump is filled")
		}
	}
}

func FuzzClocks(f *testing.F) {
	f.Add(append(frame(0, 9000, true), frame(1, 90000, false)...))
	f.Fuzz(func(t *testing.T, b []byte) {
		var c Clocks
		if out := c.Add(b); len(out) < len(b) || (len(out)-len(b))%PacketSize != 0 {
			t.Errorf("%d of %d", len(out), len(b))
		}
	})
}
