package ts

// CaptionState carries the parse of an H.264 stream's SEI across the packets of a PID for HideCaptions.
type CaptionState struct {
	zeros   int    // zero bytes just seen (for start codes and emulation prevention)
	state   byte   // what the next byte is, below
	value   int    // payload type or size being read
	left    int    // payload bytes still to skip
	started bool   // inside a NAL unit
	nalType byte
}

const (
	capScan    = iota // looking for a start code
	capNAL            // the next byte is a NAL header
	capType           // reading an SEI payload type
	capSize           // reading an SEI payload size
	capPayload        // skipping an SEI payload
)

// HideCaptions turns the user_data_registered_itu_t_t35 SEI messages of an H.264 payload (ATSC A/53 closed
// captions, also AFD and bar data) into user_data_unregistered ones, which decoders skip: the payload type byte goes
// from 4 to 5 in place, so no size changes and nothing has to be repacketized. Some television sets restart their
// decoder on caption data they do not like, even with captions off. payload is the TS payload of one packet, after
// the PES header when the packet starts a PES (the caller resets s then). It returns how many messages it changed.
func HideCaptions(payload []byte, s *CaptionState) (n int) {
	for i := 0; i < len(payload); i++ {
		b := payload[i]
		if s.zeros >= 2 && b == 1 {
			s.zeros, s.state = 0, capNAL
			continue
		}
		if s.zeros >= 2 && b == 3 && s.state >= capType {
			s.zeros = 0 // emulation prevention: not part of the SEI
			continue
		}
		if b == 0 {
			s.zeros++
		} else {
			s.zeros = 0
		}
		switch s.state {
		case capNAL:
			s.state = capScan
			if b&0x1F == 6 {
				s.state, s.value = capType, 0
			}
		case capType:
			if b == 0x80 && s.value == 0 {
				s.state = capScan // rbsp trailing bits: end of the SEI
				continue
			}
			s.value += int(b)
			if b != 0xFF {
				if s.value == 4 {
					payload[i] = 5
					n++
				}
				s.state, s.value = capSize, 0
			}
		case capSize:
			s.value += int(b)
			if b != 0xFF {
				s.left, s.state = s.value, capPayload
				if s.left == 0 {
					s.state, s.value = capType, 0
				}
			}
		case capPayload:
			s.left--
			if s.left <= 0 {
				s.state, s.value = capType, 0
			}
		}
	}
	return n
}

// PESPayloadOffset is where the elementary stream data starts in a packet that starts a PES, or -1.
func PESPayloadOffset(p []byte) int {
	off := PayloadOffset(p)
	if off < 0 || off+9 > PacketSize || p[off] != 0 || p[off+1] != 0 || p[off+2] != 1 {
		return -1
	}
	if e := off + 9 + int(p[off+8]); e <= PacketSize {
		return e
	}
	return -1
}
