package ts

// PESTime returns the time a PES that starts in packet p is decoded at: its DTS, or its PTS when it carries no DTS
// (ISO/IEC 13818-1, 2.4.3.7), in 27 MHz ticks like a PCR. ok is false when p does not start a PES with a timestamp.
func PESTime(p []byte) (ticks uint64, ok bool) {
	if !PUSI(p) {
		return 0, false
	}
	off := PayloadOffset(p)
	if off < 0 || off+14 > PacketSize {
		return 0, false
	}
	h := p[off:]
	if h[0] != 0 || h[1] != 0 || h[2] != 1 {
		return 0, false
	}
	switch h[3] {
	case 0xBC, 0xBE, 0xBF, 0xF0, 0xF1, 0xFF, 0xF2, 0xF8: // streams without the optional header
		return 0, false
	}
	flags := h[7] >> 6
	at := 9
	switch flags {
	case 2: // PTS only
	case 3: // PTS and DTS: the DTS follows
		if off+19 > PacketSize {
			return 0, false
		}
		at = 14
	default:
		return 0, false
	}
	b := h[at : at+5]
	if b[0]&1 == 0 || b[2]&1 == 0 || b[4]&1 == 0 {
		return 0, false // marker bits missing: not a timestamp
	}
	v := uint64(b[0]>>1&7)<<30 | uint64(b[1])<<22 | uint64(b[2]>>1)<<15 | uint64(b[3])<<7 | uint64(b[4]>>1)
	return v * 300, true
}
