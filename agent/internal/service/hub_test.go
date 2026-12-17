package service

import (
	"bytes"
	"testing"

	"nodo/agent/internal/ts"
)

// es is a packet of an elementary stream; key marks it as a keyframe (random access indicator).
func es(pid uint16, key bool, fill byte) []byte {
	p := ts.NullPacket()
	ts.SetPID(p, pid)
	if key {
		p[3] = 0x30 // adaptation field and payload
		p[4], p[5] = 1, 0x40
	}
	for i := 6; i < ts.PacketSize; i++ {
		p[i] = fill
	}
	return p
}

func tables() []byte {
	var cc byte
	pat := ts.SectionPackets(0, ts.BuildPAT(1, 0, 1, 0x1000), &cc)[0]
	cc = 0
	pmt := ts.SectionPackets(0x1000, ts.BuildPMT(ts.PMT{Program: 1, PCRPID: 0x100, Streams: []ts.ESInfo{
		{StreamType: 0x1B, PID: 0x100}, {StreamType: 0x0F, PID: 0x101},
	}}), &cc)[0]
	return append(append([]byte{}, pat...), pmt...)
}

func join(ps ...[]byte) []byte { return bytes.Join(ps, nil) }

func TestHubStartsNewViewersAtTheLastKeyframe(t *testing.T) {
	h := newHub()
	// Before any keyframe a viewer gets the live stream only.
	h.Publish(join(tables(), es(0x100, false, 1), es(0x101, false, 2)))
	early, _ := h.Subscribe()
	if len(early.Data) != 0 {
		t.Fatal("got a start without a keyframe")
	}
	early.Close()

	gop1 := join(es(0x101, false, 3), es(0x100, true, 4))
	more := join(es(0x100, false, 5), es(0x101, false, 6))
	h.Publish(gop1)
	h.Publish(more)
	v, ok := h.Subscribe()
	if !ok {
		t.Fatal("closed")
	}
	start := <-v.Data
	want := join(tables(), gop1, more)
	if !bytes.Equal(start, want) {
		t.Fatalf("start is %d bytes, want %d", len(start), len(want))
	}
	// Then the live stream, with nothing repeated.
	next := join(es(0x100, false, 7))
	h.Publish(next)
	if got := <-v.Data; !bytes.Equal(got, next) {
		t.Fatal("live data after the start")
	}

	// A new keyframe starts a new group: a later viewer does not get the old one.
	gop2 := join(es(0x100, true, 8))
	h.Publish(gop2)
	w, _ := h.Subscribe()
	if got := <-w.Data; !bytes.Equal(got, join(tables(), gop2)) {
		t.Fatalf("start of the second group is %d bytes", len(got))
	}
	// An audio packet with the random access indicator does not start a group.
	h.Publish(join(es(0x101, true, 9)))
	x, _ := h.Subscribe()
	if got := <-x.Data; !bytes.Equal(got, join(tables(), gop2, es(0x101, true, 9))) {
		t.Fatal("an audio keyframe started a group")
	}
}

func TestHubDropsAGroupTooLong(t *testing.T) {
	h := newHub()
	h.Publish(join(tables(), es(0x100, true, 1)))
	big := bytes.Repeat(es(0x100, false, 2), gopLimit/ts.PacketSize+1)
	h.Publish(big)
	v, _ := h.Subscribe()
	if len(v.Data) != 0 {
		t.Fatal("kept a group over the limit")
	}
	h.Publish(es(0x100, true, 3))
	w, _ := h.Subscribe()
	if got := <-w.Data; !bytes.Equal(got, join(tables(), es(0x100, true, 3))) {
		t.Fatal("did not start again at the next keyframe")
	}
}
