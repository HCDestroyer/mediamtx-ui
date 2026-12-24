package media

import (
	"context"
	"fmt"
	"net"
	"runtime"
	"testing"
	"time"

	"github.com/datarhei/gosrt"

	"nodo/agent/internal/addr"
)

// settled waits until at most want goroutines are left and returns the last count.
func settled(want int, wait time.Duration) int {
	deadline := time.Now().Add(wait)
	n := runtime.NumGoroutine()
	for n > want && time.Now().Before(deadline) {
		time.Sleep(50 * time.Millisecond)
		n = runtime.NumGoroutine()
	}
	return n
}

// A source that refuses the connection is dialed again every few seconds, for weeks. An attempt must leave nothing.
func TestSRTRejectedDialLeavesNothing(t *testing.T) {
	port := freeUDPPort(t)
	ln, err := srt.Listen("srt", fmt.Sprintf("127.0.0.1:%d", port), srt.DefaultConfig())
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		for {
			req, err := ln.Accept2()
			if err != nil {
				return
			}
			req.Reject(srt.REJ_PEER)
		}
	}()
	testDialsLeaveNothing(t, port, 500)
}

// The same for a source that does not answer.
func TestSRTTimedOutDialLeavesNothing(t *testing.T) {
	c, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	testDialsLeaveNothing(t, c.LocalAddr().(*net.UDPAddr).Port, 500)
}

func testDialsLeaveNothing(t *testing.T, port, timeoutMs int) {
	t.Helper()
	a, err := addr.Parse(fmt.Sprintf("srt://127.0.0.1:%d#timeout=%d", port, timeoutMs))
	if err != nil {
		t.Fatal(err)
	}
	in, err := newSRTInput(a)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	before := runtime.NumGoroutine()
	const dials = 40
	done := make(chan error, dials)
	for range dials {
		go func() { done <- in.Run(ctx, func([]byte) {}) }()
	}
	for range dials {
		if err := <-done; err == nil {
			t.Fatal("the connection should have failed")
		}
	}
	if n := settled(before, 6*time.Second); n > before {
		t.Fatalf("%d failed connections left %d goroutines behind", dials, n-before)
	}
}

// A source that comes and goes: the connections that ended must not stay until the channel is stopped.
func TestSRTReconnectsLeaveNothing(t *testing.T) {
	port := freeUDPPort(t)
	ln, err := srt.Listen("srt", fmt.Sprintf("127.0.0.1:%d", port), srt.DefaultConfig())
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		for {
			req, err := ln.Accept2()
			if err != nil {
				return
			}
			if conn, err := req.Accept(); err == nil {
				go func() { time.Sleep(50 * time.Millisecond); conn.Close() }()
			}
		}
	}()
	a, err := addr.Parse(fmt.Sprintf("srt://127.0.0.1:%d", port))
	if err != nil {
		t.Fatal(err)
	}
	in, err := newSRTInput(a)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	before := settled(0, 300*time.Millisecond)
	const rounds = 15
	for range rounds {
		if err := in.Run(ctx, func([]byte) {}); err == nil {
			t.Fatal("the input should report that the source left")
		}
	}
	if n := settled(before, 6*time.Second); n > before {
		t.Fatalf("%d connections that ended left %d goroutines behind", rounds, n-before)
	}
}

// The same as a listener: it is opened again each time the sender leaves.
func TestSRTListenerReopenLeavesNothing(t *testing.T) {
	port := freeUDPPort(t)
	a, err := addr.Parse(fmt.Sprintf("srt://127.0.0.1:%d#mode=listener", port))
	if err != nil {
		t.Fatal(err)
	}
	in, err := newSRTInput(a)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	before := settled(0, 300*time.Millisecond)
	const rounds = 8
	for range rounds {
		ended := make(chan error, 1)
		go func() { ended <- in.Run(ctx, func([]byte) {}) }()
		cfg := srt.DefaultConfig()
		var conn srt.Conn
		for range 20 {
			if conn, err = srt.Dial("srt", fmt.Sprintf("127.0.0.1:%d", port), cfg); err == nil {
				break
			}
			time.Sleep(50 * time.Millisecond)
		}
		if err != nil {
			t.Fatal(err)
		}
		time.Sleep(30 * time.Millisecond)
		conn.Close()
		select {
		case <-ended:
		case <-time.After(10 * time.Second):
			t.Fatal("the input did not notice that the sender left")
		}
	}
	if n := settled(before, 6*time.Second); n > before {
		t.Fatalf("%d openings left %d goroutines behind", rounds, n-before)
	}
}
