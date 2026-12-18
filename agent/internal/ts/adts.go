package ts

// Some sources split AAC (ADTS) frames across PES packets: a PES begins with the tail of the frame before it and
// the next frame header comes a few hundred bytes in. Players that keep the leftover of the previous PES cope; a
// player that starts there has no previous PES, and hls.js then rejects the segment and asks for it again, forever.
//
// ADTSAligner rewrites one audio PID so every PES starts on a frame: the bytes before the first frame header of a
// PES go to the end of the PES before it. The timestamp of a PES belongs to the first frame that begins in it, so
// moving the tail keeps every timestamp right. A PES is held until the next one starts (a fraction of a second).

// ADTSHeaderAt reports whether an ADTS frame header starts at b[i], and its frame length.
func ADTSHeaderAt(b []byte, i int) (int, bool) {
	if i+7 > len(b) || b[i] != 0xFF || b[i+1]&0xF6 != 0xF0 {
		return 0, false
	}
	n := int(b[i+3]&0x03)<<11 | int(b[i+4])<<3 | int(b[i+5])>>5
	if n < 7 || b[i+2]>>2&0x0F > 12 { // sampling frequency index 13-15 are reserved
		return 0, false
	}
	return n, true
}

// firstADTS finds the first frame header in b. A header whose frame ends inside b must be followed by another
// header there, so a pair of bytes inside the audio data that only looks like a header is passed over.
func firstADTS(b []byte) int {
	for i := 0; i+7 <= len(b); i++ {
		n, ok := ADTSHeaderAt(b, i)
		if !ok {
			continue
		}
		if next := i + n; next+7 <= len(b) {
			if _, ok := ADTSHeaderAt(b, next); !ok {
				continue
			}
		}
		return i
	}
	return -1
}

const maxHeldPES = 256 << 10

// ADTSAligner realigns the PES packets of one ADTS audio PID. It must not be used on the PID that carries the PCR:
// its packets are rebuilt, and the adaptation fields of the input are not kept.
type ADTSAligner struct {
	pid  uint16
	cc   byte
	hdr  []byte // the PES header held (start code to the end of the optional fields), nil when none
	data []byte // its payload
	open bool   // packets of the current input PES go to data
	tail bool   // the current input PES is collecting the bytes before its first frame
	next []byte // header of the input PES being read, until its first frame shows up
	lead []byte // bytes of that PES before its first frame
}

// NewADTSAligner returns an aligner for pid.
func NewADTSAligner(pid uint16) *ADTSAligner { return &ADTSAligner{pid: pid} }

// Feed takes one packet of the PID and returns the packets to send in its place (often none: the PES is held).
func (a *ADTSAligner) Feed(p []byte) [][]byte {
	off := PayloadOffset(p)
	if off < 0 {
		return nil
	}
	var out [][]byte
	if PUSI(p) {
		e := PESPayloadOffset(p)
		if e < 0 {
			// A PES header that does not fit in its first packet: give up on this PES.
			a.tail, a.next, a.lead, a.open = false, nil, nil, false
			return nil
		}
		out = a.finishLead()
		a.next = append([]byte(nil), p[off:e]...)
		a.lead = append(a.lead[:0], p[e:]...)
		a.tail = true
		a.open = false
		return append(out, a.resolve()...)
	}
	switch {
	case a.tail:
		a.lead = append(a.lead, p[off:]...)
		return a.resolve()
	case a.open:
		a.data = append(a.data, p[off:]...)
		if len(a.data) > maxHeldPES {
			out = a.flush()
			a.open = false
		}
	}
	return out
}

// resolve looks for the first frame of the PES being read. Once found, the bytes before it close the held PES,
// which is sent, and the new PES is held from its first frame.
func (a *ADTSAligner) resolve() [][]byte {
	i := firstADTS(a.lead)
	if i < 0 {
		if len(a.lead) > maxHeldPES {
			a.tail, a.next, a.lead = false, nil, nil
		}
		return nil
	}
	if a.hdr != nil {
		a.data = append(a.data, a.lead[:i]...)
	}
	out := a.flush()
	a.hdr = a.next
	a.data = append(a.data[:0], a.lead[i:]...)
	a.next, a.lead, a.tail, a.open = nil, a.lead[:0], false, true
	return out
}

// finishLead deals with a PES in which no frame began before the next PES started: all of it belongs to the held
// PES (a PES without a frame start has no timestamp of its own).
func (a *ADTSAligner) finishLead() [][]byte {
	if !a.tail {
		return nil
	}
	if a.hdr != nil {
		a.data = append(a.data, a.lead...)
	}
	a.tail, a.next, a.lead = false, nil, a.lead[:0]
	return nil
}

// flush sends the held PES as packets and forgets it.
func (a *ADTSAligner) flush() [][]byte {
	if a.hdr == nil {
		return nil
	}
	pes := make([]byte, 0, len(a.hdr)+len(a.data))
	pes = append(pes, a.hdr...)
	pes = append(pes, a.data...)
	if n := len(pes) - 6; n <= 0xFFFF {
		pes[4], pes[5] = byte(n>>8), byte(n)
	} else {
		pes[4], pes[5] = 0, 0
	}
	if len(pes) > 6 {
		pes[6] |= 0x04 // data_alignment_indicator: the payload starts with a frame
	}
	a.hdr, a.data = nil, a.data[:0]
	return a.packets(pes)
}

func (a *ADTSAligner) packets(pes []byte) [][]byte {
	var out [][]byte
	for first := true; len(pes) > 0; first = false {
		p := make([]byte, PacketSize)
		p[0], p[1], p[2] = SyncByte, byte(a.pid>>8)&0x1F, byte(a.pid)
		if first {
			p[1] |= 0x40
		}
		n := min(len(pes), PacketSize-4)
		if n < PacketSize-4 {
			// The last piece: an adaptation field of stuffing fills the packet.
			n = min(len(pes), PacketSize-5)
			af := PacketSize - 5 - n
			p[3] = 0x30 | a.cc
			p[4] = byte(af)
			if af > 0 {
				p[5] = 0
				for i := 6; i < 5+af; i++ {
					p[i] = 0xFF
				}
			}
			copy(p[5+af:], pes[:n])
		} else {
			p[3] = 0x10 | a.cc
			copy(p[4:], pes[:n])
		}
		a.cc = (a.cc + 1) & 0x0F
		pes = pes[n:]
		out = append(out, p)
	}
	return out
}
