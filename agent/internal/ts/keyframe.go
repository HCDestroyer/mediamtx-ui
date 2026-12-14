package ts

// RandomAccess reports the random_access_indicator of the adaptation field.
func RandomAccess(p []byte) bool {
	return HasAdaptation(p) && p[4] > 0 && p[5]&0x40 != 0
}

// StartsKeyframe reports whether a packet that starts a video PES (payload_unit_start_indicator set) begins a picture
// a decoder can start from: a sequence header or an IDR/IRAP picture, found in what this packet carries of the PES.
// streamType is the PMT stream_type: 0x01/0x02 MPEG-2, 0x1B H.264, 0x24 HEVC; others report false.
func StartsKeyframe(p []byte, streamType byte) bool {
	if !PUSI(p) {
		return false
	}
	off := PayloadOffset(p)
	if off < 0 || off+9 > PacketSize {
		return false
	}
	pl := p[off:]
	if pl[0] != 0 || pl[1] != 0 || pl[2] != 1 {
		return false
	}
	es := 9 + int(pl[8])
	if es >= len(pl) {
		return false
	}
	b := pl[es:]
	for i := 0; i+3 < len(b); i++ {
		if b[i] != 0 || b[i+1] != 0 || b[i+2] != 1 {
			continue
		}
		c := b[i+3]
		switch streamType {
		case 0x1B: // H.264: IDR slice or SPS
			if t := c & 0x1F; t == 5 || t == 7 {
				return true
			}
		case 0x24: // HEVC: IRAP picture, VPS or SPS
			if t := (c >> 1) & 0x3F; (t >= 16 && t <= 23) || t == 32 || t == 33 {
				return true
			}
		case 0x01, 0x02: // MPEG-1/2 video: sequence header
			if c == 0xB3 {
				return true
			}
		}
		i += 2
	}
	return false
}

// SetRandomAccess sets the random_access_indicator. A packet whose adaptation field has room for the flag is changed
// in place and spill is nil. Otherwise the flag needs one or two more bytes in the packet: the payload moves down to
// make room, and the bytes that no longer fit come back in spill, to be sent in the next packet of the PID
// (see SpillPacket).
func SetRandomAccess(p []byte) (spill []byte) {
	if HasAdaptation(p) && p[4] > 0 {
		p[5] |= 0x40
		return nil
	}
	if !HasPayload(p) {
		return nil
	}
	start := 4 // where the payload starts now
	grow := 2  // adaptation_field_length byte and flags byte
	if HasAdaptation(p) {
		start, grow = 5, 1 // an empty adaptation field: only the flags byte is missing
	}
	payload := append([]byte(nil), p[start:]...)
	keep := len(payload) - grow
	spill = payload[keep:]
	p[3] |= 0x20
	p[4], p[5] = 1, 0x40
	copy(p[6:], payload[:keep])
	return spill
}

// SpillPacket builds the packet that carries the bytes SetRandomAccess pushed out: same PID, the next continuity
// counter, no payload_unit_start_indicator, and an adaptation field of stuffing before those bytes.
func SpillPacket(pid uint16, cc byte, spill []byte) []byte {
	p := make([]byte, PacketSize)
	p[0], p[1], p[2], p[3] = SyncByte, byte(pid>>8)&0x1F, byte(pid), 0x30|cc&0x0F
	afLen := PacketSize - 5 - len(spill)
	p[4] = byte(afLen)
	if afLen > 0 {
		p[5] = 0
		for i := 6; i < 5+afLen; i++ {
			p[i] = 0xFF
		}
	}
	copy(p[5+afLen:], spill)
	return p
}

// StripPCR removes the PCR from a packet that carries one: the flag goes and its six bytes become stuffing.
func StripPCR(p []byte) {
	if _, ok := PCR(p); !ok {
		return
	}
	p[5] &^= 0x10
	// The fields after the PCR (OPCR, splice, private data, extension) move up so the field stays well formed.
	end := 5 + int(p[4])
	copy(p[6:end], p[12:end])
	for i := end - 6; i < end; i++ {
		p[i] = 0xFF
	}
}

// CapH264Level lowers the level_idc of the H.264 sequence parameter sets in a packet's payload to max when they
// declare more. tail holds the last bytes of the PID's previous payload, so a start code split across two packets is
// still found; the returned tail is kept for the next packet. A level byte that lies in the previous packet (already
// sent) cannot be changed and is left out. It reports how many level bytes were lowered.
func CapH264Level(payload, tail []byte, max byte) (newTail []byte, lowered int) {
	buf := append(append(make([]byte, 0, len(tail)+len(payload)), tail...), payload...)
	for i := 0; i+6 < len(buf); i++ {
		if buf[i] != 0 || buf[i+1] != 0 || buf[i+2] != 1 || buf[i+3]&0x1F != 7 {
			continue
		}
		if at := i + 6 - len(tail); at >= 0 && payload[at] > max {
			payload[at] = max
			lowered++
		}
	}
	keep := 6
	if len(buf) < keep {
		keep = len(buf)
	}
	return append([]byte(nil), buf[len(buf)-keep:]...), lowered
}
