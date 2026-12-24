package radio

import (
	"bufio"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// within fails when f takes longer than it should: the module's lock is stuck.
func within(t *testing.T, d time.Duration, what string, f func()) {
	t.Helper()
	done := make(chan struct{})
	go func() { defer close(done); f() }()
	select {
	case <-done:
	case <-time.After(d):
		t.Fatalf("%s took over %v", what, d)
	}
}

func TestPortsMoveWhileInUse(t *testing.T) {
	s := newSuite(t)
	s.station("live", Input{ID: "main", Password: "password-1"})
	var stop atomic.Bool
	defer stop.Store(true)
	for range 16 {
		go func() {
			for !stop.Load() {
				addr, _ := s.addrsNow()
				if c, err := net.DialTimeout("tcp", addr, time.Second); err == nil {
					_, _ = io.WriteString(c, "GET /status-json.xsl HTTP/1.0\r\n\r\n")
					_, _ = io.Copy(io.Discard, c)
					c.Close()
				}
			}
		}()
	}
	set := defaultSettings()
	for i := range 6 {
		set.ShoutcastPort = 9100 + i
		within(t, 5*time.Second, "moving the port", func() {
			if code := s.call("PUT", "/api/v1/radio/settings", set, nil); code != 200 {
				t.Errorf("settings: %d", code)
			}
		})
	}
}

// addrsNow is addrs while the port may be moving.
func (s *suite) addrsNow() (string, string) {
	s.m.mu.Lock()
	defer s.m.mu.Unlock()
	if s.m.srv == nil {
		return "127.0.0.1:1", ""
	}
	return s.m.srv.listening()
}

func TestSRTPortAlone(t *testing.T) {
	s := newSuite(t)
	s.station("live", Input{ID: "main", Password: "password-1"})
	addr, _ := s.addrs()
	src := startSource(t, addr, "live", "password-1", 1)
	defer src.close()
	waitFor(t, "the source", func() bool { return s.live("live").OnAir })
	var v settingsView
	set := defaultSettings()
	set.SRTPort = 0
	if s.call("PUT", "/api/v1/radio/settings", set, &v); v.SRT != "" {
		t.Fatalf("SRT still open at %s", v.SRT)
	}
	set.SRTPort = 9200
	if s.call("PUT", "/api/v1/radio/settings", set, &v); v.SRT == "" || v.Error != "" {
		t.Fatalf("SRT not open: %+v", v)
	}
	if now, _ := s.addrs(); now != addr || !s.live("live").OnAir {
		t.Fatal("the SRT port took the others with it")
	}
}

func TestLongHead(t *testing.T) {
	s := newSuite(t)
	s.station("live", Input{ID: "main", Password: "password-1"})
	main, sc := s.addrs()
	for _, c := range []struct{ addr, start, line string }{
		{main, "GET / HTTP/1.0\r\nX: ", strings.Repeat("a", 4096)},
		{main, "GET / HTTP/1.0\r\n", strings.Repeat("a: b\r\n", 700)},
		{sc, "", strings.Repeat("a", 4096)},
		{sc, "password-1\r\n", strings.Repeat("icy-a: b\r\n", 400)},
	} {
		conn, err := net.Dial("tcp", c.addr)
		if err != nil {
			t.Fatal(err)
		}
		_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
		_, err = io.WriteString(conn, c.start)
		sent := 0
		for err == nil && sent < 8<<20 {
			var n int
			n, err = io.WriteString(conn, c.line)
			sent += n
		}
		conn.Close()
		if err == nil {
			t.Errorf("%q… took %d bytes of head", c.start, sent)
		}
	}
	// A head of a normal size, then all the audio one wants.
	src := startSource(t, main, "live", "password-1", 1)
	defer src.close()
	waitFor(t, "more audio than a head may have", func() bool { v := s.live("live"); return len(v.Sources) == 1 && v.Sources[0].Bytes > headMax*2 })
}

func TestGuessingWithoutAStation(t *testing.T) {
	for _, head := range []string{"GET /nodo/cabina", "POST /nodo/check", "PUT /", "SOURCE /"} {
		s := newSuite(t)
		s.station("live", Input{ID: "main", Password: "password-1"})
		addr, _ := s.addrs()
		last := ""
		for i := range failLimit + 1 {
			c, err := net.Dial("tcp", addr)
			if err != nil {
				t.Fatal(err)
			}
			fmt.Fprintf(c, "%s HTTP/1.0\r\nAuthorization: %s\r\n\r\n", head, basic(fmt.Sprintf("guess-%04d", i)))
			last, _ = bufio.NewReader(c).ReadString('\n')
			c.Close()
		}
		if !strings.Contains(last, "429") {
			t.Errorf("%s: after %d guesses: %s", head, failLimit+1, last)
		}
	}
}

func TestClientIP(t *testing.T) {
	a, b := net.Pipe()
	defer a.Close()
	defer b.Close()
	local := fakeAddr{a, "127.0.0.1:5"}
	for _, c := range []struct {
		peer net.Conn
		xff  []string
		want string
	}{
		{local, nil, "127.0.0.1"},
		{local, []string{"203.0.113.9"}, "203.0.113.9"},
		{local, []string{"203.0.113.9, 198.51.100.7"}, "198.51.100.7"},
		{local, []string{"203.0.113.9", "198.51.100.7"}, "198.51.100.7"},
		{local, []string{"whatever"}, "127.0.0.1"},
		{fakeAddr{a, "192.0.2.1:5"}, []string{"203.0.113.9"}, "192.0.2.1"},
	} {
		if got := clientIP(c.peer, http.Header{"X-Forwarded-For": c.xff}); got != c.want {
			t.Errorf("%v: %s, not %s", c.xff, got, c.want)
		}
	}
	for addr, want := range map[string]string{"127.0.0.1:1": "", "192.0.2.1:1": "192.0.2.1", "[2001:db8::1:2]:1": "2001:db8::", "[::1]:1": ""} {
		if got := addrKey(fakeAddr{a, addr}.RemoteAddr()); got != want {
			t.Errorf("%s counts for %q", addr, got)
		}
	}
}

type fakeAddr struct {
	net.Conn
	addr string
}

func (f fakeAddr) RemoteAddr() net.Addr { a, _ := net.ResolveTCPAddr("tcp", f.addr); return a }

func TestConnectionsPerAddress(t *testing.T) {
	s := &server{conns: map[net.Conn]string{}, addrs: map[string]int{}}
	var all []net.Conn
	for i := range connPerAddr {
		c := &fakeAddr{addr: fmt.Sprintf("192.0.2.1:%d", i+1)}
		if !s.track(c, true) {
			t.Fatalf("full at %d", i)
		}
		all = append(all, c)
	}
	over := &fakeAddr{addr: "192.0.2.1:9999"}
	if s.track(over, true) {
		t.Fatal("one too many")
	}
	s.track(over, false) // never counted
	if !s.track(&fakeAddr{addr: "192.0.2.2:1"}, true) || !s.track(&fakeAddr{addr: "127.0.0.1:1"}, true) {
		t.Fatal("the others wait too")
	}
	for _, c := range all {
		s.track(c, false)
	}
	if len(s.addrs) != 1 || len(s.conns) != 2 {
		t.Fatalf("left behind: %v", s.addrs)
	}
}

func TestOnePlaylistIsNoListener(t *testing.T) {
	s := newSuite(t)
	st := s.station("live", Input{ID: "main", Password: "password-1"})
	addr, _ := s.addrs()
	src := startSource(t, addr, "live", "password-1", 1)
	defer src.close()
	base := "http://" + addr + listenPath(st) + "/hls.m3u8?s="
	waitFor(t, "the playlist", func() bool { code, _, _ := fetchPage(t, base+"waiting00"); return code == 200 })
	for i := range 20 {
		fetchPage(t, base+fmt.Sprintf("someone%03d", i))
	}
	if n := s.live("live").Listeners; n > 1 {
		t.Fatalf("%d listeners that asked once", n)
	}
	fetchPage(t, base+"someone001")
	fetchPage(t, base+"someone001")
	if n := s.live("live").Sessions; n < 1 || n > 2 {
		t.Fatalf("%d sessions", n)
	}
}

func TestTypesOfASource(t *testing.T) {
	for hint, want := range map[string]string{
		"audio/x-wav": "audio/x-wav", "application/ogg": "application/ogg", "": "application/octet-stream",
		"text/html": "application/octet-stream", "audio/x\rSet-Cookie: a=b": "application/octet-stream",
		"image/svg+xml": "application/octet-stream", `audio/ogg; codecs=opus`: `audio/ogg; codecs=opus`,
	} {
		if got := FormatRaw.ContentType(hint); got != want {
			t.Errorf("%q: %q", hint, got)
		}
	}
	if got := FormatOgg.ContentType("audio/x\rA: b"); got != "audio/ogg" {
		t.Errorf("ogg: %q", got)
	}
}

func TestOggHeadersThatNeverEnd(t *testing.T) {
	m := newMount("live", quietLog())
	kicked := make(chan struct{})
	f := &feeder{input: "main", kick: func() { close(kicked) }}
	m.addFeeder(f)
	b := &batch{format: FormatOgg}
	b.add(frame{data: make([]byte, 60<<10), header: true})
	for range 100 {
		m.writeBatch(f, b)
		if len(f.hdr) > oggHeadMax || len(m.hdr) > 2*oggHeadMax {
			t.Fatalf("%d bytes of headers", len(f.hdr))
		}
		select {
		case <-kicked:
			return
		case <-time.After(time.Millisecond):
		}
	}
	t.Fatal("still connected")
}

func TestRelayKeepsItsNewPriority(t *testing.T) {
	s := newSuite(t)
	var conns atomic.Int32
	far := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		conns.Add(1)
		w.Header().Set("Content-Type", "audio/mpeg")
		for range 30 {
			_, _ = w.Write(mp3Frame(1))
		}
		w.(http.Flusher).Flush()
		time.Sleep(300 * time.Millisecond)
	}))
	defer far.Close()
	st := s.station("live", Input{ID: "far", URL: far.URL, Priority: 5})
	waitFor(t, "the relay", func() bool { return conns.Load() == 1 })
	st.Inputs[0].Priority = 77
	if code := s.call("PUT", "/api/v1/radio/stations/live", st, nil); code != 200 {
		t.Fatal(code)
	}
	for end := time.Now().Add(6 * time.Second); conns.Load() < 2 && time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
	}
	_, mt, _ := s.m.lookup("live")
	waitFor(t, "the relay again, with its new priority", func() bool {
		mt.mu.Lock()
		defer mt.mu.Unlock()
		for _, f := range mt.feeders {
			if f.input == "far" {
				return f.priority == 77
			}
		}
		return false
	})
}

func TestDeleteWithAStuckRelay(t *testing.T) {
	s := newSuite(t)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	in := make(chan struct{}, 9)
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			defer c.Close() // and never answers
			in <- struct{}{}
		}
	}()
	s.station("live", Input{ID: "far", URL: "http://" + ln.Addr().String() + "/x"})
	<-in
	within(t, 2*time.Second, "deleting the station", func() {
		if code := s.call("DELETE", "/api/v1/radio/stations/live", nil, nil); code != 204 {
			t.Errorf("delete: %d", code)
		}
	})
}

func TestWhereALinkMayGo(t *testing.T) {
	for addr, want := range map[string][2]bool{ // straight, redirected
		"127.0.0.1:80": {true, false}, "[::1]:80": {true, false}, "10.0.0.1:80": {true, true}, "192.0.2.1:80": {true, true},
		"169.254.169.254:80": {false, false}, "[fe80::1%eth0]:80": {false, false}, "[::ffff:169.254.169.254]:80": {false, false},
	} {
		for i, redirected := range []bool{false, true} {
			if ok := dialGuard(redirected)("tcp", addr, nil) == nil; ok != want[i] {
				t.Errorf("%s redirected=%v: %v", addr, redirected, ok)
			}
		}
	}
}

func TestDamagedState(t *testing.T) {
	m := &Module{dir: t.TempDir(), log: quietLog()}
	p := filepath.Join(m.dir, stateFile)
	if err := m.load(); err != nil {
		t.Fatalf("a new one: %v", err)
	}
	m.st.Stations = []Station{{ID: "live", Name: "Uno"}}
	if err := m.save(); err != nil {
		t.Fatal(err)
	}
	if err := m.load(); err != nil { // the next start keeps its copy
		t.Fatal(err)
	}
	for _, bad := range []string{"", `{"stations":[{"id`, "\x00\x00\x00"} {
		_ = os.WriteFile(p, []byte(bad), 0o600)
		m.st.Stations = nil
		if err := m.load(); err != nil || len(m.st.Stations) != 1 {
			t.Fatalf("%q: %v, %d stations", bad, err, len(m.st.Stations))
		}
	}
	_ = os.WriteFile(p, nil, 0o600)
	_ = os.Remove(p + ".bak")
	if m.load() == nil {
		t.Fatal("an empty file without a copy passed for a new radio")
	}
}

func TestFailedSaveChangesNothing(t *testing.T) {
	s := newSuite(t)
	s.station("live", Input{ID: "main", Password: "password-1"})
	good := s.m.dir
	s.m.mu.Lock()
	s.m.dir = filepath.Join(good, "gone")
	s.m.mu.Unlock()
	set := defaultSettings()
	set.MaxListeners = 7
	if code := s.call("PUT", "/api/v1/radio/settings", set, nil); code < 400 {
		t.Errorf("settings: %d", code)
	}
	if code := s.call("POST", "/api/v1/radio/stations", Station{ID: "two", Name: "Dos"}, nil); code < 400 {
		t.Errorf("new station: %d", code)
	}
	if code := s.call("DELETE", "/api/v1/radio/stations/live", nil, nil); code < 400 {
		t.Errorf("delete: %d", code)
	}
	s.m.mu.Lock()
	s.m.dir = good
	st := s.m.st
	s.m.mu.Unlock()
	if len(st.Stations) != 1 || st.Stations[0].ID != "live" || st.Settings.MaxListeners != 0 {
		t.Fatalf("%+v", st)
	}
}

func quietLog() *slog.Logger { return slog.New(slog.DiscardHandler) }

func TestPlaylistOfAStationThatStarts(t *testing.T) {
	s := newSuite(t)
	st := s.station("live", Input{ID: "main", Password: "password-1"})
	addr, _ := s.addrs()
	src := startSource(t, addr, "live", "password-1", 1)
	defer src.close()
	waitFor(t, "on the air", func() bool { return s.live("live").OnAir })
	if code, h, _ := fetchPage(t, "http://"+addr+listenPath(st)+".m3u8"); code != 503 && code != 200 || (code == 503 && h.Get("Retry-After") == "") {
		t.Fatalf("starting: %d", code)
	}
}
