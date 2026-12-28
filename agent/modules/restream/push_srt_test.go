package restream

import (
	"bytes"
	"context"
	"fmt"
	"net"
	"sync/atomic"
	"testing"
	"time"

	"nodo/agent/internal/addr"
	"nodo/agent/internal/media"
)

func TestTheAddressOfAnSRTDestination(t *testing.T) {
	for in, want := range map[string]string{
		"srt://h:9000": "h:9000 1000 ", "srt://h:9000?latency=2000&streamid=sala": "h:9000 2000 sala",
		"srt://h:9000?mode=caller&latency=2000000": "h:9000 2000 ", // as OBS writes it
		"srt://h:9000?latency=5&pkt_size=1316":     "h:9000 20 ", "srt://h:9000?latency=x": "h:9000 1000 ", "srt://[::1]:9000?streamid=a%2Fb": "[::1]:9000 1000 a/b",
	} {
		d := Destination{URL: in}
		a, err := d.srtAddress()
		if got := fmt.Sprint(a.Rest, " ", a.Options["latency"], " ", a.Options["streamid"]); err != nil || !d.ownSRT() || got != want {
			t.Errorf("%s: %q, %v", in, got, err)
		}
	}
	for _, in := range []string{"rtmp://h/live", "srt://:9000?mode=listener", "srt://h:9000?mode=listener", "srt://h:9000?mode=rendezvous"} {
		if (Destination{URL: in}).ownSRT() {
			t.Errorf("%s goes out by the agent", in)
		}
	}
}

// The destination is there, goes away and comes back; no FFmpeg takes part.
func TestSRTGoesOutByItself(t *testing.T) {
	l, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	host := l.LocalAddr().String()
	l.Close()
	var got atomic.Int64
	receive := func(pass string) (stop func()) {
		a, _ := addr.Parse("srt://" + host + "#mode=listener&latency=120&streamid=sala&passphrase=" + pass)
		in, err := media.NewInput(a, media.Config{})
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan struct{})
		go func() {
			defer close(done)
			for ctx.Err() == nil {
				_ = in.Run(ctx, func(b []byte) { got.Add(int64(len(b))) })
			}
		}()
		return func() { cancel(); <-done }
	}
	f := newFan()
	go func() {
		b := bytes.Repeat(append([]byte{0x47, 0x1F, 0xFF, 0x10}, make([]byte, 184)...), 21)
		for t.Context().Err() == nil {
			f.write(bytes.Clone(b), time.Now())
			time.Sleep(10 * time.Millisecond)
		}
	}()
	begin := func(pass string) *pusher {
		p := newPusher("no-ffmpeg-here", "d", f, func() bool { return true }, func() {})
		p.address = func(context.Context) (Destination, error) {
			return Destination{URL: "srt://" + host + "?latency=120&streamid=sala&passphrase=" + pass}, nil
		}
		p.start(t.Context())
		t.Cleanup(func() { p.cancel(); <-p.done })
		return p
	}
	is := func(p *pusher, state, code string) func() bool {
		return func() bool { v := p.snapshot(time.Now()); return v.State == state && v.Error == code }
	}
	p := begin("0123456789ab")
	waitFor(t, 8*time.Second, "nobody answers", is(p, pushRetrying, codeUnreachable))
	stop := receive("0123456789ab")
	waitFor(t, 15*time.Second, "it goes out", func() bool { return is(p, pushLive, "")() && got.Load() > 100_000 })
	stop()
	waitFor(t, 12*time.Second, "it is cut", is(p, pushRetrying, codeDropped))
	stop = receive("changed-in-between")
	waitFor(t, 25*time.Second, "the password was changed there", is(p, pushRetrying, codeRejected))
	stop()
	before := got.Load()
	stop = receive("0123456789ab")
	defer stop()
	waitFor(t, 40*time.Second, "it comes back", func() bool { return is(p, pushLive, "")() && got.Load() > before+100_000 })
	waitFor(t, 5*time.Second, "its rate", func() bool { return p.snapshot(time.Now()).Kbps > 0 })
	if v := p.snapshot(time.Now()); v.Bytes < got.Load() {
		t.Errorf("%+v of %d", v, got.Load())
	}
	p.cancel()
	<-p.done
	waitFor(t, 15*time.Second, "another password", is(begin("not-the-password"), pushRetrying, codeRejected))
}
