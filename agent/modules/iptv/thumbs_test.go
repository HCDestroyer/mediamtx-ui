package iptv

import (
	"bytes"
	"testing"

	"nodo/agent/internal/ts"
)

// videoPacket is a packet of PID 0x100; start makes it begin a PES whose first NAL unit has the given type.
func videoPacket(cc byte, start bool, nal byte) []byte {
	p := make([]byte, ts.PacketSize)
	p[0], p[1], p[2], p[3] = 0x47, 0x01, 0x00, 0x10|cc&0x0F
	if start {
		p[1] |= 0x40
		copy(p[4:], []byte{0, 0, 1, 0xE0, 0, 0, 0x80, 0, 0, 0, 0, 0, 1, nal})
	}
	return p
}

func TestFrameCutterKeepsTheFirstWholeKeyframe(t *testing.T) {
	var cc byte
	var stream []byte
	for _, s := range ts.SectionPackets(ts.PIDPAT, ts.BuildPAT(1, 0, 1, 0x20), &cc) {
		stream = append(stream, s...)
	}
	cc = 0
	pmt := ts.BuildPMT(ts.PMT{Program: 1, PCRPID: 0x100, Streams: []ts.ESInfo{{StreamType: 0x1B, PID: 0x100}}})
	for _, s := range ts.SectionPackets(0x20, pmt, &cc) {
		stream = append(stream, s...)
	}
	stream = append(stream, videoPacket(0, true, 1)...)  // a P picture: skipped
	stream = append(stream, videoPacket(1, false, 0)...) // its rest
	stream = append(stream, videoPacket(2, true, 5)...)  // the IDR picture
	stream = append(stream, videoPacket(3, false, 0)...)
	stream = append(stream, videoPacket(4, false, 0)...)
	stream = append(stream, videoPacket(5, true, 1)...) // the next picture ends the cut
	stream = append(stream, videoPacket(6, false, 0)...)

	c := &frameCutter{an: ts.NewAnalyzer(0)}
	var err error
	// Odd chunks, as a network delivers them.
	for i := 0; i < len(stream) && err == nil; i += 100 {
		end := min(i+100, len(stream))
		_, err = c.Write(stream[i:end])
	}
	if err != errCutDone {
		t.Fatalf("the cut did not end: %v", err)
	}
	clip := c.Clip()
	if len(clip) != 5*ts.PacketSize { // PAT, PMT, the IDR packet and its two continuations
		t.Fatalf("clip of %d packets", len(clip)/ts.PacketSize)
	}
	if ts.PID(clip[0:]) != ts.PIDPAT || ts.PID(clip[ts.PacketSize:]) != 0x20 || !ts.StartsKeyframe(clip[2*ts.PacketSize:], 0x1B) {
		t.Fatal("the clip is not PAT, PMT, keyframe")
	}
	if bytes.Contains(clip, videoPacket(0, true, 1)) {
		t.Fatal("the P picture got in")
	}
}

func TestFrameCutterWithoutKeyframeGivesNothing(t *testing.T) {
	c := &frameCutter{an: ts.NewAnalyzer(0)}
	_, _ = c.Write(videoPacket(0, true, 5))
	if c.Clip() != nil {
		t.Fatal("a clip without PAT and PMT")
	}
}
