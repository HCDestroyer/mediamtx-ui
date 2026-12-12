package media

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"nodo/agent/internal/addr"
)

const testMaster = `#EXTM3U
#EXT-X-STREAM-INF:BANDWIDTH=1600000,RESOLUTION=960x540
mid.m3u8
#EXT-X-STREAM-INF:BANDWIDTH=800000,RESOLUTION=640x360
low.m3u8
#EXT-X-STREAM-INF:BANDWIDTH=4000000,RESOLUTION=1920x1080
sub/../high.m3u8
`

func TestParseMasterAndChooseVariant(t *testing.T) {
	base, _ := url.Parse("https://cdn.example/live/master.m3u8?x=1")
	vs, ok := parseMaster(testMaster, base)
	if !ok || len(vs) != 3 {
		t.Fatalf("%v %+v", ok, vs)
	}
	if vs[2].uri != "https://cdn.example/live/high.m3u8" {
		t.Fatalf("relative URLs resolve against the master: %q", vs[2].uri)
	}
	want := map[string]int{"best": 4000000, "worst": 800000, "720": 1600000, "<=720": 1600000, "1080": 4000000, "200": 800000}
	for policy, bw := range want {
		if got := chooseVariant(vs, policy); got == nil || got.bandwidth != bw {
			t.Errorf("%s: %+v, want bandwidth %d", policy, got, bw)
		}
	}
	if _, ok := parseMaster("#EXTM3U\n#EXTINF:2,\nseg0.ts\n", base); ok {
		t.Fatal("a media playlist is not a master")
	}
	if _, ok := parseMaster("<html>", base); ok {
		t.Fatal("not a playlist")
	}
}

func TestVariantWithSeparateAudioKeepsTheMaster(t *testing.T) {
	master := `#EXTM3U
#EXT-X-MEDIA:TYPE=AUDIO,GROUP-ID="aud",NAME="es",URI="audio.m3u8"
#EXT-X-STREAM-INF:BANDWIDTH=1000000,RESOLUTION=640x360,AUDIO="aud"
v.m3u8
`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(master)) }))
	defer srv.Close()
	if got := resolveVariant(t.Context(), srv.URL+"/m.m3u8", "best", "", httpOpts{}); got != "" {
		t.Fatalf("a rendition with its audio in another playlist must keep the master, got %q", got)
	}
}

func TestHTTPOptionsAreValidated(t *testing.T) {
	good := []string{
		"https://h/x.m3u8#referer=https://r.example/",
		"https://h/x.m3u8#cookies=a%3Db; c%3Dd",
		"https://h/x.m3u8#headers=X-Token: abc|Origin: https://o.example",
		"https://h/x.m3u8#variant=<=720",
	}
	for _, raw := range good {
		a, _ := addr.Parse(raw)
		if _, err := NewInput(a, Config{}); err != nil {
			t.Errorf("%s: %v", raw, err)
		}
	}
	bad := map[string]string{
		"https://h/x.m3u8#headers=X: a%0D%0AEvil: 1":            "control",
		"https://h/x.m3u8#referer=a%0Ab":                        "control",
		"https://h/x.m3u8#cookies=a%00b":                        "control",
		"https://h/x.m3u8#headers=no colon here":                "Name: value",
		"https://h/x.m3u8#headers=Host: other":                  "cannot set",
		"https://h/x.m3u8#headers=Bad Name: v":                  "Name: value",
		"https://h/x.m3u8#referer=" + strings.Repeat("a", 3000): "longer",
		"https://h/x.m3u8#variant=huge":                         "variant",
		"https://h/x.m3u8#variant=0":                            "variant",
		"https://h/x.m3u8#referer=%zz":                          "percent",
	}
	for raw, want := range bad {
		a, err := addr.Parse(raw)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := NewInput(a, Config{}); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: want an error mentioning %q, got %v", raw, want, err)
		} else if strings.Contains(err.Error(), "Evil") {
			t.Errorf("the error repeats the value: %v", err)
		}
	}
}

func TestRequestHeadersAreRedacted(t *testing.T) {
	cases := map[string]string{
		"https://h/x.m3u8#headers=X-Token: abc123|Origin: https://o#variant=best": "https://h/x.m3u8#headers=***#variant=best",
		"https://h/x.m3u8#cookies=sid=abc; theme=dark&ua=Mine":                    "https://h/x.m3u8#cookies=***&ua=Mine",
		"https://h/x.m3u8#referer=https://r.example/path?tok=1":                   "https://h/x.m3u8#referer=***",
		"ffmpeg stopped reading https://h/x.m3u8#cookies=a=b: exit status 8":      "ffmpeg stopped reading https://h/x.m3u8#cookies=***",
	}
	for in, want := range cases {
		if got := Redact(in); got != want {
			t.Errorf("Redact(%q) = %q, want %q", in, got, want)
		}
	}
}

// hlsFixture serves a real stream as a master playlist with three renditions and records every request.
type hlsFixture struct {
	URL      string
	mu       sync.Mutex
	paths    []string
	requests []*http.Request
	// masterFails makes the first n requests for the master playlist fail.
	masterFails int
	// need, when set, must be satisfied by every request or the answer is 403.
	need func(*http.Request) bool
}

func newHLSFixture(t *testing.T) *hlsFixture {
	t.Helper()
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg not installed")
	}
	dir := t.TempDir()
	out, err := exec.Command(ffmpeg, "-hide_banner", "-loglevel", "error", "-y", "-f", "lavfi", "-i", "testsrc=size=160x120:rate=25",
		"-f", "lavfi", "-i", "sine=frequency=440", "-t", "4", "-c:v", "libx264", "-preset", "ultrafast", "-g", "25", "-c:a", "aac",
		"-f", "hls", "-hls_time", "2", "-hls_list_size", "0", "-hls_playlist_type", "vod", filepath.Join(dir, "index.m3u8")).CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	media, _ := os.ReadFile(filepath.Join(dir, "index.m3u8"))
	f := &hlsFixture{}
	files := http.FileServer(http.Dir(dir))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.paths = append(f.paths, r.URL.Path)
		f.requests = append(f.requests, r.Clone(r.Context()))
		fail := false
		if r.URL.Path == "/master.m3u8" && f.masterFails > 0 {
			f.masterFails--
			fail = true
		}
		need := f.need
		f.mu.Unlock()
		if fail {
			http.Error(w, "boom", http.StatusInternalServerError)
			return
		}
		if need != nil && !need(r) {
			http.Error(w, "missing headers", http.StatusForbidden)
			return
		}
		switch r.URL.Path {
		case "/master.m3u8":
			_, _ = w.Write([]byte(strings.ReplaceAll(testMaster, "sub/../", "")))
		case "/low.m3u8", "/mid.m3u8", "/high.m3u8":
			_, _ = w.Write(media)
		default:
			files.ServeHTTP(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	f.URL = srv.URL + "/master.m3u8"
	return f
}

// configure sets the failure behaviour under the lock the handler uses.
func (f *hlsFixture) configure(masterFails int, need func(*http.Request) bool) {
	f.mu.Lock()
	f.masterFails, f.need = masterFails, need
	f.mu.Unlock()
}

func (f *hlsFixture) asked(name string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, p := range f.paths {
		if p == "/"+name {
			return true
		}
	}
	return false
}

func TestVariantOptionPicksTheRendition(t *testing.T) {
	for policy, wantFile := range map[string]string{"best": "high.m3u8", "worst": "low.m3u8", "720": "mid.m3u8", "<=360": "low.m3u8"} {
		f := newHLSFixture(t)
		total, err := readHLS(t, f.URL+"#variant="+policy)
		if total < 50_000 {
			t.Fatalf("%s: only %d bytes (%v)", policy, total, err)
		}
		for _, other := range []string{"low.m3u8", "mid.m3u8", "high.m3u8"} {
			if got := f.asked(other); got != (other == wantFile) {
				t.Errorf("variant=%s: %s requested=%v", policy, other, got)
			}
		}
	}
}

func TestVariantFallsBackToTheOriginalURL(t *testing.T) {
	f := newHLSFixture(t)
	f.configure(1, nil) // the agent's own look at the master fails; FFmpeg's later request works
	total, err := readHLS(t, f.URL+"#variant=worst")
	if total < 50_000 {
		t.Fatalf("a failed master fetch must not fail the input: %d bytes (%v)", total, err)
	}
	// a URL that is not a master playlist at all
	f2 := newHLSFixture(t)
	total, err = readHLS(t, strings.Replace(f2.URL, "master.m3u8", "mid.m3u8", 1)+"#variant=best")
	if total < 50_000 {
		t.Fatalf("a media playlist with #variant must still play: %d bytes (%v)", total, err)
	}
}

func TestRequestHeadersReachPlaylistsAndSegments(t *testing.T) {
	f := newHLSFixture(t)
	f.configure(0, func(r *http.Request) bool {
		return r.Header.Get("X-Token") == "t0k3n" && r.Header.Get("Referer") == "https://ref.example/" &&
			r.Header.Get("Cookie") == "sid=abc; theme=dark" && r.Header.Get("Origin") == "https://o.example"
	})
	raw := f.URL + "#variant=best&referer=https://ref.example/&cookies=sid%3Dabc; theme%3Ddark&headers=X-Token: t0k3n|Origin: https://o.example"
	total, err := readHLS(t, raw)
	if total < 50_000 {
		t.Fatalf("only %d bytes (%v)", total, err)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	segments := 0
	for _, r := range f.requests {
		if strings.HasSuffix(r.URL.Path, ".ts") {
			segments++
		}
		if r.Header.Get("X-Token") != "t0k3n" {
			t.Fatalf("%s was requested without the headers: %v", r.URL.Path, r.Header)
		}
	}
	if segments == 0 {
		t.Fatal("no segment was requested")
	}
}

func TestHeaderValuesNeverAppearInTheErrorOfAFailedInput(t *testing.T) {
	f := newHLSFixture(t)
	f.configure(0, func(*http.Request) bool { return false }) // always 403
	a, _ := addr.Parse(f.URL + "#headers=X-Token: supersecret&cookies=sid%3Dhunter2")
	in, err := NewInput(a, Config{})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := contextWithTimeout(15 * time.Second)
	defer cancel()
	err = in.Run(ctx, func([]byte) {})
	if err == nil {
		t.Fatal("a refused source must fail")
	}
	if msg := Redact(err.Error()); strings.Contains(msg, "supersecret") || strings.Contains(msg, "hunter2") {
		t.Fatalf("secret in the error: %s", msg)
	}
}

func contextWithTimeout(d time.Duration) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), d)
}
