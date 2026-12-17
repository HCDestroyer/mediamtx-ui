package media

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"nodo/agent/internal/addr"
	"nodo/agent/internal/media/hls"
	"nodo/agent/internal/ts"
)

func newInput(t *testing.T, raw string) Input {
	t.Helper()
	a, err := addr.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	in, err := NewInput(a, Config{})
	if err != nil {
		t.Fatal(err)
	}
	return in
}

// segmentsOf downloads the segments of a VOD playlist as a browser would, cleaned to whole packets.
func segmentsOf(t *testing.T, raw string) []byte {
	t.Helper()
	get := func(u string) []byte {
		req, _ := http.NewRequest(http.MethodGet, u, nil)
		req.Header.Set("User-Agent", defaultHTTPUserAgent)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return b
	}
	base, _ := url.Parse(raw)
	pl, err := hls.ParseMedia(string(get(raw)), base)
	if err != nil {
		t.Fatal(err)
	}
	var out []byte
	for _, s := range pl.Segments {
		var a Aligner
		a.Write(get(s.URI), func(b []byte) { out = append(out, b...) })
	}
	return out
}

func pids(b []byte) map[uint16]int {
	m := map[uint16]int{}
	for i := 0; i+ts.PacketSize <= len(b); i += ts.PacketSize {
		m[ts.PID(b[i:])]++
	}
	return m
}

// The native reader hands the segments on byte for byte, and carries the same programs FFmpeg finds.
func TestNativeHLSMatchesSegmentsAndFFmpeg(t *testing.T) {
	raw, agents := hlsServer(t)
	want := segmentsOf(t, raw)
	in := newInput(t, raw+"#native=1")
	if _, ok := in.(*nativeHLSInput); !ok {
		t.Fatalf("%T", in)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	var got []byte
	start := time.Now()
	err := in.Run(ctx, func(b []byte) {
		if len(b)%ts.PacketSize != 0 || b[0] != ts.SyncByte {
			t.Errorf("chunk of %d bytes", len(b))
		}
		got = append(got, b...)
	})
	if hls.KindOf(err) != hls.KindEnded {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("native output %d bytes, segments %d bytes, different", len(got), len(want))
	}
	// Paced: 4 s of video take about 4 s, not an instant burst.
	if el := time.Since(start); el < 3*time.Second {
		t.Fatalf("4 s of video sent in %v", el)
	}
	for _, ua := range agents() {
		if !strings.HasPrefix(ua, "Mozilla/5.0") {
			t.Fatalf("requested as %q", ua)
		}
	}
	st := in.(HLSReporter).HLSStats()
	if st == nil || st.Engine != "native" || st.Segments == 0 {
		t.Fatalf("%+v", st)
	}

	// FFmpeg on the same playlist: the same elementary-stream PIDs.
	ff := newInput(t, raw)
	var viaFF []byte
	ctx2, cancel2 := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel2()
	_ = ff.Run(ctx2, func(b []byte) { viaFF = append(viaFF, b...) })
	es := func(m map[uint16]int) map[uint16]bool {
		out := map[uint16]bool{}
		for pid, n := range m {
			if pid >= 0x100 && pid < 0x1000 && n > 10 {
				out[pid] = true
			}
		}
		return out
	}
	a, b := es(pids(got)), es(pids(viaFF))
	if len(a) == 0 || len(a) != len(b) {
		t.Fatalf("native PIDs %v, FFmpeg PIDs %v", a, b)
	}
	for pid := range a {
		if !b[pid] {
			t.Fatalf("native PIDs %v, FFmpeg PIDs %v", a, b)
		}
	}
}

// A playlist the reader cannot handle goes to FFmpeg once and stays there; strict refuses instead.
func TestNativeHLSFallsBackToFFmpeg(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("#EXTM3U\n#EXT-X-TARGETDURATION:4\n#EXT-X-MAP:URI=\"init.mp4\"\n#EXTINF:4,\na.m4s\n"))
	}))
	t.Cleanup(srv.Close)
	in := newInput(t, srv.URL+"/x.m3u8#native=1").(*nativeHLSInput)
	in.ff.bin = "/bin/false" // stands for FFmpeg: fails at once
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	err := in.Run(ctx, func([]byte) {})
	if err == nil || !strings.Contains(err.Error(), "ffmpeg stopped") {
		t.Fatalf("FFmpeg was not used: %v", err)
	}
	st := in.HLSStats()
	if st.Engine != "ffmpeg-fallback" || !strings.Contains(st.Notice, "MP4") {
		t.Fatalf("%+v", st)
	}
	// Sticky: the next run goes straight to FFmpeg.
	if err := in.Run(ctx, func([]byte) {}); err == nil || !strings.Contains(err.Error(), "ffmpeg stopped") {
		t.Fatal(err)
	}

	strict := newInput(t, srv.URL+"/x.m3u8#native=strict").(*nativeHLSInput)
	strict.ff.bin = "/bin/false"
	if err := strict.Run(ctx, func([]byte) {}); !errors.Is(err, hls.ErrUnsupported) {
		t.Fatal(err)
	}
	if st := strict.HLSStats(); st.Engine != "native" {
		t.Fatalf("%+v", st)
	}
}

// A rendition with its audio in a separate playlist cannot be read alone: FFmpeg reads the master.
func TestNativeHLSSeparateAudioFallsBack(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("#EXTM3U\n#EXT-X-MEDIA:TYPE=AUDIO,GROUP-ID=\"a\",URI=\"audio.m3u8\"\n" +
			"#EXT-X-STREAM-INF:BANDWIDTH=1000,AUDIO=\"a\"\nvideo.m3u8\n"))
	}))
	t.Cleanup(srv.Close)
	in := newInput(t, srv.URL+"/master.m3u8#native=1").(*nativeHLSInput)
	in.ff.bin = "/bin/false"
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = in.Run(ctx, func([]byte) {})
	if st := in.HLSStats(); st.Engine != "ffmpeg-fallback" || !strings.Contains(st.Notice, "audio") {
		t.Fatalf("%+v", st)
	}
}

func TestNativeOptionValidation(t *testing.T) {
	a, _ := addr.Parse("https://h/x.m3u8#native=yes")
	if _, err := NewInput(a, Config{}); err == nil || !strings.Contains(err.Error(), "native") {
		t.Fatal(err)
	}
	// The agent's reader by default; #native=0 keeps FFmpeg.
	if in := newInput(t, "https://h/x.m3u8#native=0"); func() bool { _, ok := in.(*ffmpegInput); return !ok }() {
		t.Fatalf("native=0: %T", in)
	}
	for _, raw := range []string{"https://h/x.m3u8", "https://h/x.m3u8#native=1"} {
		if in, ok := newInput(t, raw).(*nativeHLSInput); !ok || in.strict {
			t.Fatalf("%s: %T", raw, in)
		}
	}
	// Options of the FFmpeg path still reach the native reader.
	in := newInput(t, "https://h/x.m3u8#native=1&ua=Mine&variant=720&referer=https://r.example/").(*nativeHLSInput)
	if in.ff.userAgent != "Mine" || in.ff.variant != "720" || in.ff.opts.referer != "https://r.example/" || in.ff.url != "https://h/x.m3u8" {
		t.Fatalf("%+v", in.ff)
	}
}

func TestAuthBackoff(t *testing.T) {
	// Added to the runtime's own 2 s: 2, 4, 8, 16, 30, 30 s between attempts.
	want := []time.Duration{0, 0, 2 * time.Second, 6 * time.Second, 14 * time.Second, 28 * time.Second, 28 * time.Second}
	for n, w := range want {
		if got := authBackoff(n); got != w {
			t.Fatalf("authBackoff(%d) = %v, want %v", n, got, w)
		}
	}
}

// Access denied in a row makes the input wait longer before each attempt; any other outcome resets it.
func TestNativeHLSAuthStreak(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "no", http.StatusForbidden)
	}))
	t.Cleanup(srv.Close)
	in := newInput(t, srv.URL+"/x.m3u8?token=SECRET123#native=1").(*nativeHLSInput)
	ctx := context.Background()
	err := in.Run(ctx, func([]byte) {})
	if hls.KindOf(err) != hls.KindAuth || strings.Contains(err.Error(), "SECRET123") {
		t.Fatal(err)
	}
	if in.authRun != 1 {
		t.Fatal(in.authRun)
	}
	// The second attempt waits (2 s) first; a cancelled context ends the wait at once.
	in.authRun = 2
	cctx, cancel := context.WithTimeout(ctx, 100*time.Millisecond)
	defer cancel()
	start := time.Now()
	if err := in.Run(cctx, func([]byte) {}); err != nil || time.Since(start) > time.Second {
		t.Fatalf("%v after %v", err, time.Since(start))
	}
	in.after(&hls.Error{Kind: hls.KindStalled})
	if in.authRun != 0 {
		t.Fatal(in.authRun)
	}
}
