package playout

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestHLSPick(t *testing.T) {
	const head = "#EXTM3U\n"
	for name, c := range map[string]struct{ list, want string }{
		"segments": {head + "#EXT-X-TARGETDURATION:6\n#EXTINF:6,\n1.ts\n", ""},
		"the sound alone": {head + "#EXT-X-STREAM-INF:BANDWIDTH=900000,RESOLUTION=640x360,CODECS=\"avc1.4d,mp4a.40.2\"\nv.m3u8\n" +
			"#EXT-X-STREAM-INF:BANDWIDTH=64000,CODECS=\"mp4a.40.2\"\na.m3u8\n", "a.m3u8"},
		"the best sound": {head + "#EXT-X-STREAM-INF:BANDWIDTH=48000\nlow.m3u8\n#EXT-X-STREAM-INF:BANDWIDTH=1500000\nraw.m3u8\n" +
			"#EXT-X-STREAM-INF:BANDWIDTH=192000\nhigh.m3u8\n#EXT-X-STREAM-INF:BANDWIDTH=96000\nmid.m3u8\n", "high.m3u8"},
		"the picture's sound": {head + "#EXT-X-MEDIA:TYPE=AUDIO,GROUP-ID=\"g\",NAME=\"Otra, en inglés\",URI=\"en.m3u8\"\n" +
			"#EXT-X-MEDIA:TYPE=AUDIO,GROUP-ID=\"g\",NAME=\"Español\",DEFAULT=YES,URI=\"es.m3u8\"\n" +
			"#EXT-X-STREAM-INF:BANDWIDTH=900000,RESOLUTION=640x360,AUDIO=\"g\"\nv.m3u8\n", "es.m3u8"},
		"the smallest picture": {head + "#EXT-X-STREAM-INF:BANDWIDTH=2000000,RESOLUTION=1280x720\nhd.m3u8\n" +
			"#EXT-X-STREAM-INF:BANDWIDTH=400000,RESOLUTION=320x180\nsd.m3u8\n", "sd.m3u8"},
	} {
		if got := hlsPick([]byte(c.list)); got != c.want {
			t.Errorf("%s: %q", name, got)
		}
	}
}

func TestParseHLS(t *testing.T) {
	l := parseHLS("https://radio.example/a/vivo.m3u8?t=1", []byte("\ufeff#EXTM3U\r\n#EXT-X-TARGETDURATION:4\r\n#EXT-X-MEDIA-SEQUENCE:70\r\n"+
		"#EXT-X-MAP:URI=\"head.mp4\"\r\n#EXT-X-KEY:METHOD=AES-128,URI=\"/k\",IV=0x0A\r\n#EXTINF:4.0,Uno\r\n#EXT-X-BYTERANGE:100@50\r\nx.m4s\r\n"+
		"#EXTINF:4,\r\n#EXT-X-BYTERANGE:30\r\nx.m4s\r\n#EXT-X-KEY:METHOD=NONE\r\n#EXTINF:4,\r\nhttp://otra.example/y.m4s\r\n#EXT-X-ENDLIST\r\n"))
	if len(l.parts) != 3 || !l.ended || l.target != 4*time.Second {
		t.Fatalf("%+v", l)
	}
	a, b, c := l.parts[0], l.parts[1], l.parts[2]
	if a.seq != 70 || a.address != "https://radio.example/a/x.m4s" || a.off != 50 || a.size != 100 || a.key != "https://radio.example/k" ||
		a.iv != "0x0A" || a.init != "https://radio.example/a/head.mp4" {
		t.Errorf("first %+v", a)
	}
	if b.off != 150 || b.size != 30 || b.key == "" {
		t.Errorf("second %+v", b)
	}
	if c.seq != 72 || c.address != "http://otra.example/y.m4s" || c.size != 0 || c.key != "" {
		t.Errorf("third %+v", c)
	}
	for _, bad := range []string{"#EXT-X-KEY:METHOD=SAMPLE-AES,URI=\"skd://x\"\n#EXTINF:4,\na.ts\n", "#EXTINF:4,\nfile:///c:/x.ts\n"} {
		if l := parseHLS("http://radio.example/", []byte(bad)); len(l.parts) != 0 {
			t.Errorf("%q was taken", bad)
		}
	}
}

// makeHLS cuts a tone of secs seconds into segments of a second, as a recording, and gives its folder.
func makeHLS(t *testing.T, ff string, secs int, args ...string) string {
	t.Helper()
	dir := t.TempDir()
	all := append([]string{"-hide_banner", "-loglevel", "error", "-f", "lavfi", "-i", fmt.Sprintf("sine=frequency=700:duration=%d", secs),
		"-af", "volume=4", "-ac", "2", "-ar", "48000", "-c:a", "aac", "-b:a", "96k", "-f", "hls", "-hls_time", "1", "-hls_list_size", "0"}, args...)
	cmd := exec.Command(ff, append(all, "vivo.m3u8")...)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("make hls: %v %s", err, out)
	}
	return dir
}

// decoded gives what a stream sounds like: its seconds, and how many of them are silent.
func decoded(t *testing.T, ff string, r io.Reader) (secs, quiet float64) {
	t.Helper()
	if small := os.Getenv("NODO_FFMPEG"); small != "" { // the one the installer carries
		ff = small
	}
	cmd := relayCommand(context.Background(), ff, r)
	raw, err := cmd.Output()
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	const block = Rate / 50 * Channels * 4
	for i := 0; i+block <= len(raw); i += block {
		top := 0.0
		for j := i; j < i+block; j += 4 {
			top = max(top, math.Abs(float64(math.Float32frombits(binary.LittleEndian.Uint32(raw[j:])))))
		}
		secs += 0.02
		if top < 0.05 {
			quiet += 0.02
		}
	}
	return secs, quiet
}

func TestHLSRecordings(t *testing.T) {
	ff := ffmpegOr(t)
	keyDir := t.TempDir()
	key := filepath.Join(keyDir, "k.bin")
	_ = os.WriteFile(key, []byte("0123456789abcdef"), 0o600)
	info := filepath.Join(keyDir, "info")
	_ = os.WriteFile(info, []byte("k.bin\n"+key+"\n"), 0o600)
	for name, args := range map[string][]string{
		"mpeg-ts":   nil,
		"encrypted": {"-hls_key_info_file", info},
		"mp4":       {"-hls_segment_type", "fmp4"},
		"one file":  {"-hls_flags", "single_file"},
		"mp4 file":  {"-hls_segment_type", "fmp4", "-hls_flags", "single_file"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			dir := makeHLS(t, ff, 6, args...)
			_ = os.WriteFile(filepath.Join(dir, "k.bin"), []byte("0123456789abcdef"), 0o600)
			_ = os.WriteFile(filepath.Join(dir, "todo.m3u8"), []byte("#EXTM3U\n#EXT-X-STREAM-INF:BANDWIDTH=96000,CODECS=\"mp4a.40.2\"\nvivo.m3u8\n"), 0o600)
			srv := httptest.NewServer(http.FileServer(http.Dir(dir)))
			defer srv.Close()
			r := &relayReader{ctx: context.Background(), address: srv.URL + "/todo.m3u8"}
			defer r.Close()
			if secs, quiet := decoded(t, ff, r); secs < 5.7 || secs > 6.3 || quiet > 0.2 {
				t.Errorf("%.2f s, %.2f of them silent (%v)", secs, quiet, r.err)
			}
		})
	}
}

func TestHLSFiniteFile(t *testing.T) {
	asked := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked++
		http.ServeContent(w, r, "audio.mp3", time.Time{}, bytes.NewReader([]byte("un audio")))
	}))
	defer srv.Close()
	r := &relayReader{ctx: context.Background(), address: srv.URL + "/audio.mp3"}
	if raw, _ := io.ReadAll(r); string(raw) != "un audio" || asked != 1 {
		t.Fatalf("%q, asked %d times", raw, asked)
	}
}

// TestHLSLive plays a broadcast whose playlist shows only its last segments, and then dies.
func TestHLSLive(t *testing.T) {
	ff := ffmpegOr(t)
	dir := makeHLS(t, ff, 30)
	list := parseHLS("http://radio.example/", mustRead(t, filepath.Join(dir, "vivo.m3u8")))
	start := time.Now().Add(-6 * time.Second) // it has been going on for a while
	files := http.FileServer(http.Dir(dir))
	dead := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-dead:
			http.Error(w, "gone", http.StatusNotFound)
			return
		default:
		}
		if r.URL.Path != "/vivo.m3u8" {
			files.ServeHTTP(w, r)
			return
		}
		to := min(int(time.Since(start).Seconds()), len(list.parts))
		from := max(0, to-5)
		w.Header().Set("Content-Type", "text/plain") // as some servers do
		fmt.Fprintf(w, "#EXTM3U\n#EXT-X-VERSION:3\n#EXT-X-TARGETDURATION:1\n#EXT-X-MEDIA-SEQUENCE:%d\n", from)
		for _, p := range list.parts[from:to] {
			fmt.Fprintf(w, "#EXTINF:1.0,\n%s\n", strings.TrimPrefix(p.address, "http://radio.example/"))
		}
	}))
	defer srv.Close()
	p, src := newPlaying(t, ff, t.TempDir())
	readFor(t, src, 300*time.Millisecond, nil)
	if err := p.Relay(srv.URL+"/vivo.m3u8", 5, true); err != nil {
		t.Fatal(err)
	}
	readFor(t, src, 2500*time.Millisecond, nil)
	loud, all := 0, 0
	readFor(t, src, 10*time.Second, func(b []float32) {
		for i := 0; i < len(b); i += 960 {
			all++
			top := float32(0)
			for _, v := range b[i:min(i+960, len(b))] {
				top = max(top, v, -v)
			}
			if top > 0.1 {
				loud++
			}
		}
	})
	if st := p.Status(); st.Now == nil || !strings.HasPrefix(st.Now.Track.Path, relayPath) || loud < all*95/100 {
		t.Fatalf("%d of %d with sound; now %+v %q", loud, all, st.Now, st.Error)
	}
	if _, err := p.Add(filepath.Join(filepath.Dir(p.statePath), "music", "largo.mp3"), 0); err != nil {
		t.Fatal(err)
	}
	close(dead)
	readFor(t, src, 15*time.Second, nil)
	if st := p.Status(); st.Now == nil || strings.HasPrefix(st.Now.Track.Path, relayPath) {
		t.Fatalf("after it died: %+v", st.Now)
	}
}

func mustRead(t *testing.T, path string) []byte {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}
