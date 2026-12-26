// Package bondtest gives the tests a sender over simulated links: ways that are slow, lose packets or are cut.
package bondtest

import (
	"context"
	"encoding/binary"
	"fmt"
	mrand "math/rand/v2"
	"net"
	"sync/atomic"
	"time"

	"nodo/agent/uplink"
)

// Link is a simulated way to the receiver.
type Link struct {
	Delay time.Duration // each way
	Loss  float64       // 0..1
	Mbps  float64       // what it can carry; 0 for no limit
	Queue time.Duration // how much it keeps waiting before it drops, with a limit
	Cut   atomic.Bool

	Packets atomic.Int64 // data packets it took
}

// Start sends by the links to the receiver at to, until ctx ends.
func Start(ctx context.Context, cfg uplink.Config, links ...*Link) (*uplink.Sender, error) {
	s, err := uplink.Listen(cfg)
	if err != nil {
		return nil, err
	}
	var paths []uplink.Path
	for i, l := range links {
		paths = append(paths, uplink.Path{ID: fmt.Sprint(i), Name: fmt.Sprint("link ", i), Dial: l.dial})
	}
	s.SetPaths(paths)
	go func() { _ = s.Run(ctx) }()
	return s, nil
}

func (l *Link) dial(ctx context.Context, to *net.UDPAddr) (net.Conn, error) {
	c, err := net.DialUDP("udp4", nil, to)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(ctx)
	w := &way{UDPConn: c, l: l, stop: cancel, out: make(chan late, 20000), in: make(chan late, 20000)}
	go func() { // to the receiver
		for {
			select {
			case <-ctx.Done():
				return
			case p := <-w.out:
				time.Sleep(time.Until(p.at))
				_, _ = c.Write(p.b)
			}
		}
	}()
	go func() {
		for {
			b := make([]byte, 2048)
			n, err := c.Read(b)
			if ctx.Err() != nil {
				return
			}
			if err != nil {
				time.Sleep(5 * time.Millisecond)
				continue
			}
			if !l.drops() {
				w.in <- late{time.Now().Add(l.Delay), b[:n]}
			}
		}
	}()
	return w, nil
}

func (l *Link) drops() bool { return l.Cut.Load() || mrand.Float64() < l.Loss }

type late struct {
	at time.Time
	b  []byte
}

type way struct {
	*net.UDPConn
	l       *Link
	stop    func()
	out, in chan late
	free    time.Time // when what is queued has left
}

func (w *way) Write(p []byte) (int, error) {
	if len(p) >= 16 && binary.BigEndian.Uint16(p)&0x8000 == 0 {
		w.l.Packets.Add(1)
	}
	if w.l.drops() {
		return len(p), nil
	}
	at := time.Now()
	if w.l.Mbps > 0 {
		if w.free.Before(at) {
			w.free = at
		}
		if w.free.Sub(at) > w.l.Queue {
			return len(p), nil
		}
		w.free = w.free.Add(time.Duration(float64(len(p)*8) / w.l.Mbps * 1000))
		at = w.free
	}
	select {
	case w.out <- late{at.Add(w.l.Delay), append([]byte(nil), p...)}:
	default:
	}
	return len(p), nil
}

func (w *way) Read(p []byte) (int, error) {
	for {
		select {
		case x := <-w.in:
			time.Sleep(time.Until(x.at))
			if !w.l.Cut.Load() {
				return copy(p, x.b), nil
			}
		case <-time.After(50 * time.Millisecond):
			if w.closed() {
				return 0, net.ErrClosed
			}
		}
	}
}

func (w *way) closed() bool { return w.UDPConn.SetReadDeadline(time.Time{}) != nil }

func (w *way) Close() error {
	w.stop()
	return w.UDPConn.Close()
}
