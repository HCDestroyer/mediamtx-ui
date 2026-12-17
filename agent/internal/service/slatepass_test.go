package service

import (
	"testing"

	"nodo/agent/internal/ts"
)

// clipProgram is the program FFmpeg gives the waiting screen clip.
var clipProgram = &ts.Program{Number: 1, PMTPID: 4096, PCRPID: 256, Streams: []ts.Stream{
	{PID: 256, Type: 0x1b, Kind: ts.KindVideo, Codec: "h264"},
	{PID: 257, Type: 0x03, Kind: ts.KindAudio, Codec: "mp2"},
}}

func clipPkt(pid uint16, pusi, af bool) []byte {
	p := make([]byte, ts.PacketSize)
	p[0], p[1], p[2], p[3] = ts.SyncByte, byte(pid>>8)&0x1f, byte(pid), 0x10
	if pusi {
		p[1] |= 0x40
	}
	if af {
		p[3] |= 0x20
		p[4] = 1
	}
	return p
}

// feedPass runs packets through a slatePass and analyses what comes out.
func feedPass(t *testing.T, s *slatePass, rounds int) (*ts.Analyzer, map[uint16]int, int) {
	t.Helper()
	an := ts.NewAnalyzer(0)
	pids := map[uint16]int{}
	flags := 0
	scratch := make([]byte, ts.PacketSize)
	out := func(p []byte) {
		an.Feed(p)
		pids[ts.PID(p)]++
		if ts.HasAdaptation(p) && p[4] > 0 && p[5]&0x80 != 0 {
			flags++
		}
	}
	for i := 0; i < rounds; i++ {
		s.process(clipPkt(0, true, false), scratch, out)
		s.process(clipPkt(4096, true, false), scratch, out)
		s.process(clipPkt(0x11, true, false), scratch, out) // the clip's SDT: dropped
		s.process(clipPkt(256, true, i == 0), scratch, out)
		for k := 0; k < 5; k++ {
			s.process(clipPkt(256, false, false), scratch, out)
		}
		s.process(clipPkt(257, true, i == 0), scratch, out)
	}
	return an, pids, flags
}

func TestSlatePassTakesTheProgramThatWasPlaying(t *testing.T) {
	target := &ts.Program{Number: 7, PMTPID: 0x500, PCRPID: 0x600, Version: 3, Streams: []ts.Stream{
		{PID: 0x600, Type: 0x24, Kind: ts.KindVideo, Codec: "hevc"},
		{PID: 0x601, Type: 0x0f, Kind: ts.KindAudio, Codec: "aac", Lang: "spa"},
		{PID: 0x602, Type: 0x0f, Kind: ts.KindAudio, Codec: "aac", Lang: "eng"},
	}}
	s := newSlatePass(target, clipProgram)
	an, pids, flags := feedPass(t, s, 20)
	prog := an.Current()
	if prog == nil || prog.Number != 7 || prog.PMTPID != 0x500 || prog.PCRPID != 0x600 || prog.Version != 4 {
		t.Fatalf("%+v", prog)
	}
	if len(prog.Streams) != 2 || prog.Streams[0].PID != 0x600 || prog.Streams[0].Type != 0x1b || prog.Streams[1].PID != 0x601 || prog.Streams[1].Type != 0x03 {
		t.Fatalf("the PMT must name the clip's codecs on the channel's PIDs: %+v", prog.Streams)
	}
	if pids[0x11] != 0 || pids[256] != 0 || pids[257] != 0 || pids[4096] != 0 {
		t.Fatalf("clip PIDs leaked: %v", pids)
	}
	if pids[0x600] != 20*6 || pids[0x601] != 20 {
		t.Fatalf("%v", pids)
	}
	if an.Stats.CCErrors != 0 {
		t.Fatalf("%d counter errors", an.Stats.CCErrors)
	}
	if flags != 2 { // once per stream, on the first packet that can carry it
		t.Fatalf("%d discontinuity flags", flags)
	}
}

func TestSlatePassDefaultsWithoutAProgram(t *testing.T) {
	if newSlatePass(nil, nil) != nil {
		t.Fatal("no clip program: nothing to map yet")
	}
	an, pids, _ := feedPass(t, newSlatePass(nil, clipProgram), 3)
	prog := an.Current()
	if prog == nil || prog.Number != slatePassProgram || prog.PMTPID != slatePassPMT || pids[slatePassVideo] == 0 || pids[slatePassAudio] == 0 {
		t.Fatalf("%+v %v", prog, pids)
	}
	// A source with video only (or audio only) still gets both streams on distinct PIDs.
	radio := &ts.Program{Number: 2, PMTPID: 0x100, Streams: []ts.Stream{{PID: 0x101, Kind: ts.KindAudio, Type: 0x0f}}}
	an, pids, _ = feedPass(t, newSlatePass(radio, clipProgram), 3)
	if p := an.Current(); p == nil || len(p.Streams) != 2 || p.Streams[0].PID == p.Streams[1].PID || pids[0x101] == 0 {
		t.Fatalf("%+v %v", an.Current(), pids)
	}
}
