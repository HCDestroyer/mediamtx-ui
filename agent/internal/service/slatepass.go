package service

import "nodo/agent/internal/ts"

// slatePass puts the waiting screen of a passthrough service on the program of the input that was playing before it:
// the same program number, PMT PID and video and audio PIDs, so receivers tuned to the channel keep it. The PMT names
// the clip's own codecs (a receiver must not try to decode H.264 as HEVC) with a new version, so receivers read it
// again; the clip's other tables are dropped. Nothing of the original stream is needed beyond its program.
type slatePass struct {
	pidMap  map[uint16]uint16 // clip PID -> output PID
	clipPMT uint16
	pat     []byte // sections
	pmt     []byte
	cc      map[uint16]byte
	flagged map[uint16]bool // the discontinuity indicator was already set on the PID
}

// Defaults used when no input has played since the service started.
const (
	slatePassProgram = 1
	slatePassPMT     = 4096
	slatePassVideo   = 256
	slatePassAudio   = 257
)

// newSlatePass maps the clip's program onto target (nil: the defaults). It returns nil while the clip's program is not
// known yet.
func newSlatePass(target, clip *ts.Program) *slatePass {
	if clip == nil {
		return nil
	}
	number, pmtPID, video, audio, version := uint16(slatePassProgram), uint16(slatePassPMT), uint16(slatePassVideo), uint16(slatePassAudio), byte(0)
	if target != nil {
		number, pmtPID, version = target.Number, target.PMTPID, (target.Version+1)&0x1f
		if v := firstOf(target, ts.KindVideo); v != 0 {
			video = v
		}
		if a := firstOf(target, ts.KindAudio); a != 0 {
			audio = a
		}
		if audio == video { // a radio-like source: keep the two apart
			audio = video + 1
		}
	}
	s := &slatePass{pidMap: map[uint16]uint16{}, clipPMT: clip.PMTPID, cc: map[uint16]byte{}, flagged: map[uint16]bool{}}
	pmt := ts.PMT{Program: number, Version: version}
	for _, st := range clip.Streams {
		var out uint16
		switch {
		case st.Kind == ts.KindVideo && !s.mapped(video):
			out = video
		case st.Kind == ts.KindAudio && !s.mapped(audio):
			out = audio
		default:
			continue // anything else the clip carries is not part of the waiting screen
		}
		s.pidMap[st.PID] = out
		pmt.Streams = append(pmt.Streams, ts.ESInfo{StreamType: st.Type, PID: out})
	}
	pmt.PCRPID = s.pidMap[clip.PCRPID]
	if pmt.PCRPID == 0 {
		pmt.PCRPID = video
	}
	s.pat = ts.BuildPAT(1, version, number, pmtPID)
	s.pmt = ts.BuildPMT(pmt)
	s.pidMap[clip.PMTPID] = pmtPID
	return s
}

func (s *slatePass) mapped(out uint16) bool {
	for _, v := range s.pidMap {
		if v == out {
			return true
		}
	}
	return false
}

func firstOf(p *ts.Program, k ts.Kind) uint16 {
	for _, st := range p.Streams {
		if st.Kind == k {
			return st.PID
		}
	}
	return 0
}

// process rewrites one packet of the clip and hands the result to out (the slice is reused).
func (s *slatePass) process(p []byte, scratch []byte, out func([]byte)) {
	pid := ts.PID(p)
	switch {
	case pid == 0 && ts.PUSI(p): // where the clip has its PAT, ours goes
		s.section(0, s.pat, out)
		return
	case pid == s.clipPMT:
		if ts.PUSI(p) {
			s.section(s.pidMap[pid], s.pmt, out)
		}
		return
	}
	to, ok := s.pidMap[pid]
	if !ok {
		return
	}
	buf := scratch[:ts.PacketSize]
	copy(buf, p)
	ts.SetPID(buf, to)
	cc := s.cc[to]
	if ts.HasPayload(buf) {
		cc = (cc + 1) & 0x0f
		s.cc[to] = cc
	}
	ts.SetCC(buf, cc)
	if !s.flagged[to] && ts.SetDiscontinuity(buf) {
		s.flagged[to] = true
	}
	out(buf)
}

func (s *slatePass) section(pid uint16, sec []byte, out func([]byte)) {
	cc := s.cc[pid] + 1
	for _, pkt := range ts.SectionPackets(pid, sec, &cc) {
		out(pkt)
	}
	s.cc[pid] = (cc - 1) & 0x0f
}
