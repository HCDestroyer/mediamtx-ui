// Package bondtest is a sender over several links for the tests: it takes the packets of an SRT caller and spreads them
// over links that may be slow, lose packets or be cut.
package bondtest

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	mrand "math/rand/v2"
	"net"
	"sync"
	"sync/atomic"
	"time"
)

// Link is a simulated way to the receiver.
type Link struct {
	Delay  time.Duration // each way
	Loss   float64       // 0..1
	Window int           // packets it may well have on the way: more, for a way that is wide or long
	Cut    atomic.Bool

	conn    *net.UDPConn
	ready   atomic.Bool
	heard   atomic.Int64 // unix nano
	Packets atomic.Int64 // data packets it took
	SRTAcks atomic.Int64
	Naks    atomic.Int64
	wait    chan late

	mu     sync.Mutex
	flight map[uint32]bool // sequence numbers on the way
}

// done takes out what arrived, or what was told missing.
func (l *Link) done(gone func(seq uint32) bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for seq := range l.flight {
		if gone(seq) {
			delete(l.flight, seq)
		}
	}
}

func (l *Link) score() float64 {
	l.mu.Lock()
	defer l.mu.Unlock()
	return float64(l.Window) / float64(len(l.flight)+1)
}

type late struct {
	at time.Time
	b  []byte
	to func([]byte)
}

func (l *Link) pass(b []byte, to func([]byte)) {
	if l.Cut.Load() || mrand.Float64() < l.Loss {
		return
	}
	select {
	case l.wait <- late{time.Now().Add(l.Delay), append([]byte(nil), b...), to}:
	default:
	}
}

func (l *Link) run(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case p := <-l.wait:
			time.Sleep(time.Until(p.at))
			p.to(p.b)
		}
	}
}

func (l *Link) write(b []byte) { _, _ = l.conn.Write(b) }

// Sender gives the local address an SRT caller dials to have its stream go by all the links.
type Sender struct {
	local *net.UDPConn
	peer  atomic.Pointer[net.UDPAddr]
	links []*Link
	mu    sync.Mutex
	id    []byte
}

func (s *Sender) Addr() string { return s.local.LocalAddr().String() }

// Start registers the links and begins to pass packets.
func Start(ctx context.Context, to string, links ...*Link) (*Sender, error) {
	dst, err := net.ResolveUDPAddr("udp", to)
	if err != nil {
		return nil, err
	}
	local, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		return nil, err
	}
	s := &Sender{local: local, links: links}
	context.AfterFunc(ctx, func() { local.Close() })
	for _, l := range links {
		if l.conn, err = net.DialUDP("udp", nil, dst); err != nil {
			return nil, err
		}
		l.wait, l.flight = make(chan late, 20000), map[uint32]bool{}
		context.AfterFunc(ctx, func() { l.conn.Close() })
		go l.run(ctx)
		go s.answers(l)
	}
	first := make([]byte, 258)
	_, _ = rand.Read(first)
	binary.BigEndian.PutUint16(first, 0x9200)
	go func() {
		for ctx.Err() == nil {
			s.mu.Lock()
			id := s.id
			s.mu.Unlock()
			if id == nil {
				links[0].pass(first, links[0].write)
			}
			for _, l := range links {
				// A link nobody answers on registers again, as the receiver has forgotten it by the time it is back.
				if time.Now().UnixNano()-l.heard.Load() > int64(4*time.Second) {
					l.ready.Store(false)
				}
				if id != nil && !l.ready.Load() {
					l.pass(append([]byte{0x92, 0x01}, id...), l.write)
				} else if l.ready.Load() {
					l.pass([]byte{0x90, 0x00}, l.write)
				}
			}
			time.Sleep(300 * time.Millisecond)
		}
	}()
	go s.spread()
	return s, nil
}

func (s *Sender) answers(l *Link) {
	buf := make([]byte, 2048)
	for {
		n, err := l.conn.Read(buf)
		if err != nil {
			if ctxClosed(err) {
				return
			}
			time.Sleep(10 * time.Millisecond)
			continue
		}
		l.pass(buf[:n], func(b []byte) { s.answer(l, b) })
	}
}

func ctxClosed(err error) bool {
	e, ok := err.(*net.OpError)
	return ok && e.Err == net.ErrClosed
}

func (s *Sender) answer(l *Link, b []byte) {
	l.heard.Store(time.Now().UnixNano())
	switch binary.BigEndian.Uint16(b) {
	case 0x9201:
		s.mu.Lock()
		s.id = b[2:]
		s.mu.Unlock()
		return
	case 0x9202:
		l.ready.Store(true)
		return
	case 0x9100:
		l.mu.Lock()
		for i := 4; i+4 <= len(b); i += 4 {
			delete(l.flight, binary.BigEndian.Uint32(b[i:]))
		}
		l.mu.Unlock()
		return
	case 0x9211: // the receiver no longer knows the group
		s.mu.Lock()
		s.id = nil
		s.mu.Unlock()
		return
	case 0x9000, 0x9210:
		return
	case 0x8002:
		l.SRTAcks.Add(1)
		if len(b) >= 20 {
			upTo := binary.BigEndian.Uint32(b[16:])
			for _, x := range s.links {
				x.done(func(seq uint32) bool { return (upTo-seq)&0x7FFFFFFF < 1<<30 && seq != upTo })
			}
		}
	case 0x8003:
		l.Naks.Add(1)
	}
	if p := s.peer.Load(); p != nil {
		_, _ = s.local.WriteToUDP(b, p)
	}
}

// spread gives each packet to the link with most room, as the real senders do: one that stops answering fills up and is
// left alone long before it is given up.
func (s *Sender) spread() {
	buf := make([]byte, 2048)
	for {
		n, from, err := s.local.ReadFromUDP(buf)
		if err != nil {
			if ctxClosed(err) {
				return
			}
			continue
		}
		s.peer.Store(from)
		var best *Link
		for _, l := range s.links {
			if !l.ready.Load() || time.Now().UnixNano()-l.heard.Load() > int64(time.Second+2*l.Delay) {
				continue
			}
			if best == nil || l.score() > best.score() {
				best = l
			}
		}
		if best == nil {
			continue
		}
		if buf[0]&0x80 == 0 {
			best.Packets.Add(1)
			best.mu.Lock()
			best.flight[binary.BigEndian.Uint32(buf)] = true
			best.mu.Unlock()
		}
		best.pass(buf[:n], best.write)
	}
}
