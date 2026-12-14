package ts

import (
	"bytes"
	"testing"
)

func pes(streamType byte, af int, es ...byte) []byte {
	p := make([]byte, PacketSize)
	p[0], p[1], p[2], p[3] = SyncByte, 0x41, 0x00, 0x10
	off := 4
	if af >= 0 {
		p[3] |= 0x20
		p[4] = byte(af)
		if af > 0 {
			p[5] = 0
			for i := 6; i < 5+af; i++ {
				p[i] = 0xFF
			}
		}
		off = 5 + af
	}
	pl := append([]byte{0, 0, 1, 0xE0, 0, 0, 0x80, 0x80, 5, 0x21, 0, 1, 0, 1}, es...)
	for i := off; i < PacketSize; i++ {
		p[i] = byte(i)
	}
	copy(p[off:], pl)
	return p
}

func TestStartsKeyframe(t *testing.T) {
	cases := []struct {
		name string
		st   byte
		es   []byte
		want bool
	}{
		{"h264 idr", 0x1B, []byte{0, 0, 0, 1, 0x09, 0xF0, 0, 0, 0, 1, 0x65, 0x88}, true},
		{"h264 sps", 0x1B, []byte{0, 0, 1, 0x09, 0xF0, 0, 0, 1, 0x67, 0x64}, true},
		{"h264 p", 0x1B, []byte{0, 0, 1, 0x09, 0xF0, 0, 0, 1, 0x41, 0x9A}, false},
		{"hevc idr", 0x24, []byte{0, 0, 1, 0x46, 0x01, 0, 0, 1, 0x26, 0x01}, true},
		{"hevc vps", 0x24, []byte{0, 0, 1, 0x40, 0x01}, true},
		{"hevc trail", 0x24, []byte{0, 0, 1, 0x02, 0x01}, false},
		{"mpeg2 seq", 0x02, []byte{0, 0, 1, 0xB3, 0x2D}, true},
		{"mpeg2 pic", 0x02, []byte{0, 0, 1, 0x00, 0x2D}, false},
		{"audio type", 0x0F, []byte{0, 0, 1, 0x65}, false},
	}
	for _, c := range cases {
		if got := StartsKeyframe(pes(c.st, -1, c.es...), c.st); got != c.want {
			t.Errorf("%s: got %v", c.name, got)
		}
	}
}

func TestSetRandomAccessKeepsThePayload(t *testing.T) {
	for _, af := range []int{-1, 0, 1, 20} {
		p := pes(0x1B, af, 0, 0, 1, 0x65)
		orig := append([]byte(nil), p...)
		before := append([]byte(nil), p[PayloadOffset(p):]...)
		spill := SetRandomAccess(p)
		if !RandomAccess(p) || !PUSI(p) || PID(p) != PID(orig) || CC(p) != CC(orig) {
			t.Fatalf("af %d: flag or header wrong", af)
		}
		after := append(append([]byte(nil), p[PayloadOffset(p):]...), spill...)
		if !bytes.Equal(after, before) {
			t.Fatalf("af %d: payload changed", af)
		}
		wantSpill := map[int]int{-1: 2, 0: 1, 1: 0, 20: 0}[af]
		if len(spill) != wantSpill {
			t.Fatalf("af %d: spill %d bytes, want %d", af, len(spill), wantSpill)
		}
		if spill != nil {
			sp := SpillPacket(PID(p), 3, spill)
			if PUSI(sp) || CC(sp) != 3 || !bytes.Equal(sp[PayloadOffset(sp):], spill) || PID(sp) != PID(p) {
				t.Fatalf("af %d: spill packet wrong", af)
			}
		}
	}
}

func TestStripPCRKeepsTheFieldsAfterIt(t *testing.T) {
	p := make([]byte, PacketSize)
	p[0], p[3] = SyncByte, 0x30
	p[4], p[5] = 9, 0x12 // PCR + private data flag (0x02), private length 1, 1 byte
	SetPCR(p, 12345)
	p[12], p[13] = 1, 0xAB
	StripPCR(p)
	if _, ok := PCR(p); ok || p[5] != 0x02 || p[6] != 1 || p[7] != 0xAB || p[4] != 9 {
		t.Fatalf("got % x", p[4:14])
	}
	for i := 8; i < 14; i++ {
		if p[i] != 0xFF {
			t.Fatalf("byte %d = %x, want stuffing", i, p[i])
		}
	}
}

func TestCapH264Level(t *testing.T) {
	sps := []byte{0, 0, 0, 1, 0x67, 0x64, 0x00, 42, 0xAC, 0, 0, 1, 0x68, 0xEE}
	p := append([]byte(nil), sps...)
	tail, n := CapH264Level(p, nil, 40)
	if n != 1 || p[7] != 40 || len(tail) != 6 {
		t.Fatalf("n=%d level=%d", n, p[7])
	}
	if _, n := CapH264Level(append([]byte(nil), sps...), nil, 42); n != 0 {
		t.Fatal("a level already within the cap is left alone")
	}
	// Start code at the end of one payload, level in the next one.
	a, b := append([]byte(nil), sps[:6]...), append([]byte(nil), sps[6:]...)
	tail, _ = CapH264Level(a, nil, 40)
	if _, n := CapH264Level(b, tail, 40); n != 1 || b[1] != 40 {
		t.Fatalf("split SPS: n=%d level=%d", n, b[1])
	}
	// A level that already went out in the previous packet is not counted.
	a, b = append([]byte(nil), sps[:8]...), append([]byte(nil), sps[8:]...)
	CapH264Level(a[:0], nil, 40)
	tail = a[2:8]
	if _, n := CapH264Level(b, tail, 40); n != 0 {
		t.Fatal("cannot change a byte already sent")
	}
}
