package service

import (
	"bytes"
	"testing"
	"time"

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

func TestHubKeepsEarlierGroupsOnlyOnceHLSAsked(t *testing.T) {
	defer backlogUntil.Store(0)
	backlogUntil.Store(0)
	h := newHub()
	h.Publish(join(tables(), es(0x100, true, 1)))
	h.Publish(es(0x100, true, 2))
	if len(h.past) != 0 {
		t.Fatal("kept earlier groups before any HLS viewer")
	}
	// The first HLS viewer gets the group in progress; from then on the hub keeps earlier groups.
	a, _ := h.SubscribeBacklog()
	if got := <-a.Data; !bytes.Equal(got, join(tables(), es(0x100, true, 2))) {
		t.Fatal("first HLS viewer")
	}
	g3, g4, g5 := es(0x100, true, 3), es(0x100, true, 4), es(0x100, false, 5)
	h.Publish(g3)
	h.Publish(g4)
	h.Publish(g5)
	b, _ := h.SubscribeBacklog()
	if got := <-b.Data; !bytes.Equal(got, join(tables(), es(0x100, true, 2), g3, g4, g5)) {
		t.Fatal("an HLS viewer must start with the earlier groups")
	}
	// An ordinary viewer still starts at the last keyframe.
	c, _ := h.Subscribe()
	if got := <-c.Data; !bytes.Equal(got, join(tables(), g4, g5)) {
		t.Fatal("an HTTP viewer must start at the last keyframe")
	}
	// The earlier groups stay under the limit.
	big := bytes.Repeat(es(0x100, false, 6), backlogLimit/ts.PacketSize/2)
	for i := 0; i < 4; i++ {
		h.Publish(es(0x100, true, byte(7+i)))
		h.Publish(big)
	}
	if h.pastSize > backlogLimit || len(h.past) == 0 {
		t.Fatalf("kept %d bytes in %d groups", h.pastSize, len(h.past))
	}
	// Once nobody uses HLS any more, the next keyframe drops them.
	backlogUntil.Store(0)
	h.Publish(es(0x100, true, 20))
	if len(h.past) != 0 || h.pastSize != 0 {
		t.Fatal("kept earlier groups after HLS stopped")
	}
}

// Whoever comes a while after the signal ended is not shown its last pictures, nor are they kept for when it comes back.
func TestHubForgetsWhatWasOnBefore(t *testing.T) {
	h := newHub()
	h.Publish(join(tables(), es(0x100, true, 1), es(0x100, false, 2)))
	h.at = h.at.Add(-stale - time.Second)
	late, _ := h.Subscribe()
	if len(late.Data) != 0 {
		t.Fatal("old pictures for a new viewer")
	}
	h.Publish(join(es(0x100, false, 3)))
	if len(<-late.Data) != ts.PacketSize {
		t.Fatal("the live stream is not whole")
	}
	next, _ := h.Subscribe()
	if len(next.Data) != 0 {
		t.Fatal("the old pictures came back with the signal")
	}
	key := join(es(0x100, true, 4))
	h.Publish(key)
	last, _ := h.Subscribe()
	if got := <-last.Data; !bytes.Equal(got, join(tables(), key)) {
		t.Fatalf("after the signal is back a viewer starts with %d bytes", len(got))
	}
}
