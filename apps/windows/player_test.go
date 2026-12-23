package main

import (
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestReadProbe(t *testing.T) {
	lines := []string{
		"Input #0, mpegts, from 'http://10.0.0.1:8080/nodo/v1/live/x/7.ts':",
		"  Duration: N/A, start: 1.400000, bitrate: N/A",
		"  Program 1",
		"  Stream #0:0[0x100]: Video: mpeg2video (Main) ([2][0][0][0] / 0x0002), yuv420p(tv, top first), 720x480",
		"  Stream #0:1[0x101](spa): Audio: ac3 ([129][0][0][0] / 0x0081), 48000 Hz, 5.1(side), fltp, 384 kb/s",
		"  Stream #0:2[0x102](eng): Audio: mp2 ([3][0][0][0] / 0x0003), 48000 Hz, stereo, fltp, 192 kb/s",
	}
	if _, done := readProbe(lines); done {
		t.Fatal("done before the stream mapping")
	}
	pr, done := readProbe(append(lines, "Stream mapping:"))
	if !done || pr.video != "mpeg2video" || !slices.Equal(pr.audios, []string{"spa", "eng"}) {
		t.Fatalf("probe: %+v %v", pr, done)
	}
}

func TestNeedsEncode(t *testing.T) {
	for _, c := range []struct {
		video string
		hevc  bool
		want  bool
	}{{"h264", false, false}, {"mpeg2video", false, true}, {"hevc", false, true}, {"hevc", true, false}, {"", false, false}} {
		if got := needsEncode(c.video, c.hevc); got != c.want {
			t.Errorf("needsEncode(%q, %v) = %v", c.video, c.hevc, got)
		}
	}
}

func TestFFmpegArgs(t *testing.T) {
	a := strings.Join(ffmpegArgs("http://10.0.0.1:8080/nodo/v1/live/tk/7.ts", `C:\canal\1`, "spa", false), " ")
	for _, want := range []string{"-reconnect 1", "-map 0:v:0?", "-map 0:a:m:language:spa?", "-c:v copy", "-c:a aac", "-ac 2",
		"-protocol_whitelist http,https,tcp,tls,crypto", "temp_file"} {
		if !strings.Contains(a, want) {
			t.Errorf("args lack %q: %s", want, a)
		}
	}
	b := strings.Join(ffmpegArgs("http://10.0.0.1:8080/nodo/v1/live/tk/7.m3u8", `C:\canal\1`, "", true), " ")
	if strings.Contains(b, "-reconnect") || !strings.Contains(b, "-map 0:a:0?") || !strings.Contains(b, "-c:v h264_mf") || !strings.Contains(b, "yadif") {
		t.Errorf("hls + encode: %s", b)
	}
}

func TestChannelKeyIgnoresTheTicket(t *testing.T) {
	a := channelKey("http://10.0.0.1:8080/nodo/v1/live/ticket-a/7.ts")
	if b := channelKey("http://10.0.0.1:8080/nodo/v1/live/ticket-b/7.ts"); a != b || a == channelKey("http://10.0.0.1:8080/nodo/v1/live/ticket-a/8.ts") {
		t.Fatalf("keys: %q %q", a, b)
	}
}

func TestNormalizeBase(t *testing.T) {
	for in, want := range map[string]string{"10.0.0.1:8080": "http://10.0.0.1:8080", "https://tv.example/": "https://tv.example", " tv.example ": "http://tv.example"} {
		u, err := normalizeBase(in)
		if err != nil || u.String() != want {
			t.Errorf("normalizeBase(%q) = %v, %v", in, u, err)
		}
	}
	for _, bad := range []string{"", "file:///c:/x", "http://tv.example/path", "http://user@tv.example", "ftp://tv.example"} {
		if _, err := normalizeBase(bad); err == nil {
			t.Errorf("normalizeBase(%q) accepted", bad)
		}
	}
}

func TestUpstreamOnlyTheAppsProxies(t *testing.T) {
	s := &Servers{log: log.New(io.Discard, "", 0), port: 47390, local: map[string]*proxied{}}
	origin, err := s.Open("https://tv.example")
	if err != nil {
		t.Fatal(err)
	}
	if again, _ := s.Open("tv.example"); again == origin {
		t.Fatal("http and https of a server share a proxy")
	}
	if !strings.HasPrefix(origin, "http://s") || !strings.HasSuffix(origin, ".localhost:47390") {
		t.Fatalf("origin %s", origin)
	}
	if b := s.BaseOf(origin + "/"); b != "https://tv.example" || s.BaseOf("http://127.0.0.1:1") != "" || s.BaseOf(strings.Replace(origin, ":47390", ":47391", 1)) != "" {
		t.Fatalf("base of %s: %q", origin, b)
	}
	got, ok := s.Upstream(origin + "/nodo/v1/live/tk/7.ts?x=1")
	if !ok || got != "https://tv.example/nodo/v1/live/tk/7.ts?x=1" {
		t.Fatalf("upstream: %q %v", got, ok)
	}
	for _, bad := range []string{"http://10.0.0.9/7.ts", "file:///c:/windows/win.ini", "http://127.0.0.1:1/7.ts"} {
		if _, ok := s.Upstream(bad); ok {
			t.Errorf("upstream accepted %q", bad)
		}
	}
	p := &Player{upstream: s.Upstream}
	in, err := p.pickInput([]Delivery{{Type: "hls", URL: origin + "/a.m3u8"}, {Type: "http-ts", URL: origin + "/a.ts"}})
	if err != nil || !strings.HasSuffix(in, "/a.ts") {
		t.Fatalf("pick: %q %v", in, err)
	}
	if _, err := p.pickInput([]Delivery{{Type: "hls", URL: "http://elsewhere.example/a.m3u8"}}); err == nil {
		t.Fatal("picked another site's address")
	}
}

func TestUnreachablePage(t *testing.T) {
	rec := httptest.NewRecorder()
	unreachablePage(rec, "tv.example<x>", "http://nodo.localhost:47390")
	body := rec.Body.String()
	if rec.Code != http.StatusBadGateway || !strings.Contains(body, "tv.example&lt;x&gt;") || !strings.Contains(body, "http://nodo.localhost:47390/?cambiar=1") || strings.Contains(body, "%!") {
		t.Fatalf("page %d: %s", rec.Code, body)
	}
}

func TestHostForIsStable(t *testing.T) {
	a := hostFor("http://tv.example")
	if a != hostFor("http://TV.example") || a == hostFor("https://tv.example") || !strings.HasSuffix(a, ".localhost") || len(a) != len("s00000000.localhost") {
		t.Fatalf("host %q", a)
	}
}

func TestTheAppServesItsOwnNodoTV(t *testing.T) {
	get := func(path string) (*httptest.ResponseRecorder, bool) {
		rec := httptest.NewRecorder()
		return rec, serveTV(rec, httptest.NewRequest(http.MethodGet, path, nil))
	}
	rec, ok := get("/tv/?app=windows")
	if !ok || !strings.Contains(rec.Body.String(), "<video") || !strings.HasPrefix(rec.Header().Get("Content-Type"), "text/html") {
		t.Fatalf("index: %v %d", ok, rec.Code)
	}
	// No ?v= on the scripts: Nodo TV then never reloads to the server's own copy.
	if strings.Contains(rec.Body.String(), "tv.js?v=") {
		t.Fatal("versioned page")
	}
	if rec, ok := get("/tv/tv.js"); !ok || !strings.HasPrefix(rec.Header().Get("Content-Type"), "text/javascript") {
		t.Fatal("tv.js")
	}
	for _, other := range []string{"/tv/xc/seg?t=1", "/tv/missing.js", "/nodo/v1/canales", "/tv/../main.go"} {
		if _, ok := get(other); ok {
			t.Errorf("%s answered by the app", other)
		}
	}
	post := httptest.NewRecorder()
	if serveTV(post, httptest.NewRequest(http.MethodPost, "/tv/", nil)) {
		t.Error("POST answered by the app")
	}
}

func TestSavedServers(t *testing.T) {
	s := &Saved{path: filepath.Join(t.TempDir(), "servidores.json")}
	if got := s.Load(); len(got.List) != 0 || got.Current != "" {
		t.Fatalf("empty: %+v", got)
	}
	if err := s.Store([]string{"http://10.0.0.1", "http://tv.example"}, "http://10.0.0.1"); err != nil {
		t.Fatal(err)
	}
	if got := s.Load(); !slices.Equal(got.List, []string{"http://10.0.0.1", "http://tv.example"}) || got.Current != "http://10.0.0.1" {
		t.Fatalf("loaded %+v", got)
	}
}

func TestLocalRefusesOtherNames(t *testing.T) {
	lg := log.New(io.Discard, "", 0)
	lns, port, err := listenLocal(t.TempDir(), lg)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		for _, ln := range lns {
			ln.Close()
		}
	}()
	s := &Servers{log: lg, port: port, local: map[string]*proxied{}}
	serveLocal(lns, s, lg)
	ask := func(host, path string) int {
		req, _ := http.NewRequest(http.MethodGet, fmt.Sprintf("http://127.0.0.1:%d%s", port, path), nil)
		req.Host = fmt.Sprintf("%s:%d", host, port)
		res, err := fresh().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		return res.StatusCode
	}
	if c := ask("nodo.localhost", "/"); c != http.StatusOK {
		t.Errorf("launcher: %d", c)
	}
	if c := ask("evil.example", "/"); c != http.StatusMisdirectedRequest {
		t.Errorf("another name: %d", c)
	}
	origin, _ := s.Open("http://10.0.0.1:1")
	if c := ask(strings.TrimSuffix(strings.TrimPrefix(origin, "http://"), fmt.Sprintf(":%d", port)), "/tv/"); c != http.StatusOK {
		t.Errorf("server's Nodo TV: %d", c)
	}
}

func TestOtherServerIsReadableFromTheLauncherOnly(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = io.WriteString(w, `{"user_info":{}}`) }))
	defer up.Close()
	lg := log.New(io.Discard, "", 0)
	lns, port, err := listenLocal(t.TempDir(), lg)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		for _, ln := range lns {
			ln.Close()
		}
	}()
	s := &Servers{log: lg, port: port, local: map[string]*proxied{}}
	if s.player, err = NewPlayer("ffmpeg", t.TempDir(), lg, s.Upstream); err != nil {
		t.Fatal(err)
	}
	serveLocal(lns, s, lg)
	origin, _ := s.Open(up.URL)
	ask := func(from string) string {
		req, _ := http.NewRequest(http.MethodGet, fmt.Sprintf("http://127.0.0.1:%d/player_api.php", port), nil)
		req.Host = strings.TrimPrefix(origin, "http://")
		req.Header.Set("Origin", from)
		res, err := fresh().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		return res.Header.Get("Access-Control-Allow-Origin")
	}
	if got := ask(s.launcher()); got != s.launcher() {
		t.Errorf("launcher: %q", got)
	}
	if got := ask("http://evil.example"); got != "" {
		t.Errorf("another page: %q", got)
	}
	// The launcher's name also serves the app's Nodo TV, for «Otro servidor».
	req, _ := http.NewRequest(http.MethodGet, fmt.Sprintf("http://127.0.0.1:%d/tv/index.html?direct=1", port), nil)
	req.Host = fmt.Sprintf("nodo.localhost:%d", port)
	res, err := fresh().Do(req)
	if err != nil || res.StatusCode != http.StatusOK || !strings.HasPrefix(res.Header.Get("Content-Type"), "text/html") {
		t.Fatalf("launcher's Nodo TV: %v %v", res, err)
	}
	res.Body.Close()
	// And its player: a closed channel answers 410 there, not the launcher's 404.
	req, _ = http.NewRequest(http.MethodGet, fmt.Sprintf("http://127.0.0.1:%d/play/1/index.m3u8", port), nil)
	req.Host = fmt.Sprintf("nodo.localhost:%d", port)
	if res, err = fresh().Do(req); err != nil || res.StatusCode != http.StatusGone {
		t.Fatalf("launcher's player: %v %v", res, err)
	}
	res.Body.Close()
}

// fresh keeps no connection: the tests open the app's port one after another, and a kept connection would reach the
// server of the test before.
func fresh() *http.Client { return &http.Client{Transport: &http.Transport{DisableKeepAlives: true}} }
