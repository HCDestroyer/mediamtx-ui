package stabilizer

import (
	"fmt"
	"strings"
	"time"

	"nodo/agent/internal/ts"
)

const (
	psiInterval = 100 * time.Millisecond // PAT and PMT, ETSI TR 101 211
	sdtInterval = time.Second
	// nitInterval keeps the NIT well inside the 10 s DVB allows, so a scan finds it fast.
	nitInterval = 2 * time.Second
	// eitInterval repeats the present/following events as EN 300 468 asks of the actual stream (at most 2 s).
	eitInterval = 2 * time.Second
)

// Stabilizer turns the packets of whichever input is active into a stream with a fixed structure.
// It is driven by a single goroutine (the service loop) and is not safe for concurrent use.
type Stabilizer struct {
	profile Profile
	program *ts.Program
	rules   []MapRule // per-input overrides of the input being played
	res     []resolved
	byIn    map[uint16]uint16 // input PID -> output PID
	pcrOut  uint16
	// pcrIn is the input PID that carries the clock. When clockMoved, the clock goes out on a video PID (pcrOut)
	// instead of the PID it came on: some players and HLS packagers only follow a clock on the video.
	pcrIn      uint16
	clockMoved bool
	videoType  map[uint16]byte   // input PID -> stream_type, for the inputs that feed a video PID
	raiSeen    map[uint16]bool   // the source marks its keyframes itself on this input PID
	spsTail    map[uint16][]byte // end of the previous payload of each video input PID, for the level rewrite
	captions   map[uint16]*ts.CaptionState

	next        map[uint16]byte // next continuity counter per output PID
	last        map[uint16]byte // last counter used, for packets without payload
	seen        map[uint16]bool
	pendingDisc map[uint16]bool
	lastPCRIn   uint64 // last PCR of the active input, to tell a real jump of its clock from a stray flag
	havePCRIn   bool

	lastType map[uint16]byte
	lastDesc map[uint16][]byte

	patCC, pmtCC, sdtCC, nitCC byte
	// The present/following EIT of the input's program goes out as the output service's (see takeEIT).
	eitAsm           ts.Assembler
	eitSec           [2][]byte
	eitCC            byte
	lastEIT          time.Time
	pmtVersion       byte
	pmtBody          []byte // last PMT built with version 0, to detect changes
	lastPSI, lastSDT time.Time
	lastNIT          time.Time

	cbrStart time.Time
	cbrSent  uint64
	mux      *cbrMux // schedules the stream into the slots of a constant rate; nil without one
	scratch  [ts.PacketSize]byte

	// Counters for the status view.
	OutPackets  uint64
	NullPackets uint64
	// StrayDiscontinuities counts discontinuity flags of the source dropped because the clock did not jump.
	StrayDiscontinuities uint64
	// BackPCRs counts PCRs left out because they stepped back a little (without a constant rate).
	BackPCRs uint64
	// MovedPCRs counts PCRs carried from the PID they came on to the video PID.
	MovedPCRs uint64
	// MarkedKeyframes counts keyframes given the random_access_indicator the source left out.
	MarkedKeyframes uint64
	// LoweredLevels counts H.264 sequence parameter sets whose level was lowered to the profile's H264Level.
	LoweredLevels uint64
	// HiddenCaptions counts SEI caption messages turned into skipped data (hideCaptions).
	HiddenCaptions uint64
}

// New creates a stabilizer for a profile.
func New(profile Profile) (*Stabilizer, error) {
	if err := profile.Validate(); err != nil {
		return nil, err
	}
	s := &Stabilizer{
		next: map[uint16]byte{}, last: map[uint16]byte{}, seen: map[uint16]bool{},
		pendingDisc: map[uint16]bool{}, lastType: map[uint16]byte{}, lastDesc: map[uint16][]byte{}, eitAsm: ts.Assembler{Table: ts.TableEITPF},
		raiSeen: map[uint16]bool{}, spsTail: map[uint16][]byte{}, captions: map[uint16]*ts.CaptionState{},
	}
	s.profile = profile
	s.remap()
	return s, nil
}

// SetProfile replaces the output structure while running. Counters keep going, so a
// change of selectors or PIDs does not break continuity of the PIDs that stay.
func (s *Stabilizer) SetProfile(profile Profile) error {
	if err := profile.Validate(); err != nil {
		return err
	}
	s.profile = profile
	s.remap()
	return nil
}

// SetCBR changes the constant bitrate while running (0 stops padding). The padding clock restarts so the change
// does not cause a burst of nulls to catch up.
func (s *Stabilizer) SetCBR(kbps int) {
	if kbps == s.profile.CBRKbps {
		return
	}
	s.profile.CBRKbps = kbps
	s.cbrStart, s.cbrSent = time.Time{}, 0
}

// SetRules sets the map rules of the input that is about to be played. Call it before SetProgram when the active
// input changes.
func (s *Stabilizer) SetRules(rules []MapRule) { s.rules = rules }

// SetProgram tells the stabilizer what the active input looks like now. `switched` marks a change of
// input (failover): the next packet of each output PID that can carry it gets the discontinuity flag.
// A change of the same input (new PIDs or languages) is followed without any flag.
func (s *Stabilizer) SetProgram(program *ts.Program, switched bool) {
	s.program = program
	s.remap()
	if switched {
		s.havePCRIn = false
		s.raiSeen = map[uint16]bool{}
		s.spsTail = map[uint16][]byte{}
		s.captions = map[uint16]*ts.CaptionState{}
		for _, r := range s.res {
			s.pendingDisc[r.out.PID] = true
		}
		if s.pcrOut != 0 {
			s.pendingDisc[s.pcrOut] = true
		}
	}
}

// remap recomputes which input PID feeds which output PID.
func (s *Stabilizer) remap() {
	s.res = resolve(s.profile, s.program, s.rules)
	s.byIn = map[uint16]uint16{}
	esOut := map[uint16]bool{}
	for _, r := range s.res {
		esOut[r.out.PID] = true
		if r.has {
			s.byIn[r.in.PID] = r.out.PID
		}
	}
	// The clock must come out on the PID the PMT names as PCR_PID.
	s.pcrOut = 0
	if s.program != nil {
		for _, r := range s.res {
			if r.has && r.in.PID == s.program.PCRPID {
				s.pcrOut = r.out.PID
			}
		}
		if s.pcrOut == 0 && s.program.PCRPID != 0 && s.profile.PCRPID != 0 && !esOut[s.profile.PCRPID] {
			// The source keeps its clock on a PID of its own: give it one in the output too.
			s.byIn[s.program.PCRPID] = s.profile.PCRPID
			s.pcrOut = s.profile.PCRPID
		}
	}
	if s.pcrOut == 0 {
		s.pcrOut = s.defaultPCR()
	}
	s.videoType = map[uint16]byte{}
	firstVideo := uint16(0)
	for _, r := range s.res {
		if r.has && r.out.Kind == ts.KindVideo {
			s.videoType[r.in.PID] = r.in.Type
			if firstVideo == 0 {
				firstVideo = r.out.PID
			}
		}
	}
	// A source that keeps its clock on the audio (or on a PID of its own) gets it on the video in the output. The
	// PIDs stay as they are: only the PCR moves, and the PMT names the video as PCR_PID.
	s.pcrIn, s.clockMoved = 0, false
	if s.program != nil && s.program.PCRPID != 0 && s.profile.PCRPID == 0 && !s.profile.KeepPCRPID && firstVideo != 0 {
		s.pcrIn = s.program.PCRPID
		if out, ok := s.byIn[s.pcrIn]; !ok || s.kindOf(out) != ts.KindVideo {
			s.pcrOut, s.clockMoved = firstVideo, true
		}
	}
}

func (s *Stabilizer) kindOf(pid uint16) ts.Kind {
	for _, st := range s.profile.Streams {
		if st.PID == pid {
			return st.Kind
		}
	}
	return ""
}

func (s *Stabilizer) defaultPCR() uint16 {
	if s.profile.PCRPID != 0 {
		return s.profile.PCRPID
	}
	for _, st := range s.profile.Streams {
		if st.Kind == ts.KindVideo {
			return st.PID
		}
	}
	return s.profile.Streams[0].PID
}

// Mapping returns the live mapping for the status view: Lang is the language the output announces, SrcLang the one
// the source gives (empty when it gives none).
func (s *Stabilizer) Mapping() []MapEntry {
	out := make([]MapEntry, len(s.res))
	for i, r := range s.res {
		out[i] = MapEntry{OutPID: r.out.PID, State: r.state, Kind: r.out.Kind}
		if r.has {
			out[i].InPID = r.in.PID
			out[i].SrcLang = r.in.Lang
		}
		out[i].Lang = ts.Language(s.descriptors(r, s.lastDesc[r.out.PID]))
	}
	return out
}

// outLang is the language chosen for an output PID: the active input's rule first, then the profile. Empty follows
// the source.
func (s *Stabilizer) outLang(out OutStream) string {
	for _, rule := range s.rules {
		if rule.OutPID == out.PID && rule.OutLang != "" {
			return rule.OutLang
		}
	}
	return out.OutLang
}

// descriptors are the descriptors the output PMT gives an output PID, from those of its source (src): the chosen
// output language replaces the source's; with none chosen, a source that names no language takes the selector's.
// src is never modified.
func (s *Stabilizer) descriptors(r resolved, src []byte) []byte {
	switch lang := s.outLang(r.out); {
	case lang == LangNone:
		return ts.WithLanguage(src, "")
	case lang != "":
		return ts.WithLanguage(src, lang)
	case r.out.Lang != "" && ts.Language(src) == "":
		return ts.WithLanguage(src, strings.ToLower(r.out.Lang))
	}
	return src
}

// PMTVersion is the version number of the PMT being sent.
func (s *Stabilizer) PMTVersion() byte { return s.pmtVersion }

// Process handles one packet of the active input. emit receives output packets and must copy
// them if it keeps them: the slice is reused.
func (s *Stabilizer) Process(p []byte, now time.Time, emit func([]byte)) {
	s.Tick(now, emit)
	in := ts.PID(p)
	if s.clockMoved && in == s.pcrIn {
		s.moveClock(p, now, emit)
	}
	if in == ts.PIDEIT {
		s.takeEIT(p)
		return
	}
	out, ok := s.byIn[in]
	if !ok {
		return // PSI, nulls and streams the profile does not ask for
	}
	buf := s.scratch[:]
	copy(buf, p)
	ts.SetPID(buf, out)
	if s.clockMoved && (in == s.pcrIn || out == s.pcrOut) {
		ts.StripPCR(buf) // the clock goes out on its own packets of the video PID (moveClock)
	}
	if st, video := s.videoType[in]; video && st == 0x1B && s.profile.H264Level > 0 {
		if off := ts.PayloadOffset(buf); off > 0 {
			var n int
			s.spsTail[in], n = ts.CapH264Level(buf[off:], s.spsTail[in], byte(s.profile.H264Level))
			s.LoweredLevels += uint64(n)
		}
	}
	if st, video := s.videoType[in]; video && st == 0x1B && s.profile.HideCaptions {
		cs := s.captions[in]
		if cs == nil {
			cs = &ts.CaptionState{}
			s.captions[in] = cs
		}
		off := ts.PayloadOffset(buf)
		if ts.PUSI(buf) {
			*cs = ts.CaptionState{}
			off = ts.PESPayloadOffset(buf)
		}
		if off > 0 && off < ts.PacketSize {
			s.HiddenCaptions += uint64(ts.HideCaptions(buf[off:], cs))
		}
	}
	var spill []byte
	if st, video := s.videoType[in]; video && !s.profile.KeepRandomAccess && ts.PUSI(buf) {
		// Keyframes the source leaves unmarked get the random_access_indicator: HLS packagers cut their segments
		// there and players start from there. A source that marks them itself is left as it is.
		if ts.RandomAccess(buf) {
			s.raiSeen[in] = true
		} else if !s.raiSeen[in] && ts.StartsKeyframe(buf, st) {
			spill = ts.SetRandomAccess(buf)
			s.MarkedKeyframes++
		}
	}
	if ts.HasPayload(buf) {
		cc := s.next[out]
		ts.SetCC(buf, cc)
		s.last[out] = cc
		s.next[out] = (cc + 1) & 0x0F
	} else {
		// A packet without payload repeats the previous counter.
		ts.SetCC(buf, s.last[out])
	}
	s.seen[out] = true
	s.checkDiscontinuity(buf, out)
	if s.pendingDisc[out] && ts.SetDiscontinuity(buf) {
		delete(s.pendingDisc, out)
	}
	s.out(buf, out == s.pcrOut, now, emit)
	if spill != nil {
		cc := s.next[out]
		s.last[out], s.next[out] = cc, (cc+1)&0x0F
		s.out(ts.SpillPacket(out, cc, spill), false, now, emit)
	}
}

// out sends a packet of the stream, or queues it for the slots of a constant rate. clock tells it is on the PID
// that carries the program's clock.
func (s *Stabilizer) out(buf []byte, clock bool, now time.Time, emit func([]byte)) {
	if s.profile.CBRKbps > 0 {
		m := s.queue()
		m.setStampPacing(s.profile.PaceByTimestamps)
		m.add(buf, clock, now, s.stampLead(ts.PID(buf)))
		return
	}
	s.send(buf, emit)
}

// stampLead is how long before its timestamp a packet of output PID pid leaves with paceByTimestamps (0 without).
func (s *Stabilizer) stampLead(pid uint16) time.Duration {
	if !s.profile.PaceByTimestamps {
		return 0
	}
	for _, r := range s.res {
		if r.out.PID == pid {
			if r.out.Kind == ts.KindAudio {
				return stampLeadAudio
			}
			return stampLeadVideo
		}
	}
	return stampLeadVideo
}

// moveClock sends the PCR of a packet of the input's clock PID as a PCR-only packet of the video PID, in the same
// place in the stream, so the clock keeps its timing.
func (s *Stabilizer) moveClock(p []byte, now time.Time, emit func([]byte)) {
	v, ok := ts.PCR(p)
	if !ok {
		return
	}
	pk := ts.PCRPacket(s.pcrOut, s.last[s.pcrOut], v)
	if p[5]&0x80 != 0 {
		pk[5] |= 0x80 // the source's discontinuity goes with its clock; checkDiscontinuity keeps it only on a jump
	}
	s.checkDiscontinuity(pk, s.pcrOut)
	if _, ok := ts.PCR(pk); !ok {
		return // a PCR stepping back a little, left out (see checkDiscontinuity)
	}
	if s.pendingDisc[s.pcrOut] && ts.SetDiscontinuity(pk) {
		delete(s.pendingDisc, s.pcrOut)
	}
	s.MovedPCRs++
	s.out(pk, true, now, emit)
}

// checkDiscontinuity drops a discontinuity flag of the source that the output does not have. Some HLS packagers set it
// on the first PCR of every segment while the clock goes on unbroken; a modulator or decoder takes it as a new time base
// and locks again every few seconds. The flag stays where the clock really jumps; the counters are renumbered here, so
// a flag about them no longer applies.
//
// Some packagers also step the clock back a few milliseconds at a segment boundary. A PCR that goes back is a broken
// clock to a modulator, so without a constant rate (whose scheduler absorbs the step) such a PCR is left out: its field
// becomes stuffing and the next PCR that moves forward goes on as usual.
func (s *Stabilizer) checkDiscontinuity(buf []byte, out uint16) {
	v, hasPCR := ts.PCR(buf)
	hasPCR = hasPCR && out == s.pcrOut
	step := 0.0
	if hasPCR && s.havePCRIn {
		step = ts.PCRStep(s.lastPCRIn, v)
	}
	smallBack := hasPCR && s.havePCRIn && step <= 0 && step > -pcrBackTolerance
	if ts.HasAdaptation(buf) && buf[4] > 0 && buf[5]&0x80 != 0 {
		jump := false
		if hasPCR {
			jump = !s.havePCRIn || (step <= 0 && !smallBack) || step >= 1
		}
		if !jump {
			buf[5] &^= 0x80
			s.StrayDiscontinuities++
		}
	}
	if smallBack && s.profile.CBRKbps == 0 {
		buf[5] &^= 0x10 // no PCR in this packet any more; the six bytes it took become stuffing
		for i := 6; i < 12; i++ {
			buf[i] = 0xFF
		}
		s.BackPCRs++
		return // the last PCR sent stays the reference
	}
	if hasPCR {
		s.lastPCRIn, s.havePCRIn = v, true
	}
}

// pcrBackTolerance (seconds) is how far back a PCR may step and still be the same clock (see checkDiscontinuity and
// clockBack in the constant rate scheduler).
const pcrBackTolerance = 0.3

func (s *Stabilizer) queue() *cbrMux {
	if s.mux == nil {
		s.mux = &cbrMux{}
	}
	return s.mux
}

// takeEIT keeps the present/following events of the program being played, rewritten for the output service, so a
// receiver of this output (a set-top box, or another Nodo fed by this one) has the guide too. A new version goes out
// at once; the others with the next repetition.
func (s *Stabilizer) takeEIT(p []byte) {
	if s.program == nil {
		return
	}
	for _, sec := range s.eitAsm.Push(p) {
		if len(sec) < 18 || uint16(sec[3])<<8|uint16(sec[4]) != s.program.Number || sec[6] > 1 {
			continue
		}
		out := ts.RewriteEITPF(sec, s.profile.ServiceID, s.profile.ServiceID, 1)
		if old := s.eitSec[sec[6]]; old != nil && old[5] == out[5] && len(old) == len(out) {
			continue // the same version
		}
		s.eitSec[sec[6]] = out
		s.lastEIT = time.Time{}
	}
}

// sendTable sends a PSI/SI packet, or queues it for the next free slot of a constant rate.
func (s *Stabilizer) sendTable(p []byte, emit func([]byte)) {
	if s.profile.CBRKbps > 0 {
		s.queue().addPSI(p)
		return
	}
	s.send(p, emit)
}

// Tick emits what is due without input: PAT/PMT every 100 ms, SDT every second, and padding for CBR.
func (s *Stabilizer) Tick(now time.Time, emit func([]byte)) {
	if s.lastPSI.IsZero() || now.Sub(s.lastPSI) >= psiInterval {
		s.lastPSI = now
		s.emitPSI(emit)
	}
	if s.profile.Name != "" && (s.lastSDT.IsZero() || now.Sub(s.lastSDT) >= sdtInterval) {
		s.lastSDT = now
		for _, p := range ts.SectionPackets(ts.PIDSDT, ts.BuildSDT(s.profile.ServiceID, 1, s.profile.ServiceID, s.profile.Provider, s.profile.Name), &s.sdtCC) {
			s.sendTable(p, emit)
		}
	}
	if s.eitSec[0] != nil || s.eitSec[1] != nil {
		if s.lastEIT.IsZero() || now.Sub(s.lastEIT) >= eitInterval {
			s.lastEIT = now
			for _, sec := range s.eitSec {
				if sec != nil {
					for _, p := range ts.SectionPackets(ts.PIDEIT, sec, &s.eitCC) {
						s.sendTable(p, emit)
					}
				}
			}
		}
	}
	if s.profile.LCN > 0 && (s.lastNIT.IsZero() || now.Sub(s.lastNIT) >= nitInterval) {
		s.lastNIT = now
		for _, p := range ts.SectionPackets(ts.PIDNIT, s.buildNIT(), &s.nitCC) {
			s.sendTable(p, emit)
		}
	}
	if s.profile.CBRKbps > 0 {
		s.pad(now, emit)
	} else if s.mux != nil {
		s.flushMux(emit)
	}
}

func (s *Stabilizer) pad(now time.Time, emit func([]byte)) {
	if s.cbrStart.IsZero() {
		s.cbrStart = now
	}
	perSecond := float64(s.profile.CBRKbps) * 1000 / (8 * ts.PacketSize)
	slotTicks := clockHz / perSecond
	m := s.queue()
	target := uint64(now.Sub(s.cbrStart).Seconds() * perSecond)
	if target > s.cbrSent+uint64(perSecond) {
		// Fell more than a second behind: do not flood the output to catch up. The output clock still moves on.
		if m.running {
			m.clock += float64(target-s.cbrSent) * slotTicks * (1 + m.freq)
		}
		s.cbrSent = target
		return
	}
	if target > s.cbrSent {
		s.runMux(target-s.cbrSent, slotTicks, now, emit)
	}
}

func (s *Stabilizer) send(p []byte, emit func([]byte)) {
	s.OutPackets++
	s.cbrSent++
	emit(p)
}

func (s *Stabilizer) emitPSI(emit func([]byte)) {
	pat := ts.BuildPAT(s.profile.ServiceID, 0, s.profile.ServiceID, s.profile.PMTPID)
	if s.profile.LCN > 0 {
		pat = ts.BuildPATWithNIT(s.profile.ServiceID, 0, s.profile.ServiceID, s.profile.PMTPID, ts.PIDNIT)
	}
	for _, p := range ts.SectionPackets(ts.PIDPAT, pat, &s.patCC) {
		s.sendTable(p, emit)
	}
	for _, p := range ts.SectionPackets(s.profile.PMTPID, s.buildPMT(), &s.pmtCC) {
		s.sendTable(p, emit)
	}
}

// buildNIT writes the network table that carries the service's logical channel number.
func (s *Stabilizer) buildNIT() []byte {
	name := s.profile.NetworkName
	if name == "" {
		name = s.profile.Provider
	}
	if name == "" {
		name = "Nodo"
	}
	return ts.BuildNIT(1, name, s.profile.ServiceID, 1, s.profile.ServiceID, 0x01, s.profile.LCN)
}

// buildPMT writes the PMT of the profile. Streams without a source keep their entry (with the last
// type and descriptors seen, or defaults), so the structure the downstream device sees never shrinks.
func (s *Stabilizer) buildPMT() []byte {
	pmt := ts.PMT{Program: s.profile.ServiceID, PCRPID: s.pcrOut}
	for _, r := range s.res {
		pid := r.out.PID
		if r.has {
			s.lastType[pid], s.lastDesc[pid] = r.in.Type, r.in.Descriptors
		}
		st, ok := s.lastType[pid]
		if !ok {
			st = defaultType(r.out.Kind)
		}
		desc := s.descriptors(r, s.lastDesc[pid])
		pmt.Streams = append(pmt.Streams, ts.ESInfo{StreamType: st, PID: pid, Descriptors: desc})
	}
	// The version changes only when the content does.
	pmt.Version = 0
	body := ts.BuildPMT(pmt)
	if s.pmtBody != nil && string(body) != string(s.pmtBody) {
		s.pmtVersion = (s.pmtVersion + 1) & 0x1F
	}
	s.pmtBody = body
	pmt.Version = s.pmtVersion
	return ts.BuildPMT(pmt)
}

func defaultType(k ts.Kind) byte {
	switch k {
	case ts.KindVideo:
		return 0x1B
	case ts.KindAudio:
		return 0x0F
	}
	return 0x06
}

// String summarizes the profile, for logs.
func (p Profile) String() string {
	return fmt.Sprintf("service %d pmt %d, %d stream(s)", p.ServiceID, p.PMTPID, len(p.Streams))
}
