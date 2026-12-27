package bond

import (
	"bytes"
	"context"
	"encoding/binary"
	"net"
	"sync/atomic"
	"testing"
	"time"
)

type end struct {
	t *testing.T
	c *net.UDPConn
}

func (e end) send(b []byte) {
	e.t.Helper()
	if _, err := e.c.Write(b); err != nil {
		e.t.Fatal(err)
	}
}

func (e end) get() []byte {
	e.t.Helper()
	b := make([]byte, 2048)
	_ = e.c.SetReadDeadline(time.Now().Add(3 * time.Second))
	n, err := e.c.Read(b)
	if err != nil {
		e.t.Fatalf("no answer: %v", err)
	}
	return b[:n]
}

func (e end) silent() {
	e.t.Helper()
	b := make([]byte, 2048)
	_ = e.c.SetReadDeadline(time.Now().Add(150 * time.Millisecond))
	if n, err := e.c.Read(b); err == nil {
		e.t.Fatalf("answered % x", b[:min(n, 8)])
	}
}

// bench is a receiver, and a socket in the place of the SRT listener.
func bench(t *testing.T) (*Receiver, *net.UDPConn, func() end) {
	t.Helper()
	return benchWith(t, nil)
}

// benchWith gives it a gate, which has to be there before it runs.
func benchWith(t *testing.T, gate *Gate) (*Receiver, *net.UDPConn, func() end) {
	t.Helper()
	back, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	r, err := Listen("127.0.0.1:0", back.LocalAddr().(*net.UDPAddr), gate)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- r.Run(ctx) }()
	t.Cleanup(func() {
		cancel()
		back.Close()
		if err := <-done; err != nil {
			t.Errorf("Run: %v", err)
		}
	})
	return r, back, func() end {
		c, err := net.DialUDP("udp", nil, r.Addr().(*net.UDPAddr))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { c.Close() })
		return end{t, c}
	}
}

func reg1(fill byte) []byte { return append([]byte{0x92, 0x00}, bytes.Repeat([]byte{fill}, idLen)...) }

func data(seq uint32) []byte {
	b := make([]byte, 16+188)
	binary.BigEndian.PutUint32(b, seq)
	return b
}

// open sets a group up and gives its id and first link.
func open(t *testing.T, dial func() end, fill byte) (id []byte, a end) {
	t.Helper()
	a = dial()
	a.send(reg1(fill))
	r2 := a.get()
	if len(r2) != regLen || binary.BigEndian.Uint16(r2) != typeReg2 {
		t.Fatalf("REG2: % x", r2[:min(len(r2), 8)])
	}
	id = r2[2:]
	if !bytes.Equal(id[:idLen/2], bytes.Repeat([]byte{fill}, idLen/2)) || bytes.Equal(id[idLen/2:], bytes.Repeat([]byte{fill}, idLen/2)) {
		t.Fatal("the first half of the id is the sender's and the second one is not")
	}
	a.send(r2)
	if r3 := a.get(); !bytes.Equal(r3, short(typeReg3)) {
		t.Fatalf("REG3: % x", r3)
	}
	return id, a
}

func TestALinkRegistersAndItsPacketsAreAcknowledged(t *testing.T) {
	r, back, dial := bench(t)
	id, a := open(t, dial, 7)
	b := dial()
	b.send(append(short(typeReg2), id...))
	if got := b.get(); !bytes.Equal(got, short(typeReg3)) {
		t.Fatalf("the second link: % x", got)
	}
	for i := range uint32(ackSeqs) {
		a.send(data(100 + i))
	}
	ack := a.get()
	if len(ack) != ackLen || binary.BigEndian.Uint16(ack) != typeAck {
		t.Fatalf("ACK: % x", ack)
	}
	for i := range uint32(ackSeqs) {
		if got := binary.BigEndian.Uint32(ack[4+4*i:]); got != 100+i {
			t.Errorf("sequence %d: %d", i, got)
		}
	}
	b.send(data(500))
	buf := make([]byte, 2048)
	var peer *net.UDPAddr
	for i := range ackSeqs + 1 {
		_ = back.SetReadDeadline(time.Now().Add(3 * time.Second))
		n, from, err := back.ReadFromUDP(buf)
		if err != nil || n != 16+188 {
			t.Fatalf("packet %d: %d %v", i, n, err)
		}
		if peer != nil && from.String() != peer.String() {
			t.Fatal("the links do not come out as one sender")
		}
		peer = from
	}
	// SRT's acknowledgement goes by both links; the rest, by the one heard last.
	_, _ = back.WriteToUDP([]byte{0x80, 0x02, 0, 0}, peer)
	a.get()
	b.get()
	_, _ = back.WriteToUDP([]byte{0x80, 0x03, 0, 0}, peer)
	b.get()
	a.silent()
	keep := append(short(typeKeepalive), 1, 2, 3, 4)
	a.send(keep)
	if got := a.get(); !bytes.Equal(got, keep) {
		t.Errorf("keepalive: % x", got)
	}
	links := r.Links(peer)
	if len(links) != 2 || links[0].Remote != a.c.LocalAddr().String() || !links[0].Active || r.Remote(peer) != a.c.LocalAddr().String() {
		t.Errorf("links: %+v, remote %s", links, r.Remote(peer))
	}
}

func TestWhoDoesNotKnowTheIDStaysOut(t *testing.T) {
	r, back, dial := bench(t)
	open(t, dial, 1)
	x := dial()
	x.send(append(short(typeReg2), bytes.Repeat([]byte{1}, idLen)...))
	if got := x.get(); !bytes.Equal(got, short(typeNoGroup)) {
		t.Fatalf("a made-up id: % x", got)
	}
	x.send(data(1))
	x.send(short(typeKeepalive))
	x.send([]byte{0x92})
	x.send([]byte{0x92, 0x01, 1})
	x.silent()
	_ = back.SetReadDeadline(time.Now().Add(100 * time.Millisecond))
	if n, _, err := back.ReadFromUDP(make([]byte, 2048)); err == nil {
		t.Fatalf("%d bytes of a stranger went through", n)
	}
	if n := len(r.Links(nil)); n != 1 {
		t.Errorf("%d links", n)
	}
}

func TestLimitsAndRepeats(t *testing.T) {
	r, _, dial := bench(t)
	a := dial()
	a.send(reg1(9))
	one := a.get()
	a.send(reg1(9)) // the answer was lost: the same group again
	if !bytes.Equal(one, a.get()) {
		t.Fatal("a repeated REG1 made another group")
	}
	for i := range maxGroups - 1 {
		b := dial()
		b.send(reg1(byte(20 + i)))
		if got := b.get(); len(got) != regLen {
			t.Fatalf("group %d: % x", i, got)
		}
	}
	b := dial()
	b.send(reg1(99))
	if got := b.get(); !bytes.Equal(got, short(typeRegErr)) {
		t.Fatalf("one too many: % x", got[:2])
	}
	// The groups nobody joined leave their place.
	r.tick(time.Now().Add(groupIdle + time.Second))
	b.send(reg1(99))
	r2 := b.get()
	if len(r2) != regLen {
		t.Fatalf("after the wait: % x", r2)
	}
	for i := range maxLinks {
		c := dial()
		c.send(r2)
		if got := c.get(); !bytes.Equal(got, short(typeReg3)) {
			t.Fatalf("link %d: % x", i, got)
		}
	}
	b.send(r2)
	if got := b.get(); !bytes.Equal(got, short(typeRegErr)) {
		t.Errorf("one link too many: % x", got)
	}
	r.tick(time.Now().Add(linkIdle + time.Second))
	if n := len(r.Links(nil)); n != 0 {
		t.Errorf("%d links after they left", n)
	}
}

func TestAGateKeepsAStreamToOneLink(t *testing.T) {
	var limit atomic.Int64
	r, _, dial := benchWith(t, &Gate{Limit: func() int { return int(limit.Load()) }})
	id, a := open(t, dial, 1)
	other := dial()
	join := func(e end, id []byte, want uint16) {
		t.Helper()
		e.send(append(short(typeReg2), id...))
		if got := e.get(); !bytes.Equal(got, short(want)) {
			t.Fatalf("answered % x", got)
		}
	}
	join(other, id, typeRegErr)
	if n, at := r.gate.Use(); n != 0 || at.IsZero() {
		t.Fatalf("use %d, refused %v", n, at)
	}
	limit.Store(1)
	join(other, id, typeReg3)
	limit.Store(0) // what already uses several keeps them, and may bring one back
	join(dial(), id, typeReg3)
	id2, b := open(t, dial, 2)
	second := dial()
	limit.Store(1)
	join(second, id2, typeRegErr) // the place is taken
	b.send(short(typeKeepalive))
	b.get()
	time.Sleep(activeFor + 200*time.Millisecond) // the only link went quiet: another one takes its place
	join(second, id2, typeReg3)
	a.send(short(typeKeepalive))
	r.tick(time.Now().Add(linkIdle + time.Second))
	r.tick(time.Now().Add(linkIdle + groupIdle + 2*time.Second))
	if n, _ := r.gate.Use(); n != 0 {
		t.Errorf("%d places taken by streams that ended", n)
	}
}
