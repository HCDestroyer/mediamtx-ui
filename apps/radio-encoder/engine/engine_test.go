package engine

import (
	"bufio"
	"bytes"
	"context"
	"net"
	"net/http"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	srt "github.com/datarhei/gosrt"

	"nodo/radioenc/capture"
)

// fakeIcecast is a source endpoint that records what each connection sent.
type fakeIcecast struct {
	ln       net.Listener
	password string
	mu       sync.Mutex
	conns    []*bytes.Buffer
	headers  []http.Header
	titles   []string
	paths    []string // each connection's mount
	refuse   bool
}

// connsTo counts the connections to a mount.
func (f *fakeIcecast) connsTo(path string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, p := range f.paths {
		if p == path {
			n++
		}
	}
	return n
}

func newFakeIcecast(t *testing.T, password string) *fakeIcecast {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	f := &fakeIcecast{ln: ln, password: password}
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go f.serve(c)
		}
	}()
	t.Cleanup(func() { ln.Close() })
	return f
}

func (f *fakeIcecast) serve(c net.Conn) {
	defer c.Close()
	br := bufio.NewReader(c)
	req, err := http.ReadRequest(br)
	if err != nil {
		return
	}
	_, pass, _ := req.BasicAuth()
	if req.URL.Path == "/admin/metadata" {
		f.mu.Lock()
		f.titles = append(f.titles, req.URL.Query().Get("song"))
		f.mu.Unlock()
		c.Write([]byte("HTTP/1.0 200 OK\r\nContent-Length: 0\r\n\r\n"))
		return
	}
	f.mu.Lock()
	refuse := f.refuse
	f.mu.Unlock()
	if pass != f.password || refuse {
		c.Write([]byte("HTTP/1.0 401 Unauthorized\r\n\r\n"))
		return
	}
	c.Write([]byte("HTTP/1.0 200 OK\r\n\r\n"))
	buf := &bytes.Buffer{}
	f.mu.Lock()
	f.conns = append(f.conns, buf)
	f.headers = append(f.headers, req.Header)
	f.paths = append(f.paths, req.URL.Path)
	f.mu.Unlock()
	b := make([]byte, 4096)
	for {
		n, err := br.Read(b)
		f.mu.Lock()
		buf.Write(b[:n])
		f.mu.Unlock()
		if err != nil {
			return
		}
	}
}

// received is what connection i sent so far.
func (f *fakeIcecast) received(i int) []byte {
	f.mu.Lock()
	defer f.mu.Unlock()
	if i >= len(f.conns) {
		return nil
	}
	return append([]byte(nil), f.conns[i].Bytes()...)
}

func (f *fakeIcecast) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.conns)
}

func needFFmpeg(t *testing.T) string {
	p, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("no FFmpeg on the PATH")
	}
	return p
}

func waitFor(t *testing.T, what string, d time.Duration, f func() bool) {
	t.Helper()
	end := time.Now().Add(d)
	for !f() {
		if time.Now().After(end) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestParseTarget(t *testing.T) {
	for _, c := range []struct{ in, kind, host, mount, user, pass, sid, err string }{
		{in: "icecast://source:pw@tv.example:8000/live", kind: "icecast", host: "tv.example:8000", mount: "/live", user: "source", pass: "pw"},
		{in: "http://:pw@10.0.0.1/live", kind: "icecast", host: "10.0.0.1:8000", mount: "/live", user: "source", pass: "pw"},
		{in: "https://dj:pw@tv.example/a%20b", kind: "icecast", host: "tv.example:443", mount: "/a%20b", user: "dj", pass: "pw"},
		{in: "srt://10.0.0.1:9000?streamid=live:pw", kind: "srt", host: "10.0.0.1:9000", sid: "live:pw"},
		{in: "srt://:pw@10.0.0.1/live", kind: "srt", host: "10.0.0.1:8890", sid: "live:pw"},
		{in: "icecast://tv.example:8000/live", err: "password"},
		{in: "icecast://source:pw@tv.example:8000", err: "mount point"},
		{in: "rtmp://tv.example/live", err: "must start"},
	} {
		got, err := parseTarget(c.in)
		if c.err != "" {
			if err == nil || !strings.Contains(err.Error(), c.err) {
				t.Fatalf("%s: error %v, want %q", c.in, err, c.err)
			}
			continue
		}
		if err != nil || got.kind != c.kind || got.host != c.host || got.mount != c.mount || got.user != c.user ||
			got.password != c.pass || got.streamID != c.sid {
			t.Fatalf("%s: %+v %v", c.in, got, err)
		}
	}
}

func TestOutputCheckAndRedacted(t *testing.T) {
	o := Output{ID: "a", URL: "srt://10.0.0.1:9000?streamid=live:secret", Codec: "opus"}
	if err := o.check(); err == nil || !strings.Contains(err.Error(), "AAC or MP3") {
		t.Fatalf("opus over SRT: %v", err)
	}
	o.Codec, o.Kbps = "aac", 0
	if err := o.check(); err != nil || o.Kbps != 128 {
		t.Fatalf("aac: %v %d", err, o.Kbps)
	}
	if r := o.Redacted(); strings.Contains(r, "secret") {
		t.Fatalf("redacted %s", r)
	}
	ic := Output{URL: "icecast://source:secret@tv.example:8000/live"}
	for _, id := range []string{"live:se:cr:et", "publish:live:se:cr:et"} {
		if r := (Output{URL: "srt://10.0.0.1:9000?streamid=" + id}).Redacted(); strings.Contains(r, "cr") || !strings.Contains(r, "live") {
			t.Fatalf("a password with colons shows: %s", r)
		}
	}
	if r := ic.Redacted(); strings.Contains(r, "secret") || !strings.Contains(r, "/live") {
		t.Fatalf("redacted %s", r)
	}
	bad := Output{ID: "b", URL: ic.URL, Codec: "mp3", Kbps: 999}
	if err := bad.check(); err == nil {
		t.Fatal("999 kbit/s accepted")
	}
}

func TestReadTitle(t *testing.T) {
	for in, want := range map[string]string{
		"Artista - Canción\r\n":         "Artista - Canción",
		"\xef\xbb\xbfUno\nDos":          "Uno",
		"Coraz\xf3n \x96 Ma\xf1ana\r\n": "Corazón – Mañana", // Windows-1252
		"   ":                           "",
	} {
		if got := readTitle([]byte(in)); got != want {
			t.Fatalf("readTitle(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestMeter(t *testing.T) {
	var m capture.Meter
	tone := capture.NewTone(1000, 48000, 2)
	b, _ := tone.Read()
	m.Add(b, 2)
	lv, clip := m.Take()
	if len(lv) != 2 || clip || lv[0].Peak < -12.1 || lv[0].Peak > -11.9 || lv[0].RMS < -15.2 || lv[0].RMS > -14.9 {
		t.Fatalf("levels %+v clip %v", lv, clip)
	}
	m.Add([]float32{1, -1}, 2)
	if lv, clip = m.Take(); !clip || lv[1].Peak != 0 {
		t.Fatalf("full scale: %+v %v", lv, clip)
	}
	if lv, _ = m.Take(); lv[0].Peak != capture.Floor {
		t.Fatalf("after take: %+v", lv)
	}
}

// TestBoothToIcecast sends a test tone through real FFmpeg in each codec, with titles, a server restart and going
// off the air.
func TestBoothToIcecast(t *testing.T) {
	ff := needFFmpeg(t)
	srv := newFakeIcecast(t, "pw")
	addr := srv.ln.Addr().String()
	cfg := Config{Input: "tone", Station: Station{Name: "Radio de prueba", Genre: "Varios"}, Outputs: []Output{
		{ID: "mp3", URL: "icecast://source:pw@" + addr + "/a", Codec: "mp3", Kbps: 128},
		{ID: "aac", URL: "icecast://source:pw@" + addr + "/b", Codec: "aac", Kbps: 48},
		{ID: "opus", URL: "icecast://source:pw@" + addr + "/c", Codec: "opus", Kbps: 64, Mono: true},
	}}
	e, err := New(cfg, ff, "test")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	e.Start(ctx)
	defer e.Stop()
	time.Sleep(300 * time.Millisecond)
	if n := srv.count(); n != 0 {
		t.Fatalf("%d connections before going on the air", n)
	}
	e.SetOnAir(true)
	onAir := func() bool {
		for _, o := range e.Status().Outputs {
			if o.State != StateOnAir || o.Bytes < 8000 {
				return false
			}
		}
		return true
	}
	waitFor(t, "three outputs on the air", 10*time.Second, onAir)
	e.SetTitle(ctx, "Artista - Canción")
	waitFor(t, "titles", 5*time.Second, func() bool { srv.mu.Lock(); defer srv.mu.Unlock(); return len(srv.titles) == 3 })

	starts := map[string]func([]byte) bool{
		"audio/mpeg": func(b []byte) bool { return len(b) > 2 && b[0] == 0xff && b[1]&0xe0 == 0xe0 },
		"audio/aac":  func(b []byte) bool { return len(b) > 2 && b[0] == 0xff && b[1]&0xf6 == 0xf0 },
		"audio/ogg": func(b []byte) bool {
			return bytes.HasPrefix(b, []byte("OggS")) && bytes.Contains(b[:200], []byte("OpusHead"))
		},
	}
	srv.mu.Lock()
	for i, h := range srv.headers {
		ct := h.Get("Content-Type")
		if !starts[ct](srv.conns[i].Bytes()) || h.Get("Ice-Name") != "Radio de prueba" || h.Get("Ice-Bitrate") == "" {
			t.Fatalf("connection %d: %s, %q, starts % x", i, ct, h.Get("Ice-Name"), srv.conns[i].Bytes()[:4])
		}
	}
	srv.mu.Unlock()
	s := e.Status()
	if !s.Input.Running || s.Input.Format.Rate != 48000 || len(s.Input.Levels) != 2 || s.Input.Levels[0].Peak > -11 {
		t.Fatalf("input %+v", s.Input)
	}

	// The opus output is mono at 64 kbit/s (variable: a pure tone and Ogg pages move it around).
	before := e.Status().Outputs[2].Bytes
	time.Sleep(4 * time.Second)
	rate := float64(e.Status().Outputs[2].Bytes-before) * 8 / 4 / 1000
	if rate < 30 || rate > 130 {
		t.Fatalf("opus at %.0f kbit/s", rate)
	}

	// Off the air: every output disconnects; back on: each reconnects with a fresh stream.
	e.SetOnAir(false)
	waitFor(t, "off the air", 5*time.Second, func() bool {
		for _, o := range e.Status().Outputs {
			if o.State != StateOff {
				return false
			}
		}
		return true
	})
	e.SetOnAir(true)
	waitFor(t, "back on the air", 10*time.Second, func() bool {
		return srv.count() == 6 && len(srv.received(3)) > 1000 && len(srv.received(4)) > 1000 && len(srv.received(5)) > 1000
	})
	srv.mu.Lock()
	defer srv.mu.Unlock()
	for i := 3; i < 6; i++ {
		ct := srv.headers[i].Get("Content-Type")
		if b := srv.conns[i].Bytes(); !starts[ct](b) {
			t.Fatalf("reconnection %d (%s) starts % x", i, ct, b[:min(len(b), 8)])
		}
	}
}

func TestWrongPasswordRetries(t *testing.T) {
	ff := needFFmpeg(t)
	srv := newFakeIcecast(t, "right")
	e, err := New(Config{Input: "tone", Outputs: []Output{{ID: "x", URL: "icecast://source:wrong@" + srv.ln.Addr().String() + "/a"}}}, ff, "test")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	e.Start(ctx)
	defer e.Stop()
	e.SetOnAir(true)
	waitFor(t, "the refusal", 5*time.Second, func() bool {
		o := e.Status().Outputs[0]
		return o.State == StateRetrying && strings.Contains(o.Error, "password") && !o.Retry.IsZero()
	})
}

func TestNoFFmpeg(t *testing.T) {
	_, err := New(Config{Input: "tone"}, "no-such-ffmpeg-here", "test")
	if err == nil || !strings.Contains(err.Error(), "FFmpeg") {
		t.Fatalf("got %v", err)
	}
}

func TestSRTRefusal(t *testing.T) {
	for code, want := range map[srt.RejectionReason]string{
		srt.REJ_BADSECRET: "password", srt.REJ_RESOURCE: "already has a source", srt.REJ_PEER: "no such station",
		srt.REJ_SYSTEM: "stream id or the password",
	} {
		msg := "connection rejected: REJECT (" + strconv.FormatUint(uint64(code), 32) + ")"
		if got := srtRefusal(msg).Error(); !strings.Contains(got, want) {
			t.Errorf("%d: %s", code, got)
		}
	}
}

// TestReconfigure: changing one output leaves the others on their connections; a new input restarts them all.
func TestReconfigure(t *testing.T) {
	ff := needFFmpeg(t)
	srv := newFakeIcecast(t, "pw")
	addr := srv.ln.Addr().String()
	out := func(id string, kbps int) Output {
		return Output{ID: id, URL: "icecast://source:pw@" + addr + "/" + id, Codec: "mp3", Kbps: kbps}
	}
	cfg := Config{Input: "tone", Outputs: []Output{out("a", 128), out("b", 128)}}
	e, err := New(cfg, ff, "test")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	e.Start(ctx)
	defer e.Stop()
	e.SetOnAir(true)
	state := func(id string) OutputStatus {
		for _, o := range e.Status().Outputs {
			if o.ID == id {
				return o
			}
		}
		return OutputStatus{}
	}
	waitFor(t, "a and b on the air", 10*time.Second, func() bool {
		return state("a").Bytes > 8000 && state("b").Bytes > 8000
	})
	bBytes := state("b").Bytes
	// b changes its bitrate, c is new: a stays on its connection.
	cfg.Outputs = []Output{out("a", 128), out("b", 96), out("c", 64)}
	if err := e.Reconfigure(cfg); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "b again and c", 10*time.Second, func() bool {
		return srv.connsTo("/b") == 2 && srv.connsTo("/c") == 1 && state("b").State == StateOnAir && state("c").State == StateOnAir
	})
	if n := srv.connsTo("/a"); n != 1 || state("a").State != StateOnAir {
		t.Fatalf("a reconnected: %d connections, %s", n, state("a").State)
	}
	if st := state("b"); st.Kbps != 96 || st.Bytes < bBytes {
		t.Fatalf("b after the change: %+v", st)
	}
	// b goes away.
	cfg.Outputs = []Output{out("a", 128), out("c", 64)}
	if err := e.Reconfigure(cfg); err != nil {
		t.Fatal(err)
	}
	if s := e.Status(); len(s.Outputs) != 2 || state("b").ID != "" {
		t.Fatalf("b still there: %+v", s.Outputs)
	}
	if err := e.Reconfigure(Config{Outputs: []Output{{URL: "ftp://x/y"}}}); err == nil {
		t.Fatal("a bad configuration was taken")
	}
	// A new input: every output starts again from it.
	cfg.Input = "tone:880"
	if err := e.Reconfigure(cfg); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "all again on the new input", 10*time.Second, func() bool {
		return srv.connsTo("/a") == 2 && srv.connsTo("/c") == 2 && e.Status().Input.ID == "tone:880" &&
			state("a").State == StateOnAir && state("c").State == StateOnAir
	})
}

func TestTitleTarget(t *testing.T) {
	for in, want := range map[string]string{
		"srt://10.0.0.1:8890?streamid=live:se:cr":                  "10.0.0.1:8000 /live se:cr",
		"srt://10.0.0.1?streamid=publish:live:pw&meta=18100":       "10.0.0.1:18100 /live pw",
		"srt://radio.example?streamid=live&passphrase=long-secret": "radio.example:8000 /live long-secret",
		"srt://10.0.0.1?streamid=live:pw&meta=0":                   "",
		"icecast://source:pw@10.0.0.1:8000/live":                   "10.0.0.1:8000 /live pw",
	} {
		tg, _ := parseTarget(in)
		got := ""
		if tt, ok := titleTarget(tg); ok {
			got = tt.host + " " + tt.mount + " " + tt.password
		}
		if got != want {
			t.Errorf("%s: %q, want %q", in, got, want)
		}
	}
}
