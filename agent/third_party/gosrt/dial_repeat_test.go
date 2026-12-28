package srt

import (
	"net"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func repeatListener(t *testing.T, address string) (accepted *atomic.Int32) {
	ln, err := Listen("srt", address, DefaultConfig())
	require.NoError(t, err)
	t.Cleanup(ln.Close)
	accepted = &atomic.Int32{}
	go func() {
		for {
			req, err := ln.Accept2()
			if err != nil {
				return
			}
			conn, err := req.Accept()
			if err != nil {
				continue
			}
			accepted.Add(1)
			t.Cleanup(func() { conn.Close() })
		}
	}()
	return accepted
}

func freeAddress(t *testing.T) string {
	c, err := net.ListenPacket("udp", "127.0.0.1:0")
	require.NoError(t, err)
	defer c.Close()
	return c.LocalAddr().String()
}

// The listener opens its port a while after the caller begins to call.
func TestDialWaitsForTheListener(t *testing.T) {
	address := freeAddress(t)
	config := DefaultConfig()
	config.ConnectionTimeout = 5 * time.Second
	began := time.Now()
	made := make(chan error, 1)
	go func() {
		conn, err := Dial("srt", address, config)
		if err == nil {
			defer conn.Close()
		}
		made <- err
	}()
	time.Sleep(1200 * time.Millisecond)
	accepted := repeatListener(t, address)
	require.NoError(t, <-made)
	require.Less(t, time.Since(began), 2500*time.Millisecond)
	time.Sleep(700 * time.Millisecond)
	require.EqualValues(t, 1, accepted.Load())
}

// The network loses the first two packets of each side.
func TestDialRepeatsWhatIsLost(t *testing.T) {
	target := freeAddress(t)
	accepted := repeatListener(t, target)
	front, err := net.ListenPacket("udp", "127.0.0.1:0")
	require.NoError(t, err)
	defer front.Close()
	back, err := net.Dial("udp", target)
	require.NoError(t, err)
	defer back.Close()
	var caller atomic.Pointer[net.Addr]
	go func() {
		b := make([]byte, 2000)
		for n := 0; ; n++ {
			size, from, err := front.ReadFrom(b)
			if err != nil {
				return
			}
			caller.Store(&from)
			if n >= 2 && n != 3 { // both inductions, and the first conclusion
				back.Write(b[:size])
			}
		}
	}()
	go func() {
		b := make([]byte, 2000)
		for {
			size, err := back.Read(b)
			if err != nil {
				return
			}
			front.WriteTo(b[:size], *caller.Load())
		}
	}()
	conn, err := Dial("srt", front.LocalAddr().String(), DefaultConfig())
	require.NoError(t, err)
	defer conn.Close()
	time.Sleep(600 * time.Millisecond)
	require.EqualValues(t, 1, accepted.Load())
}

// Without anybody there it still ends at its timeout.
func TestDialGivesUpAtItsTimeout(t *testing.T) {
	config := DefaultConfig()
	config.ConnectionTimeout = 700 * time.Millisecond
	began := time.Now()
	_, err := Dial("srt", freeAddress(t), config)
	require.Error(t, err)
	require.InDelta(t, 0.7, time.Since(began).Seconds(), 0.4)
}
