package media

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"nodo/agent/internal/addr"
)

// hlsServer serves a short real HLS stream and refuses agents that look like FFmpeg, as many CDNs do.
func hlsServer(t *testing.T) (url string, agents func() []string) {
	t.Helper()
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg not installed")
	}
	dir := t.TempDir()
	cmd := exec.Command(ffmpeg, "-hide_banner", "-loglevel", "error", "-y", "-f", "lavfi", "-i", "testsrc=size=160x120:rate=25",
		"-f", "lavfi", "-i", "sine=frequency=440", "-t", "4", "-c:v", "libx264", "-preset", "ultrafast", "-g", "25", "-c:a", "aac",
		"-f", "hls", "-hls_time", "2", "-hls_list_size", "0", "-hls_playlist_type", "vod", filepath.Join(dir, "index.m3u8"))
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	var mu sync.Mutex
	var seen []string
	files := http.FileServer(http.Dir(dir))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ua := r.Header.Get("User-Agent")
		mu.Lock()
		seen = append(seen, ua)
		mu.Unlock()
		if strings.HasPrefix(ua, "Lavf") {
			http.Error(w, "no bots", http.StatusForbidden)
			return
		}
		files.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	return srv.URL + "/index.m3u8", func() []string {
		mu.Lock()
		defer mu.Unlock()
		return append([]string(nil), seen...)
	}
}

func readHLS(t *testing.T, raw string) (int, error) {
	t.Helper()
	a, err := addr.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	in, err := NewInput(a, Config{})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	total := 0
	err = in.Run(ctx, func(b []byte) { total += len(b) })
	return total, err
}

func TestHLSInputPassesAsABrowserByDefault(t *testing.T) {
	url, agents := hlsServer(t)
	total, err := readHLS(t, url)
	if total < 50_000 {
		t.Fatalf("only %d bytes (%v)", total, err)
	}
	for _, ua := range agents() {
		if !strings.HasPrefix(ua, "Mozilla/5.0") {
			t.Fatalf("playlist or segment requested as %q", ua)
		}
	}
}

func TestHLSInputHonoursTheUAOption(t *testing.T) {
	url, agents := hlsServer(t)
	if total, err := readHLS(t, url+"#ua=MyPlayer/1.0"); total < 50_000 {
		t.Fatalf("only %d bytes (%v)", total, err)
	}
	for _, ua := range agents() {
		if ua != "MyPlayer/1.0" {
			t.Fatalf("requested as %q", ua)
		}
	}
}

func TestHTTPInputArgsFailFastAndReconnect(t *testing.T) {
	got := strings.Join(ffmpegInputArgs("https://h/x/index.m3u8"), " ")
	for _, want := range []string{"-rw_timeout 15000000", "-reconnect 1", "-reconnect_streamed 1"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in %s", want, got)
		}
	}
	for _, u := range []string{"rtsp://h/x", "srt://h:1", "file:///x.ts"} {
		if strings.Contains(strings.Join(ffmpegInputArgs(u), " "), "-rw_timeout") {
			t.Errorf("%s must not get HTTP options", u)
		}
	}
}

func TestUserAgentPrecedenceAndValidation(t *testing.T) {
	mk := func(raw string, cfg Config) string {
		a, err := addr.Parse(raw)
		if err != nil {
			t.Fatal(err)
		}
		in, err := NewInput(a, cfg)
		if err != nil {
			t.Fatal(err)
		}
		return ffmpegOf(t, in).userAgent
	}
	if got := mk("https://h/x.m3u8", Config{}); got != "" {
		t.Fatalf("default is applied at run time, got %q", got)
	}
	if got := mk("https://h/x.m3u8", Config{UserAgent: "Nodo/1"}); got != "Nodo/1" {
		t.Fatalf("global agent: %q", got)
	}
	if got := mk("https://h/x.m3u8#ua=Mine", Config{UserAgent: "Nodo/1"}); got != "Mine" {
		t.Fatalf("#ua must win: %q", got)
	}
	if ValidateUserAgent("Nodo/1\r\nX-Evil: 1") == nil || ValidateUserAgent(strings.Repeat("a", 201)) == nil || ValidateUserAgent("Nodo/1 (+headend)") != nil {
		t.Fatal("validation")
	}
}

// ffmpegOf returns the FFmpeg input behind an HLS input: the agent's reader keeps one to fall back to.
func ffmpegOf(t *testing.T, in Input) *ffmpegInput {
	t.Helper()
	switch v := in.(type) {
	case *ffmpegInput:
		return v
	case *nativeHLSInput:
		return v.ff
	}
	t.Fatalf("%T is not an HLS input", in)
	return nil
}
