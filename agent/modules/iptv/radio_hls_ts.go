package iptv

import (
	"nodo/agent/internal/media"
	"nodo/agent/internal/ts"
)

// Stream types of the audio a station takes out of a transport stream.
const (
	tsMPEG1Audio = 0x03
	tsMPEG2Audio = 0x04
	tsAAC        = 0x0f // AAC in ADTS
)

// tsAudio is the same reader Nodo Radio uses for its TS sources (modules/radio/tsaudio.go): modules do not import
// each other, so the HLS radios keep their own copy.
//
// tsAudio takes the first AAC (ADTS) or MPEG audio track of the first program out of an MPEG transport stream, as
// the bytes an Icecast source would send. Video and other tracks are dropped.
type tsAudio struct {
	align    media.Aligner
	pat, pmt ts.Assembler
	program  uint16
	pmtPID   uint16 // 0 until the PAT is read (PID 0 is never a PMT)
	pid      uint16 // the audio track; 0 until the PMT names one
	started  bool   // a PES start was seen on the audio PID
	// other is the stream type of an audio track that was found but is not read (LATM, Opus, AC-3…), for the log.
	other byte
	out   []byte
}

// write feeds transport-stream bytes and returns the audio bytes found, valid until the next call.
func (d *tsAudio) write(data []byte) []byte {
	d.out = d.out[:0]
	d.align.Write(data, func(chunk []byte) {
		for i := 0; i+ts.PacketSize <= len(chunk); i += ts.PacketSize {
			d.packet(chunk[i : i+ts.PacketSize])
		}
	})
	return d.out
}

func (d *tsAudio) packet(p []byte) {
	pid := ts.PID(p)
	switch {
	case pid == 0:
		for _, sec := range d.pat.Push(p) {
			pat, err := ts.ParsePAT(sec)
			if err != nil {
				continue
			}
			var program, pmt uint16
			for n, pp := range pat.Programs {
				if program == 0 || n < program {
					program, pmt = n, pp
				}
			}
			if pmt != 0 && pmt != d.pmtPID {
				d.program, d.pmtPID, d.pid, d.started = program, pmt, 0, false
				d.pmt = ts.Assembler{}
			}
		}
	case pid == d.pmtPID && d.pmtPID != 0:
		for _, sec := range d.pmt.Push(p) {
			pmt, err := ts.ParsePMT(sec)
			if err != nil || pmt.Program != d.program {
				continue
			}
			audio, other := uint16(0), byte(0)
			for _, es := range pmt.Streams {
				switch es.StreamType {
				case tsAAC, tsMPEG1Audio, tsMPEG2Audio:
					if audio == 0 {
						audio = es.PID
					}
				default:
					if kind, _ := ts.ClassifyStream(es); kind == ts.KindAudio && other == 0 {
						other = es.StreamType
					}
				}
			}
			if audio != d.pid {
				d.pid, d.started = audio, false
			}
			d.other = other
		}
	case pid == d.pid && d.pid != 0:
		if ts.PUSI(p) {
			off := ts.PESPayloadOffset(p)
			if off < 0 {
				d.started = false
				return
			}
			d.started = true
			d.out = append(d.out, p[off:]...)
			return
		}
		if !d.started {
			return
		}
		if off := ts.PayloadOffset(p); off >= 0 {
			d.out = append(d.out, p[off:]...)
		}
	}
}
