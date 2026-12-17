package ts

import (
	"bytes"
	"testing"
)

func esPacket(pid uint16) []byte {
	p := make([]byte, PacketSize)
	p[0], p[1], p[2], p[3] = SyncByte, 0x40|byte(pid>>8)&0x1F, byte(pid), 0x10
	return p
}

func dualAudioSegment(t *testing.T) []byte {
	t.Helper()
	pmt := PMT{Program: 1, PCRPID: 0x100, Streams: []ESInfo{
		{StreamType: 0x1B, PID: 0x100},
		{StreamType: 0x0F, PID: 0x101, Descriptors: LanguageDescriptor("spa")},
		{StreamType: 0x0F, PID: 0x102, Descriptors: LanguageDescriptor("eng")},
	}}
	var seg []byte
	var cc byte
	for _, p := range SectionPackets(PIDPAT, BuildPAT(1, 0, 1, 0x1000), &cc) {
		seg = append(seg, p...)
	}
	for _, p := range SectionPackets(0x1000, BuildPMT(pmt), &cc) {
		seg = append(seg, p...)
	}
	for i := 0; i < 3; i++ {
		for _, pid := range []uint16{0x100, 0x101, 0x102} {
			seg = append(seg, esPacket(pid)...)
		}
	}
	return seg
}

func TestKeepAudioLeavesOnlyTheLanguageAsked(t *testing.T) {
	seg := dualAudioSegment(t)
	out := KeepAudio(seg, "eng")
	pids := map[uint16]int{}
	for i := 0; i < len(out); i += PacketSize {
		pids[PID(out[i:i+PacketSize])]++
	}
	if pids[0x101] != 0 || pids[0x102] != 3 || pids[0x100] != 3 {
		t.Fatalf("packets per PID: %v", pids)
	}
	_, pmt := findPMT(out)
	if pmt == nil || len(pmt.Streams) != 2 || pmt.Streams[1].PID != 0x102 || pmt.Version != 1 {
		t.Fatalf("PMT: %+v", pmt)
	}
}

func TestKeepAudioChangesNothingWhenItIsAlreadyFirstOrMissing(t *testing.T) {
	seg := dualAudioSegment(t)
	for _, lang := range []string{"spa", "por", "", "EN"} {
		if out := KeepAudio(seg, lang); !bytes.Equal(out, seg) {
			t.Fatalf("%q changed the segment", lang)
		}
	}
}
