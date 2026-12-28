package media

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"math/rand/v2"
	"net"
	"sync/atomic"
	"testing"
	"time"

	"nodo/agent/internal/addr"
	"nodo/agent/internal/ts"
)

// Six tenths of a second without network are made up for within a delay of one second, when what is sent again may add
// half of the stream.
func TestSRTMakesUpForAShortOutage(t *testing.T) {
	for name, jitter := range map[string]time.Duration{"cable": 0, "phone": 60 * time.Millisecond} {
		t.Run(name, func(t *testing.T) { t.Parallel(); shortOutage(t, jitter) })
	}
}

// shortOutage sends seven seconds with a cut in the middle. Every packet takes up to jitter more than the last.
func shortOutage(t *testing.T, jitter time.Duration) {
	free := func() *net.UDPConn {
		c, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	hold := free()
	target := hold.LocalAddr().(*net.UDPAddr)
	hold.Close()

	// The network between both, that can be cut.
	front, back := free(), free()
	defer front.Close()
	defer back.Close()
	var cut atomic.Bool
	var caller atomic.Pointer[net.UDPAddr]
	carry := func(from, to *net.UDPConn, dest func() *net.UDPAddr, seen func(*net.UDPAddr)) {
		buf := make([]byte, 2048)
		for t.Context().Err() == nil {
			n, a, err := from.ReadFromUDP(buf)
			if err != nil {
				if t.Context().Err() != nil {
					return
				}
				time.Sleep(time.Millisecond)
				continue
			}
			seen(a)
			if d := dest(); d != nil && !cut.Load() {
				if jitter == 0 {
					_, _ = to.WriteToUDP(buf[:n], d)
					continue
				}
				b := bytes.Clone(buf[:n])
				time.AfterFunc(20*time.Millisecond+rand.N(jitter), func() { _, _ = to.WriteToUDP(b, d) })
			}
		}
	}
	go carry(front, back, func() *net.UDPAddr { return target }, func(a *net.UDPAddr) { caller.Store(a) })
	go carry(back, front, caller.Load, func(*net.UDPAddr) {})

	parse := func(s string) addr.Address {
		a, err := addr.Parse(s)
		if err != nil {
			t.Fatal(err)
		}
		return a
	}
	in, err := NewInput(parse(fmt.Sprintf("srt://%s#mode=listener&latency=1000", target)), Config{})
	if err != nil {
		t.Fatal(err)
	}
	out, err := NewOutput(parse(fmt.Sprintf("srt://%s#mode=caller&latency=1000&oheadbw=50", front.LocalAddr())), Config{})
	if err != nil {
		t.Fatal(err)
	}
	var got, missing atomic.Int64
	next := int64(-1)
	go func() {
		_ = in.Run(t.Context(), func(b []byte) {
			for ; len(b) >= ts.PacketSize; b = b[ts.PacketSize:] {
				if ts.PID(b) != 0x100 {
					continue
				}
				n := int64(binary.BigEndian.Uint64(b[8:]))
				if next >= 0 && n != next {
					missing.Add(n - next)
				}
				next = n + 1
				got.Add(1)
			}
		})
	}()
	time.Sleep(300 * time.Millisecond)
	ctx, cancel := context.WithCancel(t.Context())
	feed, done := make(chan []byte), make(chan struct{})
	go func() { defer close(done); _ = out.Run(ctx, feed) }()
	defer func() { cancel(); <-done }()

	const every = 5 * time.Millisecond // 14 packets each: 4.2 Mbit/s
	count, start := uint64(0), time.Now()
	for i := range 1400 {
		switch i {
		case 800:
			cut.Store(true)
		case 920:
			cut.Store(false)
		}
		b := make([]byte, 0, 14*ts.PacketSize)
		for range 14 {
			p := make([]byte, ts.PacketSize)
			p[0], p[1], p[3] = ts.SyncByte, 0x01, 0x10|byte(count&15)
			binary.BigEndian.PutUint64(p[8:], count)
			b = append(b, p...)
			count++
		}
		feed <- b
		time.Sleep(time.Until(start.Add(time.Duration(i+1) * every)))
	}
	waitUntil := time.Now().Add(3 * time.Second)
	for got.Load() < int64(count)-14 && time.Now().Before(waitUntil) {
		time.Sleep(20 * time.Millisecond)
	}
	if missing.Load() != 0 || got.Load() < int64(count)*9/10 {
		t.Errorf("%d packets of %d arrived, %d missing in between", got.Load(), count, missing.Load())
	}
}
