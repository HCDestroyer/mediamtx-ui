package engine

import (
	"bufio"
	"context"
	"net"
	"net/http"
	"testing"
	"time"

	"nodo/radioenc/capture"
)

// TestEncoderNobodyReads: a network that stops taking data leaves FFmpeg stuck on its output.
func TestEncoderNobodyReads(t *testing.T) {
	ff := needFFmpeg(t)
	f := capture.Format{Rate: 48000, Channels: 2}
	enc, err := startEncoder(context.Background(), ff, encoderArgs(f, Output{Codec: "mp3", Kbps: 320}, "mp3"))
	if err != nil {
		t.Fatal(err)
	}
	block := make([]float32, 9600)
	for i := range block {
		block[i] = float32(i%97) / 200
	}
	for end := time.Now().Add(20 * time.Second); enc.drops < 50 && time.Now().Before(end); {
		enc.give(block)
		time.Sleep(time.Millisecond)
	}
	if enc.drops == 0 {
		t.Fatal("never stuck")
	}
	done := make(chan struct{})
	go func() { enc.stop(); close(done) }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("still waiting for the encoder")
	}
}

// TestStalledServer: the whole way, with a server that takes the connection and then stops reading.
func TestStalledServer(t *testing.T) {
	ff := needFFmpeg(t)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	conns := make(chan net.Conn, 20)
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			_ = c.(*net.TCPConn).SetReadBuffer(4096)
			if _, err := http.ReadRequest(bufio.NewReaderSize(c, 1024)); err == nil {
				_, _ = c.Write([]byte("HTTP/1.0 200 OK\r\n\r\n"))
			}
			conns <- c
		}
	}()
	old := writeTimeout
	writeTimeout = 500 * time.Millisecond
	defer func() { writeTimeout = old }()
	e, err := New(Config{Input: "fast", Outputs: []Output{{Name: "main", URL: "icecast://source:x@" + ln.Addr().String() + "/live", Codec: "mp3", Kbps: 320}}}, ff, "test")
	if err != nil {
		t.Fatal(err)
	}
	e.SetOpen(func(string) (capture.Source, error) { return &fastSource{closed: make(chan struct{})}, nil })
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	e.Start(ctx)
	defer e.Stop()
	e.SetOnAir(true)
	waitFor(t, "the first connection", 10*time.Second, func() bool { return len(conns) >= 1 })
	waitFor(t, "another try", 40*time.Second, func() bool { return len(conns) >= 2 && e.Status().Outputs[0].Reconnects >= 1 })
}

// fastSource gives sound many times faster than it plays, to fill the network's buffers soon.
type fastSource struct {
	closed chan struct{}
	n      int
}

func (f *fastSource) Format() capture.Format { return capture.Format{Rate: 48000, Channels: 2} }
func (f *fastSource) Name() string           { return "Rápido" }
func (f *fastSource) Close() error {
	select {
	case <-f.closed:
	default:
		close(f.closed)
	}
	return nil
}
func (f *fastSource) Read() ([]float32, error) {
	select {
	case <-f.closed:
		return nil, capture.ErrClosed
	case <-time.After(2 * time.Millisecond):
	}
	b := make([]float32, 9600)
	for i := range b {
		f.n = (f.n*1103515245 + 12345) & 0x7fffffff
		b[i] = float32(f.n%1000)/1000 - 0.5
	}
	return b, nil
}
