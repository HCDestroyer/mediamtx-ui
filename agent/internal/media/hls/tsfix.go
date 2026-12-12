package hls

const (
	packetSize = 188
	syncByte   = 0x47
	// syncWindow is how far into a segment the first packet is looked for (ID3 tags, padding).
	syncWindow = 4096
)

// cleanTS compacts a segment in place into whole transport-stream packets. Leading bytes before the first packet
// (an ID3 tag, zero padding), garbage between packets and a partial packet at the end are dropped. It returns
// nil when no packet boundary is found near the start: the segment is not MPEG-TS.
func cleanTS(b []byte) []byte {
	start := findSync(b, 0, syncWindow)
	if start < 0 {
		return nil
	}
	w := 0
	for r := start; r+packetSize <= len(b); {
		if b[r] != syncByte {
			next := findSync(b, r+1, len(b))
			if next < 0 {
				break
			}
			r = next
			continue
		}
		if w != r {
			copy(b[w:w+packetSize], b[r:r+packetSize])
		}
		w += packetSize
		r += packetSize
	}
	if w == 0 {
		return nil
	}
	return b[:w]
}

// findSync returns the first offset in [from, limit) that starts a packet: a sync byte followed by sync bytes one
// and two packets later, or by as many as the data still holds when it is shorter.
func findSync(b []byte, from, limit int) int {
	for i := from; i < len(b) && i < limit; i++ {
		if b[i] != syncByte {
			continue
		}
		if i+packetSize > len(b) {
			return -1 // not even one whole packet left
		}
		ok := true
		for k := 1; k <= 2 && i+k*packetSize < len(b); k++ {
			if b[i+k*packetSize] != syncByte {
				ok = false
				break
			}
		}
		if ok {
			return i
		}
	}
	return -1
}
