package ts

// KeepAudio returns the segment with only the audio in lang: the other audio streams leave the PMT and their
// packets are dropped, so a player that plays the first audio it finds (hls.js, most TVs) plays that language. The
// segment comes back as it is when it has no audio in lang, or when that audio is already the first one.
func KeepAudio(seg []byte, lang string) []byte {
	if !ValidLanguage(lang) || len(seg)%PacketSize != 0 {
		return seg
	}
	pmtPID, pmt := findPMT(seg)
	if pmt == nil {
		return seg
	}
	keep, first := uint16(0), uint16(0)
	drop := map[uint16]bool{}
	for _, es := range pmt.Streams {
		if kind, _ := ClassifyStream(es); kind != KindAudio {
			continue
		}
		if first == 0 {
			first = es.PID
		}
		if keep == 0 && Language(es.Descriptors) == lang {
			keep = es.PID
		} else {
			drop[es.PID] = true
		}
	}
	if keep == 0 || keep == first {
		return seg
	}
	out := *pmt
	out.Version = (pmt.Version + 1) & 0x1F // never mistaken for the full PMT a player may have seen before
	out.Streams = nil
	for _, es := range pmt.Streams {
		if !drop[es.PID] {
			out.Streams = append(out.Streams, es)
		}
	}
	section := BuildPMT(out)
	res := make([]byte, 0, len(seg))
	var cc byte
	for i := 0; i+PacketSize <= len(seg); i += PacketSize {
		p := seg[i : i+PacketSize]
		pid := PID(p)
		switch {
		case drop[pid]:
		case pid == pmtPID:
			if PUSI(p) {
				for _, q := range SectionPackets(pmtPID, section, &cc) {
					res = append(res, q...)
				}
			}
		default:
			res = append(res, p...)
		}
	}
	return res
}

// findPMT reads the PAT and the first complete PMT of a segment.
func findPMT(seg []byte) (uint16, *PMT) {
	var pmtPID uint16
	var patAsm, pmtAsm Assembler
	for i := 0; i+PacketSize <= len(seg); i += PacketSize {
		p := seg[i : i+PacketSize]
		switch pid := PID(p); {
		case pid == PIDPAT && pmtPID == 0:
			for _, sec := range patAsm.Push(p) {
				if pat, err := ParsePAT(sec); err == nil {
					for _, pid := range pat.Programs {
						pmtPID = pid
						break
					}
				}
			}
		case pid == pmtPID && pmtPID != 0:
			for _, sec := range pmtAsm.Push(p) {
				if pmt, err := ParsePMT(sec); err == nil {
					return pmtPID, pmt
				}
			}
		}
	}
	return 0, nil
}
