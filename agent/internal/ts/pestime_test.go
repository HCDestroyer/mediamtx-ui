package ts

import "testing"

// pesPacket builds a packet starting a PES with a PTS and, if dts > 0, a DTS (90 kHz units).
func pesPacket(pts, dts uint64) []byte {
	p := make([]byte, PacketSize)
	p[0], p[1], p[2], p[3] = SyncByte, 0x41, 0x00, 0x10
	h := p[4:]
	h[0], h[1], h[2], h[3] = 0, 0, 1, 0xE0
	h[6] = 0x80
	put := func(b []byte, prefix byte, v uint64) {
		b[0] = prefix<<4 | byte(v>>29)&0x0E | 1
		b[1] = byte(v >> 22)
		b[2] = byte(v>>14)&0xFE | 1
		b[3] = byte(v >> 7)
		b[4] = byte(v<<1) | 1
	}
	if dts > 0 {
		h[7], h[8] = 0xC0, 10
		put(h[9:], 3, pts)
		put(h[14:], 1, dts)
	} else {
		h[7], h[8] = 0x80, 5
		put(h[9:], 2, pts)
	}
	return p
}

func TestPESTimeTakesTheDTSWhenThereIsOne(t *testing.T) {
	if v, ok := PESTime(pesPacket(8_000_000_000, 7_999_990_000)); !ok || v != 7_999_990_000*300 {
		t.Fatalf("got %d %v", v, ok)
	}
	if v, ok := PESTime(pesPacket(123456, 0)); !ok || v != 123456*300 {
		t.Fatalf("got %d %v", v, ok)
	}
	p := pesPacket(123456, 0)
	p[1] &^= 0x40 // not the start of a PES
	if _, ok := PESTime(p); ok {
		t.Fatal("a continuation packet has no timestamp")
	}
	p = pesPacket(123456, 0)
	p[4+7] = 0 // no timestamp flags
	if _, ok := PESTime(p); ok {
		t.Fatal("a PES without PTS has no timestamp")
	}
}
