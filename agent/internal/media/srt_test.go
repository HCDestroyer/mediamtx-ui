package media

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"strings"
	"testing"
	"time"

	"nodo/agent/internal/ts"
)

func srtOutAndIn(t *testing.T, outURL, inURL string) (received func() []byte, send func([]byte), stop func(), connected func() bool) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	out, err := NewOutput(mustAddr(t, outURL), Config{})
	if err != nil {
		t.Fatal(err)
	}
	in, err := NewInput(mustAddr(t, inURL), Config{})
	if err != nil {
		t.Fatal(err)
	}
	ch := make(chan []byte, 64)
	got := make(chan []byte, 4096)
	// The service runtime restarts inputs and outputs that fail; do the same so start-up order does not matter.
	retry := func(run func() error) {
		for ctx.Err() == nil {
			_ = run()
			time.Sleep(100 * time.Millisecond)
		}
	}
	go retry(func() error { return in.Run(ctx, func(b []byte) { got <- append([]byte(nil), b...) }) })
	go retry(func() error { return out.Run(ctx, ch) })
	var all []byte
	connected = func() bool {
		l := out.(LinkReporter).LinkStats()
		return l != nil && l.Peers > 0
	}
	return func() []byte {
			for {
				select {
				case b := <-got:
					all = append(all, b...)
				default:
					return all
				}
			}
		},
		func(b []byte) { ch <- b },
		cancel, connected
}

func TestSRTCallerToListenerIsLossless(t *testing.T) {
	port := freeUDPPort(t)
	// The input listens, the output calls it: the usual "site pulls nothing, central pushes" direction.
	received, send, stop, connected := srtOutAndIn(t,
		fmt.Sprintf("srt://127.0.0.1:%d#latency=50&passphrase=correct-horse-1", port),
		fmt.Sprintf("srt://@:%d#latency=50&passphrase=correct-horse-1", port))
	defer stop()
	src := stream(2000)
	waitFor(t, connected)
	for i := 0; i < len(src); i += 7 * ts.PacketSize {
		send(src[i:min(i+7*ts.PacketSize, len(src))])
		time.Sleep(time.Millisecond)
	}
	deadline := time.Now().Add(5 * time.Second)
	var got []byte
	for time.Now().Before(deadline) {
		got = received()
		if len(got) >= len(src)-3*ts.PacketSize {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if len(got) < len(src)-3*ts.PacketSize || !bytes.Equal(got, src[:len(got)]) {
		t.Fatalf("received %d of %d bytes, equal=%v", len(got), len(src), bytes.Equal(got, src[:min(len(got), len(src))]))
	}
}

func TestSRTListenerOutputServesACaller(t *testing.T) {
	port := freeUDPPort(t)
	// Output as listener, input as caller: the site connects to the headend and pulls.
	received, send, stop, connected := srtOutAndIn(t,
		fmt.Sprintf("srt://@:%d#latency=50", port),
		fmt.Sprintf("srt://127.0.0.1:%d#latency=50", port))
	defer stop()
	waitFor(t, connected)
	src := stream(500)
	for i := 0; i < len(src); i += 7 * ts.PacketSize {
		send(src[i:min(i+7*ts.PacketSize, len(src))])
		time.Sleep(time.Millisecond)
	}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) && len(received()) < len(src)-3*ts.PacketSize {
		time.Sleep(50 * time.Millisecond)
	}
	if got := received(); len(got) < len(src)-3*ts.PacketSize || !bytes.Equal(got, src[:len(got)]) {
		t.Fatalf("received %d of %d", len(got), len(src))
	}
}

func TestSRTWrongPassphraseGetsNothing(t *testing.T) {
	port := freeUDPPort(t)
	received, send, stop, _ := srtOutAndIn(t,
		fmt.Sprintf("srt://127.0.0.1:%d#passphrase=aaaaaaaaaaaa", port),
		fmt.Sprintf("srt://@:%d#passphrase=bbbbbbbbbbbb", port))
	defer stop()
	time.Sleep(2 * time.Second) // no connection can form, so there is nothing to wait for
	src := stream(200)
	for i := 0; i < len(src); i += 7 * ts.PacketSize {
		send(src[i:min(i+7*ts.PacketSize, len(src))])
	}
	time.Sleep(time.Second)
	if n := len(received()); n != 0 {
		t.Fatalf("a wrong passphrase must not deliver data, got %d bytes", n)
	}
}

func TestSRTSettingsValidation(t *testing.T) {
	bad := map[string]string{
		"srt://h#x":                  "host:port",
		"srt://h:0":                  "port",
		"srt://h:1#passphrase=short": "10 to 79",
		"srt://h:1#latency=5":        "latency",
		"srt://h:1#mode=sideways":    "mode",
		"srt://h:1#pbkeylen=20":      "pbkeylen",
	}
	for raw, want := range bad {
		_, err := NewInput(mustAddr(t, raw), Config{})
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: want an error mentioning %q, got %v", raw, want, err)
		}
	}
	s, err := parseSRT(mustAddr(t, "srt://:9000?latency=300&passphrase=0123456789"))
	if err != nil || !s.listen || s.cfg.Latency != 300*time.Millisecond || s.pass != "0123456789" {
		t.Fatalf("query-style options and implicit listener: %+v %v", s, err)
	}
	if s, _ := parseSRT(mustAddr(t, "srt://10.0.0.1:9000")); s.listen {
		t.Fatal("a host means caller")
	}
	if _, err := NewInput(mustAddr(t, "srt://h:1#engine=ffmpeg"), Config{FFmpeg: "ffmpeg"}); err != nil {
		t.Fatal(err)
	}
}

func TestSRTReportsLinkStats(t *testing.T) {
	port := freeUDPPort(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	out, _ := NewOutput(mustAddr(t, fmt.Sprintf("srt://@:%d#latency=50", port)), Config{})
	in, _ := NewInput(mustAddr(t, fmt.Sprintf("srt://127.0.0.1:%d#latency=50", port)), Config{})
	if out.(LinkReporter).LinkStats() != nil || in.(LinkReporter).LinkStats() != nil {
		t.Fatal("no peers, no stats")
	}
	ch := make(chan []byte, 64)
	for _, run := range []func() error{
		func() error { return out.Run(ctx, ch) },
		func() error { return in.Run(ctx, func([]byte) {}) },
	} {
		go func() {
			for ctx.Err() == nil {
				_ = run()
				time.Sleep(100 * time.Millisecond)
			}
		}()
	}
	src := stream(700)
	var so, si *LinkStats
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		select {
		case ch <- src[:7*ts.PacketSize]:
		default:
		}
		so, si = out.(LinkReporter).LinkStats(), in.(LinkReporter).LinkStats()
		if so != nil && si != nil && so.RTTMs > 0 {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if so == nil || si == nil || so.Peers != 1 || si.Peers != 1 || so.RTTMs <= 0 {
		t.Fatalf("stats: %+v %+v", so, si)
	}
	for _, l := range []*LinkStats{so, si} {
		if len(l.Conns) != 1 || !strings.HasPrefix(l.Conns[0].Remote, "127.0.0.1:") || l.Conns[0].Since == 0 {
			t.Fatalf("conns: %+v", l.Conns)
		}
	}
}

func waitFor(t *testing.T, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatal("the SRT link never came up")
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func TestSRTRecordsRefusedAttemptsWithoutSecrets(t *testing.T) {
	port := freeUDPPort(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	in, _ := NewInput(mustAddr(t, fmt.Sprintf("srt://@:%d#passphrase=bbbbbbbbbbbb&streamid=secret-id", port)), Config{})
	out, _ := NewOutput(mustAddr(t, fmt.Sprintf("srt://127.0.0.1:%d", port)), Config{}) // no passphrase
	go func() { _ = in.Run(ctx, func([]byte) {}) }()
	go func() {
		for ctx.Err() == nil {
			_ = out.Run(ctx, make(chan []byte))
			time.Sleep(100 * time.Millisecond)
		}
	}()
	var l *LinkStats
	waitFor(t, func() bool { l = in.(LinkReporter).LinkStats(); return l != nil && len(l.Rejected) > 0 })
	r := l.Rejected[0]
	if r.Host != "127.0.0.1" || r.Count < 1 || (r.Reason != "unencrypted" && r.Reason != "streamid") {
		t.Fatalf("%+v", r)
	}
	if b, _ := json.Marshal(l); strings.Contains(string(b), "secret-id") || strings.Contains(string(b), "bbbbbbbbbbbb") {
		t.Fatalf("secrets leaked: %s", b)
	}
}

func TestRejectionsAreBounded(t *testing.T) {
	var p peerSet
	for i := 0; i < 500; i++ {
		p.reject(&net.UDPAddr{IP: net.IPv4(10, 0, byte(i/250), byte(i%250)), Port: 1000 + i}, "streamid")
	}
	p.reject(&net.UDPAddr{IP: net.IPv4(10, 9, 9, 9), Port: 1}, "busy")
	p.reject(&net.UDPAddr{IP: net.IPv4(10, 9, 9, 9), Port: 2}, "busy") // another port: same entry
	l := p.stats(false)
	if len(l.Rejected) != maxRejections {
		t.Fatalf("%d entries", len(l.Rejected))
	}
	for _, r := range l.Rejected {
		if r.Host == "10.9.9.9" && r.Count != 2 {
			t.Fatalf("%+v", r)
		}
	}
}
