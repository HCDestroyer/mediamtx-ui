package radio

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"nodo/agent/internal/module"
)

type suite struct {
	t      *testing.T
	m      *Module
	api    *httptest.Server
	ctx    context.Context
	cancel context.CancelFunc
}

func newSuite(t *testing.T) *suite {
	t.Helper()
	// The recordings do not depend on how full this machine's disk is.
	s := &suite{t: t, m: &Module{addr: func(int) string { return "127.0.0.1:0" },
		recFree: func(string) (uint64, bool) { return 1 << 40, true }}}
	s.ctx, s.cancel = context.WithCancel(context.Background())
	if err := s.m.Setup(&module.Host{Ctx: s.ctx, Log: slog.New(slog.NewTextHandler(io.Discard, nil)), DataDir: t.TempDir()}); err != nil {
		t.Fatal(err)
	}
	// Most tests make several stations: they run with a license without limits (license_test covers the demo).
	s.m.lic.mu.Lock()
	s.m.lic.lic = license{Key: "test-license-key", Plan: &Plan{}, Until: time.Now().Add(24 * time.Hour).Unix()}
	s.m.lic.mu.Unlock()
	mux := http.NewServeMux()
	open := func(h http.HandlerFunc) http.HandlerFunc { return h }
	s.m.Routes(module.Router{Mux: mux, Auth: open, Operator: open, Admin: open})
	s.api = httptest.NewServer(mux)
	t.Cleanup(func() {
		s.api.Close()
		s.m.Close()
		s.cancel()
	})
	return s
}

// call uses the panel's API and decodes the answer into out (when not nil).
func (s *suite) call(method, path string, body any, out any) int {
	s.t.Helper()
	var r io.Reader
	switch b := body.(type) {
	case nil:
	case []byte:
		r = bytes.NewReader(b)
	default:
		data, _ := json.Marshal(b)
		r = bytes.NewReader(data)
	}
	req, _ := http.NewRequest(method, s.api.URL+path, r)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		s.t.Fatal(err)
	}
	defer res.Body.Close()
	if out != nil {
		_ = json.NewDecoder(res.Body).Decode(out)
	}
	return res.StatusCode
}

func (s *suite) addrs() (string, string) {
	s.m.mu.Lock()
	defer s.m.mu.Unlock()
	return s.m.srv.listening()
}

func (s *suite) station(id string, inputs ...Input) Station {
	s.t.Helper()
	var st Station
	if code := s.call("POST", "/api/v1/radio/stations", Station{ID: id, Name: "Radio " + id, Genre: "Pop", Inputs: inputs, ShortURL: true}, &st); code != 201 {
		s.t.Fatalf("create station: %d", code)
	}
	return st
}

func (s *suite) live(id string) liveView {
	_, mt, ok := s.m.lookup(id)
	if !ok {
		s.t.Fatalf("no station %s", id)
	}
	return mt.view()
}

// waitFor polls cond for up to 3 s.
func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	for end := time.Now().Add(3 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		if cond() {
			return
		}
	}
	t.Fatalf("timed out waiting for %s", what)
}

// source is a connected encoder that sends MP3 frames filled with a byte until stopped.
type source struct {
	c    net.Conn
	stop chan struct{}
	done chan struct{}
}

func basic(pass string) string {
	return "Basic " + base64.StdEncoding.EncodeToString([]byte("source:"+pass))
}

// icecast connects an Icecast SOURCE (or PUT) and reads the answer's status line.
func icecast(t *testing.T, addr, mount, pass, method string) (net.Conn, *bufio.Reader, string) {
	t.Helper()
	c, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	req := method + " /" + mount + " HTTP/1.0\r\nAuthorization: " + basic(pass) +
		"\r\nContent-Type: audio/mpeg\r\nice-name: Test\r\nice-bitrate: 128\r\nUser-Agent: test-encoder\r\n"
	if method == "PUT" {
		req = strings.Replace(req, "HTTP/1.0", "HTTP/1.1", 1) + "Host: tv.example\r\nExpect: 100-continue\r\n"
	}
	if _, err := io.WriteString(c, req+"\r\n"); err != nil {
		t.Fatal(err)
	}
	_ = c.SetReadDeadline(time.Now().Add(3 * time.Second))
	br := bufio.NewReader(c)
	line, _ := br.ReadString('\n')
	if strings.Contains(line, "100 Continue") {
		_, _ = br.ReadString('\n')
		line, _ = br.ReadString('\n')
	}
	return c, br, strings.TrimSpace(line)
}

// run sends frames filled with fill at about four times real time until stop.
func run(c net.Conn, fill byte) *source {
	src := &source{c: c, stop: make(chan struct{}), done: make(chan struct{})}
	go func() {
		defer close(src.done)
		for {
			select {
			case <-src.stop:
				return
			default:
			}
			if _, err := c.Write(mp3Frames(fill, 4)); err != nil {
				return
			}
			time.Sleep(25 * time.Millisecond)
		}
	}()
	return src
}

func (src *source) close() {
	close(src.stop)
	<-src.done
	src.c.Close()
}

func startSource(t *testing.T, addr, mount, pass string, fill byte) *source {
	t.Helper()
	c, _, status := icecast(t, addr, mount, pass, "SOURCE")
	if !strings.Contains(status, "200") {
		t.Fatalf("source answer %q", status)
	}
	return run(c, fill)
}

// player is a connected listener.
type player struct {
	c       net.Conn
	br      *bufio.Reader
	res     *http.Response
	metaint int
	left    int
	titles  []string
}

func listen(t *testing.T, addr, mount string, meta bool) *player {
	t.Helper()
	c, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	req := "GET /" + mount + " HTTP/1.0\r\nUser-Agent: test-player\r\n"
	if meta {
		req += "Icy-MetaData: 1\r\n"
	}
	_, _ = io.WriteString(c, req+"\r\n")
	_ = c.SetReadDeadline(time.Now().Add(5 * time.Second))
	p := &player{c: c, br: bufio.NewReader(c)}
	res, err := http.ReadResponse(p.br, nil)
	if err != nil {
		t.Fatal(err)
	}
	p.res = res
	p.metaint, _ = strconv.Atoi(res.Header.Get("icy-metaint"))
	p.left = p.metaint
	return p
}

// audio reads n bytes of audio, taking the ICY blocks out.
func (p *player) audio(t *testing.T, n int) []byte {
	t.Helper()
	out := make([]byte, 0, n)
	for len(out) < n {
		k := n - len(out)
		if p.metaint > 0 {
			k = min(k, p.left)
		}
		buf := make([]byte, k)
		if _, err := io.ReadFull(p.br, buf); err != nil {
			t.Fatalf("read audio: %v", err)
		}
		out = append(out, buf...)
		if p.metaint > 0 {
			p.left -= k
			if p.left == 0 {
				l, _ := p.br.ReadByte()
				if l > 0 {
					meta := make([]byte, int(l)*16)
					_, _ = io.ReadFull(p.br, meta)
					p.titles = append(p.titles, string(bytes.TrimRight(meta, "\x00")))
				}
				p.left = p.metaint
			}
		}
	}
	return out
}

// until reads audio until a frame filled with fill shows up.
func (p *player) until(t *testing.T, fill byte) {
	t.Helper()
	want := bytes.Repeat([]byte{fill}, 64)
	var seen []byte
	for end := time.Now().Add(4 * time.Second); time.Now().Before(end); {
		seen = append(seen, p.audio(t, 417)...)
		if bytes.Contains(seen, want) {
			return
		}
		if len(seen) > 1<<16 {
			seen = seen[len(seen)-4096:]
		}
	}
	t.Fatalf("no audio filled with %d", fill)
}

func TestIcecastSourceAndListener(t *testing.T) {
	s := newSuite(t)
	st := s.station("live")
	pass := st.Inputs[0].Password
	if len(pass) < 8 {
		t.Fatalf("generated password %q", pass)
	}
	addr, _ := s.addrs()

	// Off the air: like Icecast, a 404.
	if res := listen(t, addr, "live", false).res; res.StatusCode != 404 {
		t.Fatalf("off the air: %d", res.StatusCode)
	}
	src := startSource(t, addr, "live", pass, 1)
	defer src.close()
	waitFor(t, "on the air", func() bool { return s.live("live").OnAir })

	p := listen(t, addr, "live", true)
	if p.res.StatusCode != 200 || p.res.Header.Get("Content-Type") != "audio/mpeg" || p.res.Header.Get("icy-name") != "Radio live" ||
		p.metaint != 16000 || p.res.Header.Get("icy-br") != "128" {
		t.Fatalf("listener headers: %d %v", p.res.StatusCode, p.res.Header)
	}
	first := p.audio(t, 4)
	if first[0] != 0xff || first[1] != 0xfb {
		t.Fatalf("a listener starts on a frame, got % x", first)
	}

	// A title from the encoder reaches the listener.
	c, _ := net.Dial("tcp", addr)
	_, _ = io.WriteString(c, "GET /admin/metadata?mount=/live&mode=updinfo&song=Artista+-+Canci%F3n HTTP/1.0\r\nAuthorization: "+basic(pass)+"\r\n\r\n")
	res, err := http.ReadResponse(bufio.NewReader(c), nil)
	if err != nil || res.StatusCode != 200 {
		t.Fatalf("metadata: %v %v", res, err)
	}
	c.Close()
	waitFor(t, "title", func() bool { return s.live("live").Title == "Artista - Canción" })
	for range 40 {
		p.audio(t, 16000)
		if len(p.titles) > 0 && strings.Contains(p.titles[len(p.titles)-1], "Artista - Canción") {
			break
		}
	}
	if len(p.titles) == 0 || !strings.Contains(p.titles[len(p.titles)-1], "StreamTitle='Artista - Canción';") {
		t.Fatalf("titles %q", p.titles)
	}

	// The same input twice: refused like Icecast.
	if _, _, status := icecast(t, addr, "live", pass, "SOURCE"); !strings.Contains(status, "403") {
		t.Fatalf("second source: %q", status)
	}
	v := s.live("live")
	if v.Listeners != 1 || v.Format != FormatMP3 || v.Kbps != 128 || len(v.Sources) != 1 || v.Sources[0].Agent != "test-encoder" {
		t.Fatalf("live view %+v", v)
	}
}

func TestWrongPasswordAndBan(t *testing.T) {
	s := newSuite(t)
	s.station("live")
	addr, _ := s.addrs()
	if _, _, status := icecast(t, addr, "nope", "whatever1", "SOURCE"); !strings.Contains(status, "404") {
		t.Fatalf("unknown mount: %q", status)
	}
	for i := range failLimit {
		if _, _, status := icecast(t, addr, "live", "wrongpass", "SOURCE"); !strings.Contains(status, "401") {
			t.Fatalf("attempt %d: %q", i, status)
		}
	}
	if _, _, status := icecast(t, addr, "live", "wrongpass", "SOURCE"); !strings.Contains(status, "429") {
		t.Fatalf("after the limit: %q", status)
	}
}

func TestPutSource(t *testing.T) {
	s := newSuite(t)
	st := s.station("stream.mp3")
	addr, _ := s.addrs()
	c, _, status := icecast(t, addr, "stream.mp3", st.Inputs[0].Password, "PUT")
	if !strings.Contains(status, "200") {
		t.Fatalf("PUT answer %q", status)
	}
	src := run(c, 5)
	defer src.close()
	// A listener that comes before the first audio gets the off-air 404: wait as the other tests do.
	waitFor(t, "on the air", func() bool { return s.live("stream.mp3").OnAir })
	listen(t, addr, "stream.mp3", false).until(t, 5)
}

func TestShoutcastV1(t *testing.T) {
	s := newSuite(t)
	st := s.station("live")
	_, sc := s.addrs()
	c, err := net.Dial("tcp", sc)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	_, _ = io.WriteString(c, st.Inputs[0].Password+":#1\r\n")
	br := bufio.NewReader(c)
	_ = c.SetReadDeadline(time.Now().Add(3 * time.Second))
	if line, _ := br.ReadString('\n'); line != "OK2\r\n" {
		t.Fatalf("answer %q", line)
	}
	_, _ = io.WriteString(c, "content-type:audio/mpeg\r\nicy-name:Zara\r\nicy-br:128\r\n\r\n")
	src := run(c, 7)
	defer close(src.stop)
	waitFor(t, "on the air", func() bool { return s.live("live").OnAir })
	if v := s.live("live"); v.Sources[0].Agent != "SHOUTcast v1" {
		t.Fatalf("source %+v", v.Sources[0])
	}
	addr, _ := s.addrs()
	// SHOUTcast titles come by /admin.cgi with the password.
	hc, _ := net.Dial("tcp", addr)
	_, _ = io.WriteString(hc, "GET /admin.cgi?pass="+st.Inputs[0].Password+"&mode=updinfo&song=Zara+Song HTTP/1.0\r\n\r\n")
	if res, err := http.ReadResponse(bufio.NewReader(hc), nil); err != nil || res.StatusCode != 200 {
		t.Fatalf("admin.cgi: %v %v", res, err)
	}
	hc.Close()
	waitFor(t, "title", func() bool { return s.live("live").Title == "Zara Song" })

	bad, _ := net.Dial("tcp", sc)
	defer bad.Close()
	_, _ = io.WriteString(bad, "wrong-password\r\n")
	if line, _ := bufio.NewReader(bad).ReadString('\n'); line != "invalid password\r\n" {
		t.Fatalf("wrong password answer %q", line)
	}
}

// A booth with a higher priority goes over the base studio and gives the air back when it leaves; the listener stays.
func TestBoothOverBase(t *testing.T) {
	s := newSuite(t)
	st := s.station("live", Input{ID: "base", Name: "Estudio", Priority: 0}, Input{ID: "booth", Name: "Cabina 2", Priority: 10})
	addr, _ := s.addrs()
	base := startSource(t, addr, "live", st.Inputs[0].Password, 1)
	defer base.close()
	waitFor(t, "base on the air", func() bool { return s.live("live").Input == "base" })
	p := listen(t, addr, "live", false)
	p.until(t, 1)

	booth := startSource(t, addr, "live", st.Inputs[1].Password, 2)
	waitFor(t, "booth on the air", func() bool { return s.live("live").Input == "booth" })
	p.until(t, 2)
	booth.close()
	waitFor(t, "base back", func() bool { return s.live("live").Input == "base" })
	p.until(t, 1)
	if v := s.live("live"); v.Switches < 3 || v.Listeners != 1 {
		t.Fatalf("live view %+v", v)
	}
}

// The waiting audio keeps the station on the air with no source; a source takes over and hands it back.
func TestWaitingAudio(t *testing.T) {
	s := newSuite(t)
	st := s.station("live")
	hold := func(data []byte) map[string]string {
		return map[string]string{"name": "espera.mp3", "data": base64.StdEncoding.EncodeToString(data)}
	}
	if code := s.call("PUT", "/api/v1/radio/stations/live/hold", hold([]byte("not audio at all")), nil); code != 400 {
		t.Fatalf("bad waiting audio: %d", code)
	}
	var out map[string]any
	if code := s.call("PUT", "/api/v1/radio/stations/live/hold", hold(mp3Frames(9, 80)), &out); code != 200 {
		t.Fatalf("waiting audio: %d %v", code, out)
	}
	waitFor(t, "waiting audio on the air", func() bool { return s.live("live").Input == "hold" })
	if v := s.live("live"); v.Title != "Radio live" {
		t.Fatalf("hold title %q", v.Title)
	}
	addr, _ := s.addrs()
	p := listen(t, addr, "live", false)
	if p.res.StatusCode != 200 {
		t.Fatalf("listener: %d", p.res.StatusCode)
	}
	p.until(t, 9)
	src := startSource(t, addr, "live", st.Inputs[0].Password, 3)
	waitFor(t, "source on the air", func() bool { return s.live("live").Input == st.Inputs[0].ID })
	p.until(t, 3)
	src.close()
	waitFor(t, "waiting audio back", func() bool { return s.live("live").Input == "hold" })
	p.until(t, 9)

	if code := s.call("DELETE", "/api/v1/radio/stations/live/hold", nil, nil); code != 204 {
		t.Fatalf("delete hold: %d", code)
	}
	waitFor(t, "off the air", func() bool { return !s.live("live").OnAir })
}

// A stalled source (connected, sending nothing) gives the air to the next input after stallAfter.
func TestStalledSourceGivesWay(t *testing.T) {
	s := newSuite(t)
	st := s.station("live", Input{ID: "base", Priority: 0}, Input{ID: "booth", Priority: 10})
	addr, _ := s.addrs()
	base := startSource(t, addr, "live", st.Inputs[0].Password, 1)
	defer base.close()
	c, _, _ := icecast(t, addr, "live", st.Inputs[1].Password, "SOURCE")
	defer c.Close()
	_, _ = c.Write(mp3Frames(2, 10))
	waitFor(t, "booth on the air", func() bool { return s.live("live").Input == "booth" })
	time.Sleep(stallAfter)
	waitFor(t, "base back after the stall", func() bool { return s.live("live").Input == "base" })
}

func TestOggListenerGetsHeaders(t *testing.T) {
	s := newSuite(t)
	st := s.station("opus")
	addr, _ := s.addrs()
	c, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	_, _ = io.WriteString(c, "SOURCE /opus HTTP/1.0\r\nAuthorization: "+basic(st.Inputs[0].Password)+"\r\nContent-Type: audio/ogg\r\n\r\n")
	_, _ = bufio.NewReader(c).ReadString('\n')
	_, _ = c.Write(append(opusHeaders(), opusAudio(0, 200, 4)...))
	waitFor(t, "on the air", func() bool { return s.live("opus").Format == FormatOgg })
	// Joins with a 2 s burst into 4 s of audio: the headers come first anyway.
	p := listen(t, addr, "opus", true)
	if p.metaint != 0 || p.res.Header.Get("Content-Type") != "audio/ogg" {
		t.Fatalf("ogg headers: %v", p.res.Header)
	}
	got := p.audio(t, 200)
	if !bytes.HasPrefix(got, []byte("OggS")) || !bytes.Contains(got, []byte("OpusHead")) {
		t.Fatalf("starts with % x", got[:40])
	}
}

func TestStatusAndPlaylists(t *testing.T) {
	s := newSuite(t)
	st := s.station("live")
	st.Public = true // only a public station is on the status page and the index
	if code := s.call("PUT", "/api/v1/radio/stations/live", st, nil); code != 200 {
		t.Fatalf("make public: %d", code)
	}
	path := listenPath(st)
	addr, _ := s.addrs()
	src := startSource(t, addr, "live", st.Inputs[0].Password, 1)
	defer src.close()
	waitFor(t, "on the air", func() bool { return s.live("live").OnAir })
	get := func(path string) (*http.Response, string) {
		res, err := http.Get("http://" + addr + path)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		return res, string(b)
	}
	res, body := get("/status-json.xsl")
	var status struct {
		Icestats struct {
			Source struct {
				Listenurl  string `json:"listenurl"`
				ServerName string `json:"server_name"`
				Bitrate    int    `json:"bitrate"`
			} `json:"source"`
		} `json:"icestats"`
	}
	if err := json.Unmarshal([]byte(body), &status); err != nil || res.Header.Get("Access-Control-Allow-Origin") != "*" {
		t.Fatalf("status %s: %v", body, err)
	}
	if src := status.Icestats.Source; src.ServerName != "Radio live" || src.Bitrate != 128 || !strings.HasSuffix(src.Listenurl, path) {
		t.Fatalf("status source %+v, want %s", src, path)
	}
	// The playlists give the address with the key, whichever address they were asked at.
	for _, p := range []string{path + ".m3u", "/live.m3u"} {
		if _, body := get(p); !strings.Contains(body, "http://"+addr+path) {
			t.Fatalf("m3u at %s: %q", p, body)
		}
	}
	if _, body := get(path + ".pls"); !strings.Contains(body, "File1=http://"+addr+path) {
		t.Fatalf("pls %q", body)
	}
	if _, body := get("/"); !strings.Contains(body, "Radio live") || !strings.Contains(body, path) {
		t.Fatalf("index %q", body)
	}
}

func TestListenerAddresses(t *testing.T) {
	s := newSuite(t)
	addr, _ := s.addrs()
	var st Station
	if code := s.call("POST", "/api/v1/radio/stations", Station{ID: "secreta", Name: "Radio Canción Ñandú", Key: "elegida-por-el-cliente",
		Inputs: []Input{{ID: "main"}}}, &st); code != 201 {
		t.Fatalf("create: %d", code)
	}
	if len(st.Key) != keyLen || st.ShortURL {
		t.Fatalf("a new station: key %q short %v", st.Key, st.ShortURL)
	}
	path := listenPath(st)
	if !strings.HasPrefix(path, "/radio-cancion-nandu-") {
		t.Fatalf("listen path %s", path)
	}
	src := startSource(t, addr, "secreta", st.Inputs[0].Password, 3)
	defer src.close()
	waitFor(t, "on the air", func() bool { return s.live("secreta").OnAir })
	listen(t, addr, strings.TrimPrefix(path, "/"), false).until(t, 3)
	// The name part is only for people: after a rename the old address still plays.
	listen(t, addr, "otro-nombre-"+st.Key, false).until(t, 3)
	for _, bad := range []string{"secreta", "secreta.m3u", "radio-cancion-nandu-" + strings.Repeat("a", keyLen)} {
		if res := listen(t, addr, bad, false).res; res.StatusCode != 404 {
			t.Fatalf("%s: %d", bad, res.StatusCode)
		}
	}
	// A private station is neither on the status page nor on the index.
	res, err := http.Get("http://" + addr + "/status-json.xsl")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if strings.Contains(string(b), st.Key) || strings.Contains(string(b), "secreta") {
		t.Fatalf("status shows a private station: %s", b)
	}
	// Saving keeps the key; the short address can be turned on.
	st.ShortURL = true
	var saved Station
	if code := s.call("PUT", "/api/v1/radio/stations/secreta", st, &saved); code != 200 || saved.Key != st.Key {
		t.Fatalf("save: %d key %q", code, saved.Key)
	}
	listen(t, addr, "secreta", false).until(t, 3)
	// A new key stops the old address at once.
	var view stationView
	if code := s.call("POST", "/api/v1/radio/stations/secreta/rekey", nil, &view); code != 200 || view.Key == st.Key || view.ListenPath == path {
		t.Fatalf("rekey: %d %+v", code, view.ListenPath)
	}
	if res := listen(t, addr, strings.TrimPrefix(path, "/"), false).res; res.StatusCode != 404 {
		t.Fatalf("old address after rekey: %d", res.StatusCode)
	}
	listen(t, addr, strings.TrimPrefix(view.ListenPath, "/"), false).until(t, 3)
}

func TestOldStationsKeepTheirShortAddress(t *testing.T) {
	m := &Module{st: state{Stations: []Station{{ID: "vieja", Outputs: []Output{{ID: "vieja-aac"}}}, {ID: "nueva", Key: "k", ShortURL: false}}}}
	if !m.ensureKeysLocked() {
		t.Fatal("nothing changed")
	}
	old, kept := m.st.Stations[0], m.st.Stations[1]
	if len(old.Key) != keyLen || !old.ShortURL || len(old.Outputs[0].Key) != keyLen || kept.Key != "k" || kept.ShortURL {
		t.Fatalf("after: %+v %+v", old, kept)
	}
	if m.ensureKeysLocked() {
		t.Fatal("changed twice")
	}
}

func TestSlug(t *testing.T) {
	for in, want := range map[string]string{"Radio Canción Ñandú": "radio-cancion-nandu", "  ¡Éxitos 100%!  ": "exitos-100", "日本": "radio",
		"FM 98.5 La Nueva": "fm-98-5-la-nueva"} {
		if got := slug(in); got != want {
			t.Fatalf("slug(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestStationAPI(t *testing.T) {
	s := newSuite(t)
	st := s.station("live", Input{ID: "base"}, Input{ID: "booth", Priority: 5})
	for _, bad := range []Station{
		{ID: "admin", Name: "x"},
		{ID: "a.m3u", Name: "x"},
		{ID: "bad id", Name: "x"},
		{ID: "other", Name: ""},
		{ID: "other", Name: "x", Inputs: []Input{{ID: "a", Password: st.Inputs[0].Password}}},
		{ID: "LIVE", Name: "x"},
		{ID: "other", Name: "x", Inputs: []Input{{ID: "a", Password: "short"}}},
	} {
		if code := s.call("POST", "/api/v1/radio/stations", bad, nil); code != 400 {
			t.Fatalf("%+v: %d", bad, code)
		}
	}
	addr, _ := s.addrs()
	src := startSource(t, addr, "live", st.Inputs[0].Password, 1)
	defer src.close()
	waitFor(t, "on the air", func() bool { return s.live("live").OnAir })

	var list []stationView
	if s.call("GET", "/api/v1/radio/stations", nil, &list); len(list) != 1 || !list[0].Live.OnAir || list[0].Live.Input != "base" {
		t.Fatalf("list %+v", list)
	}
	// A new password for the connected input disconnects its source.
	st.Inputs[0].Password = "newpassword1"
	if code := s.call("PUT", "/api/v1/radio/stations/live", st, nil); code != 200 {
		t.Fatalf("put: %d", code)
	}
	waitFor(t, "source kicked", func() bool { return len(s.live("live").Sources) == 0 })

	src2 := startSource(t, addr, "live", "newpassword1", 1)
	defer src2.close()
	waitFor(t, "back on the air", func() bool { return s.live("live").OnAir })
	var kicked map[string]int
	if s.call("POST", "/api/v1/radio/stations/live/kick", map[string]string{"input": "base"}, &kicked); kicked["kicked"] != 1 {
		t.Fatalf("kick %v", kicked)
	}
	var listeners []listenerView
	if code := s.call("GET", "/api/v1/radio/stations/live/listeners", nil, &listeners); code != 200 {
		t.Fatalf("listeners: %d", code)
	}

	var set settingsView
	if s.call("GET", "/api/v1/radio/settings", nil, &set); set.Port != 8000 || set.BurstMs != 2000 || len(set.Listening) != 2 {
		t.Fatalf("settings %+v", set)
	}
	if code := s.call("PUT", "/api/v1/radio/settings", Settings{Port: 8000, ShoutcastPort: 8000}, nil); code != 400 {
		t.Fatalf("same ports: %d", code)
	}
	if code := s.call("PUT", "/api/v1/radio/settings", Settings{Port: 9000, ShoutcastPort: -1, BurstMs: 0, MetaInt: 8192}, &set); code != 200 ||
		len(set.Listening) != 1 || set.BurstMs != 0 {
		t.Fatalf("settings put: %d %+v", code, set)
	}
	if code := s.call("DELETE", "/api/v1/radio/stations/live", nil, nil); code != 204 {
		t.Fatalf("delete: %d", code)
	}
	if _, _, ok := s.m.lookup("live"); ok {
		t.Fatal("station still there")
	}
}

// Many listeners on one station all get the audio; a burst of 0 starts at the live edge.
func TestManyListeners(t *testing.T) {
	if testing.Short() {
		t.Skip("load")
	}
	s := newSuite(t)
	st := s.station("live")
	addr, _ := s.addrs()
	src := startSource(t, addr, "live", st.Inputs[0].Password, 1)
	defer src.close()
	waitFor(t, "on the air", func() bool { return s.live("live").OnAir })
	const n = 200
	var wg sync.WaitGroup
	errs := make(chan string, n)
	for range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			c, err := net.Dial("tcp", addr)
			if err != nil {
				errs <- err.Error()
				return
			}
			defer c.Close()
			_, _ = io.WriteString(c, "GET /live HTTP/1.0\r\n\r\n")
			_ = c.SetReadDeadline(time.Now().Add(5 * time.Second))
			res, err := http.ReadResponse(bufio.NewReader(c), nil)
			if err != nil || res.StatusCode != 200 {
				errs <- "status"
				return
			}
			if _, err := io.ReadFull(res.Body, make([]byte, 20000)); err != nil {
				errs <- err.Error()
			}
		}()
	}
	wg.Wait()
	close(errs)
	for e := range errs {
		t.Fatal(e)
	}
	if v := s.live("live"); v.Peak < n/2 || v.Sessions != n {
		t.Fatalf("peak %d sessions %d", v.Peak, v.Sessions)
	}
}

// TestListenersWithAndWithoutTitles mixes players that ask for ICY titles and players that do not: the buffers they
// borrow from the pools must come back whole (a regression where a title buffer came back empty and starved the next
// player for good).
func TestListenersWithAndWithoutTitles(t *testing.T) {
	s := newSuite(t)
	st := s.station("live")
	addr, _ := s.addrs()
	src := startSource(t, addr, "live", st.Inputs[0].Password, 7)
	defer src.close()
	waitFor(t, "on the air", func() bool { return s.live("live").OnAir })
	// Beyond the burst: every player needs many writes, so the pooled buffers go round between them.
	var players []*player
	for i := range 40 {
		players = append(players, listen(t, addr, "live", i%2 == 0))
	}
	for round := range 3 {
		for i, p := range players {
			_ = p.c.SetReadDeadline(time.Now().Add(3 * time.Second))
			if got := p.audio(t, 40000); len(got) != 40000 {
				t.Fatalf("round %d, player %d got %d bytes", round, i, len(got))
			}
		}
	}
	for _, p := range players {
		p.c.Close()
	}
}

func TestPace(t *testing.T) {
	for _, c := range []struct {
		live int64
		want time.Duration
	}{{0, 0}, {49, 0}, {500, 10 * time.Millisecond}, {5000, 100 * time.Millisecond}, {10000, 200 * time.Millisecond}, {50000, 200 * time.Millisecond}} {
		if got := pace(c.live); got != c.want {
			t.Fatalf("pace(%d) = %v, want %v", c.live, got, c.want)
		}
	}
}
