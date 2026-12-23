package main

import (
	"io"
	"log"
	"net/http"
	"net/http/httptest"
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
	s := &Servers{log: log.New(io.Discard, "", 0), local: map[string]*proxied{}}
	origin, err := s.Open("https://tv.example")
	if err != nil {
		t.Fatal(err)
	}
	if again, _ := s.Open("tv.example"); again == origin {
		t.Fatal("http and https of a server share a proxy")
	}
	if b := s.BaseOf(origin + "/"); b != "https://tv.example" || s.BaseOf("http://127.0.0.1:1") != "" {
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
	unreachablePage(rec, "tv.example<x>")
	body := rec.Body.String()
	if rec.Code != http.StatusBadGateway || !strings.Contains(body, "tv.example&lt;x&gt;") || !strings.Contains(body, "/?cambiar=1") || strings.Contains(body, "%!") {
		t.Fatalf("page %d: %s", rec.Code, body)
	}
}

func TestPortForIsStable(t *testing.T) {
	if portFor("http://tv.example") != portFor("http://tv.example") || portFor("http://tv.example") < firstPort || portFor("http://tv.example") >= firstPort+portSpan {
		t.Fatal("port")
	}
}
