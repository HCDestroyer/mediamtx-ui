package stabilizer

import (
	"bytes"
	"testing"
	"time"

	"nodo/agent/internal/ts"
)

// pesStart builds the first packet of a video PES whose elementary stream starts with the given NAL types (H.264).
func pesStart(pid uint16, cc byte, nals ...byte) []byte {
	p := make([]byte, ts.PacketSize)
	p[0], p[1], p[2], p[3] = ts.SyncByte, 0x40|byte(pid>>8)&0x1F, byte(pid), 0x10|cc&0x0F
	pl := []byte{0, 0, 1, 0xE0, 0, 0, 0x80, 0x80, 5, 0x21, 0, 1, 0, 1}
	for _, n := range nals {
		pl = append(pl, 0, 0, 0, 1, n, 0xAA, 0xBB)
	}
	for len(pl) < ts.PacketSize-4 {
		pl = append(pl, byte(len(pl)))
	}
	copy(p[4:], pl)
	return p
}

func withPCR(p []byte, v uint64) []byte {
	ts.SetPCR(p, v)
	return p
}

// A source that carries its clock on the audio: the output carries it on the video, with the same values in the same
// place, and the PIDs stay as they are.
func TestClockOnTheAudioMovesToTheVideo(t *testing.T) {
	r := newRun(t, profile)
	r.s.SetProgram(program(1336, video(1331), audio(1336, "spa")), false)
	src := newSource()
	for i := 0; i < 20; i++ {
		r.feed(src.es(1331, false))
		r.feed(withPCR(src.es(1336, true), uint64(1_000_000+i*27_000*30)))
	}
	if got := r.lastPMT(t).PCRPID; got != 256 {
		t.Fatalf("PMT PCR_PID = %d, want the video PID 256", got)
	}
	var onVideo []uint64
	for i, p := range r.out {
		v, ok := ts.PCR(p)
		switch {
		case ts.PID(p) == 257 && ok:
			t.Fatal("the audio must not carry the PCR any more")
		case ts.PID(p) == 256 && ok:
			if ts.HasPayload(p) {
				t.Fatal("the clock goes out on PCR-only packets")
			}
			if next := r.out[i+1]; ts.PID(next) != 257 {
				t.Fatalf("the PCR must go right before the audio packet it came in, got pid %d after it", ts.PID(next))
			}
			onVideo = append(onVideo, v)
		}
	}
	if len(onVideo) != 20 || onVideo[0] != 1_000_000 || onVideo[19] != uint64(1_000_000+19*27_000*30) {
		t.Fatalf("PCRs on the video: %d, first %v", len(onVideo), onVideo[:1])
	}
	if r.ccBreaks(256) != 0 || r.ccBreaks(257) != 0 {
		t.Fatal("moving the clock must not break the continuity counters")
	}
	if r.s.MovedPCRs != 20 {
		t.Fatalf("MovedPCRs = %d", r.s.MovedPCRs)
	}
}

func TestClockAlreadyOnTheVideoIsLeftAlone(t *testing.T) {
	r := newRun(t, profile)
	r.s.SetProgram(program(1331, video(1331), audio(1336, "spa")), false)
	src := newSource()
	r.feed(withPCR(src.es(1331, true), 5000))
	r.feed(src.es(1336, false))
	if r.s.MovedPCRs != 0 || r.lastPMT(t).PCRPID != 256 {
		t.Fatal("a clock already on the video must not be touched")
	}
	if v, ok := ts.PCR(r.out[len(r.out)-2]); !ok || v != 5000 {
		t.Fatal("the video packet must keep its PCR")
	}
}

func TestKeepPCRPIDLeavesTheClockOnTheAudio(t *testing.T) {
	p := profile
	p.KeepPCRPID = true
	r := newRun(t, p)
	r.s.SetProgram(program(1336, video(1331), audio(1336, "spa")), false)
	src := newSource()
	r.feed(withPCR(src.es(1336, true), 5000))
	if r.lastPMT(t).PCRPID != 257 || r.s.MovedPCRs != 0 {
		t.Fatal("with keepPcrPid the clock stays on the audio")
	}
}

// The source's discontinuity on its clock goes with the clock when the input switches.
func TestSwitchWithTheClockOnTheAudioMarksTheVideoClock(t *testing.T) {
	r := newRun(t, profile)
	r.s.SetProgram(program(1336, video(1331), audio(1336, "spa")), false)
	src := newSource()
	r.feed(withPCR(src.es(1336, true), 5000))
	r.s.SetProgram(program(2002, video(2000), audio(2002, "spa")), true)
	n := len(r.out)
	r.feed(withPCR(src.es(2002, true), 900_000_000))
	if p := r.out[n]; ts.PID(p) != 256 || p[5]&0x80 == 0 {
		t.Fatal("the first clock after a switch must carry the discontinuity flag on the video")
	}
}

func TestClockMovesUnderAConstantRate(t *testing.T) {
	p := profile
	p.CBRKbps = 3008
	r := newRun(t, p)
	r.s.SetProgram(program(1336, video(1331), audio(1336, "spa")), false)
	src := newSource()
	r.advance(0)
	clk := uint64(27_000_000)
	for i := 0; i < 200; i++ { // 2 s
		for j := 0; j < 8; j++ {
			r.feed(src.es(1331, false))
		}
		r.feed(withPCR(src.es(1336, true), clk))
		clk += 270_000
		r.advance(10 * time.Millisecond)
	}
	pcrs := 0
	for _, p := range r.out {
		if _, ok := ts.PCR(p); ok {
			if ts.PID(p) != 256 {
				t.Fatalf("PCR on pid %d", ts.PID(p))
			}
			pcrs++
		}
	}
	if pcrs < 50 {
		t.Fatalf("only %d PCRs on the video in 2 s", pcrs)
	}
	if r.ccBreaks(256) != 0 || r.ccBreaks(257) != 0 {
		t.Fatal("continuity broken")
	}
}

func TestUnmarkedKeyframesGetTheRandomAccessFlag(t *testing.T) {
	r := newRun(t, profile)
	r.s.SetProgram(program(1331, video(1331), audio(1336, "spa")), false)
	src := newSource()
	key := pesStart(1331, 0, 9, 7, 8, 6, 5) // AUD SPS PPS SEI IDR, no adaptation field at all
	r.feed(key)
	r.feed(src.es(1331, false))
	r.feed(pesStart(1331, 2, 9, 1)) // a P picture
	var vid [][]byte
	for _, p := range r.out {
		if ts.PID(p) == 256 {
			vid = append(vid, p)
		}
	}
	if len(vid) != 4 {
		t.Fatalf("want keyframe + spill + packet + P picture, got %d video packets", len(vid))
	}
	if !ts.RandomAccess(vid[0]) || !ts.PUSI(vid[0]) {
		t.Fatal("the keyframe must carry random_access_indicator")
	}
	if ts.RandomAccess(vid[3]) {
		t.Fatal("a P picture must not be marked")
	}
	// The payload of the keyframe and of the spill packet together are the original payload, byte for byte.
	got := append(append([]byte(nil), vid[0][ts.PayloadOffset(vid[0]):]...), vid[1][ts.PayloadOffset(vid[1]):]...)
	if !bytes.Equal(got, key[4:]) {
		t.Fatal("marking the keyframe must not change the elementary stream")
	}
	if ts.PUSI(vid[1]) {
		t.Fatal("the spill packet continues the PES")
	}
	if r.ccBreaks(256) != 0 {
		t.Fatal("continuity broken")
	}
	if r.s.MarkedKeyframes != 1 {
		t.Fatalf("MarkedKeyframes = %d", r.s.MarkedKeyframes)
	}
}

func TestSourcesThatMarkTheirKeyframesAreLeftAlone(t *testing.T) {
	r := newRun(t, profile)
	r.s.SetProgram(program(1331, video(1331), audio(1336, "spa")), false)
	marked := pesStart(1331, 0, 9, 7, 8, 5)
	if spill := ts.SetRandomAccess(marked); spill == nil {
		t.Fatal("setup: expected a spill")
	}
	r.feed(marked[:ts.PacketSize])
	n := len(r.out)
	r.feed(pesStart(1331, 1, 9, 7, 8, 5))
	if len(r.out) != n+1 || ts.RandomAccess(r.out[n]) {
		t.Fatal("a source that marks its keyframes is not touched")
	}
	if r.s.MarkedKeyframes != 0 {
		t.Fatal("nothing should have been marked")
	}
}

func TestKeepRandomAccessLeavesKeyframesUnmarked(t *testing.T) {
	p := profile
	p.KeepRandomAccess = true
	r := newRun(t, p)
	r.s.SetProgram(program(1331, video(1331)), false)
	r.feed(pesStart(1331, 0, 9, 7, 8, 5))
	if r.s.MarkedKeyframes != 0 || ts.RandomAccess(r.out[len(r.out)-1]) {
		t.Fatal("keepRandomAccess must leave the keyframe as it came")
	}
}
