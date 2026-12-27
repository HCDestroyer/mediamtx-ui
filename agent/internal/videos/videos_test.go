package videos

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

var quiet = slog.New(slog.NewTextHandler(io.Discard, nil))

func open(t *testing.T, dir string) *Store {
	t.Helper()
	s, err := Open(context.Background(), dir, "ffmpeg", quiet)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	return s
}

func needFFmpeg(t *testing.T, s *Store) {
	t.Helper()
	if err := s.Available(); err != nil {
		t.Skip(err)
	}
}

// film makes a video with FFmpeg: moving, with a tone unless silent.
func film(t *testing.T, name, size string, secs int, extra ...string) []byte {
	t.Helper()
	out := filepath.Join(t.TempDir(), name)
	d := strconv.Itoa(secs)
	args := []string{"-hide_banner", "-loglevel", "error", "-y", "-f", "lavfi", "-i", "testsrc2=s=" + size + ":r=30000/1001:d=" + d}
	if !strings.Contains(name, "silent") {
		args = append(args, "-f", "lavfi", "-i", "sine=frequency=440:sample_rate=48000:duration="+d)
	}
	args = append(append(args, "-c:v", "libx264", "-preset", "ultrafast", "-pix_fmt", "yuv420p"), append(extra, out)...)
	if b, err := exec.Command("ffmpeg", args...).CombinedOutput(); err != nil {
		t.Skipf("this FFmpeg cannot make the test video: %v %s", err, b)
	}
	b, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func send(t *testing.T, s *Store, name, quality string, data []byte, maxSec int) Video {
	t.Helper()
	v, err := s.Create(name, quality, int64(len(data)), maxSec)
	if err != nil {
		t.Fatal(err)
	}
	for v.State == Uploading {
		end := min(v.Received+100_000, v.Size)
		if v, err = s.Write(v.ID, v.Received, bytes.NewReader(data[v.Received:end])); err != nil {
			t.Fatal(err)
		}
	}
	return v
}

func settled(t *testing.T, s *Store, id string) Video {
	t.Helper()
	for end := time.Now().Add(60 * time.Second); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
		v, err := s.Get(id)
		if err != nil {
			t.Fatal(err)
		}
		if v.State == Ready || v.State == Failed {
			return v
		}
	}
	t.Fatal("it never ended")
	return Video{}
}

func TestSniff(t *testing.T) {
	tsb := bytes.Repeat(append([]byte{0x47}, make([]byte, 187)...), 3)
	m2ts := bytes.Repeat(append([]byte{0, 0, 0, 1, 0x47}, make([]byte, 187)...), 3)
	for want, data := range map[string][]byte{"mov": []byte("\x00\x00\x00\x20ftypisom"), "matroska": []byte("\x1a\x45\xdf\xa3abc"), "avi": []byte("RIFF\x00\x00\x00\x00AVI LIST"), "mpegts": tsb, unknown: []byte("#EXTM3U\nfile:///etc/passwd")} {
		if got := sniff(data); got != want {
			t.Errorf("%q: %q", want, got)
		}
	}
	if sniff(m2ts) != "mpegts" || sniff(nil) != unknown || sniff([]byte("RIFF\x00\x00\x00\x00WAVE")) != unknown {
		t.Error("the others")
	}
}

func TestProbeAndRates(t *testing.T) {
	i := parseProbe(`  Duration: 00:01:29.03, start: 0.000000, bitrate: 2563 kb/s
  Stream #0:0[0x1](und): Video: hevc (Main) (hvc1 / 0x31637661), yuv420p(tv, bt709), 3840x2160 [SAR 1:1 DAR 16:9], 2427 kb/s, 59.94 fps, 59.94 tbr (default)
  Stream #0:1[0x2](eng): Audio: aac (LC) (mp4a / 0x6134706D), 48000 Hz, stereo, fltp, 128 kb/s (default)
  Stream #0:2: Video: mjpeg (Baseline), yuvj420p(pc), 600x600, 90k tbr, 90k tbn (attached pic)`)
	if !i.video || !i.audio || i.codec != "hevc" || i.width != 3840 || i.height != 2160 || i.fps != 59.94 || i.duration < 89 || i.duration > 90 {
		t.Fatalf("%+v", i)
	}
	if v := parseProbe("  Stream #0:0: Audio: mp3, 44100 Hz\n  Stream #0:1: Video: mjpeg, yuvj420p, 600x600 (attached pic)"); v.video || !v.audio {
		t.Fatalf("a song is not a video: %+v", v)
	}
	for _, c := range []struct {
		fps, most float64
		want      string
	}{{29.97, 60, "30000/1001"}, {59.94, 30, "30000/1001"}, {23.98, 60, "24000/1001"}, {25, 60, "25"}, {50, 30, "25"}, {0, 60, "25"}, {240, 60, "60"}} {
		if got := rate(c.fps, c.most); got != c.want {
			t.Errorf("%v: %s, not %s", c.fps, got, c.want)
		}
	}
	// 10 s of 1 MB are 800 kb/s: normal would give it three times as much.
	if v, _ := rates(qualities["normal"], info{duration: 10, codec: "h264"}, 1_000_000); v != 579 {
		t.Errorf("a light video grew: %d", v)
	}
	if v, mux := rates(qualities["normal"], info{duration: 10, codec: "h264"}, 50_000_000); v != 2000 || mux < 2300 {
		t.Errorf("%d %d", v, mux)
	}
}

func TestVideoIsConverted(t *testing.T) {
	s := open(t, t.TempDir())
	needFFmpeg(t, s)
	for _, c := range []struct {
		file, size, quality string
		secs, maxSec        int
		w, h                int
		extra               []string
	}{
		{"Promo de  verano.mp4", "1920x1080", "light", 4, 0, 854, 480, []string{"-b:v", "8M", "-minrate", "8M", "-bufsize", "8M", "-x264-params", "nal-hrd=cbr"}},
		{"silent.mkv", "640x360", "normal", 3, 0, 640, 360, nil},                                      // no sound, and never larger
		{"standing.mov", "360x640", "normal", 3, 0, 1138, 640, nil},                                   // a phone held up
		{"long.ts", "1280x720", "normal", 6, 2, 1280, 720, []string{"-f", "mpegts"}},                  // only its beginning
		{"short sound.mp4", "640x360", "normal", 3, 0, 640, 360, []string{"-af", "atrim=duration=1"}}, // the picture says how long it is
	} {
		data := film(t, c.file, c.size, c.secs, c.extra...)
		v := send(t, s, c.file, c.quality, data, c.maxSec)
		v = settled(t, s, v.ID)
		if v.State != Ready {
			t.Fatalf("%s: %+v", c.file, v)
		}
		secs := float64(c.secs)
		if c.maxSec > 0 {
			secs = float64(c.maxSec)
		}
		if v.Width != c.w || v.Height != c.h || v.DurationSec < secs-0.4 || v.DurationSec > secs+0.6 {
			t.Errorf("%s: %dx%d, %.1f s", c.file, v.Width, v.Height, v.DurationSec)
		}
		b, err := os.ReadFile(s.Path(v.ID))
		if err != nil || len(b)%188 != 0 || b[0] != 0x47 || int64(len(b)) != v.FinalSize {
			t.Errorf("%s: %v, %d bytes", c.file, err, len(b))
		}
		if i := s.probe(context.Background(), "mpegts", s.Path(v.ID)); !i.audio || i.codec != "h264" {
			t.Errorf("%s: %+v", c.file, i)
		}
		if _, err := os.Stat(s.original(v.ID)); err == nil {
			t.Errorf("%s: the original is still there", c.file)
		}
		if p, err := s.Poster(v.ID); err != nil || !bytes.HasPrefix(p, []byte("\xff\xd8\xff")) {
			t.Errorf("%s: no picture: %v", c.file, err)
		}
		if !strings.HasPrefix(v.URL, "file:///") || !strings.HasSuffix(v.URL, v.ID+".ts#rate="+strconv.Itoa(v.Kbps)) {
			t.Errorf("%s", v.URL)
		}
		t.Logf("%s: %d -> %d bytes, %d kb/s", c.file, v.Size, v.FinalSize, v.Kbps)
		if c.quality == "light" && (v.FinalSize*3 > v.Size || v.Name != "Promo de verano") {
			t.Errorf("%q weighs %d of %d", v.Name, v.FinalSize, v.Size)
		}
	}
}

func TestUploadInPieces(t *testing.T) {
	s := open(t, t.TempDir())
	needFFmpeg(t, s)
	if _, err := s.Create("x", "huge", 10, 0); !errors.Is(err, ErrInvalid) {
		t.Errorf("quality: %v", err)
	}
	if _, err := s.Create("x", "normal", MaxBytes+1, 0); !errors.Is(err, ErrTooBig) {
		t.Errorf("size: %v", err)
	}
	s.freeMB = func(string) (uint64, bool) { return spareMB + 10, true }
	if _, err := s.Create("x", "normal", 11<<20, 0); !errors.Is(err, ErrSpace) {
		t.Errorf("space: %v", err)
	}
	v, err := s.Create("x", "normal", 2000, 0)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := s.Write(v.ID, 5, strings.NewReader("abc")); !errors.Is(err, ErrOffset) || got.Received != 0 {
		t.Errorf("a hole: %v %+v", err, got)
	}
	// A piece that is cut counts for what came of it.
	head := append([]byte("\x00\x00\x00\x20ftypisom"), make([]byte, 700)...)
	cut := io.MultiReader(bytes.NewReader(head), &broken{})
	if got, err := s.Write(v.ID, 0, cut); err == nil || got.Received != int64(len(head)) {
		t.Errorf("cut: %v %+v", err, got)
	}
	if _, err := s.Write(v.ID, int64(len(head)), bytes.NewReader(make([]byte, 5000))); !errors.Is(err, ErrInvalid) {
		t.Errorf("more than it said: %v", err)
	}
	got, err := s.Write(v.ID, int64(len(head)), bytes.NewReader(make([]byte, 2000-len(head))))
	if err != nil || got.State == Uploading {
		t.Fatalf("%v %+v", err, got)
	}
	if got = settled(t, s, v.ID); got.State != Failed || got.Why != WhyNoVideo { // an MP4 with nothing inside
		t.Errorf("%+v", got)
	}
	// What is not a video goes at once, whatever its name says.
	v, _ = s.Create("lista.mp4", "normal", 600, 0)
	if _, err := s.Write(v.ID, 0, strings.NewReader(strings.Repeat("#EXTM3U\n/etc/passwd\n", 30))); !errors.Is(err, ErrFormat) {
		t.Errorf("a list: %v", err)
	}
	if _, err := s.Get(v.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("it stays: %v", err)
	}
}

type broken struct{}

func (broken) Read([]byte) (int, error) { return 0, io.ErrUnexpectedEOF }

func TestDeleteAndRestart(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir)
	needFFmpeg(t, s)
	data := film(t, "a.mp4", "1280x720", 40)
	first := send(t, s, "a.mp4", "high", data, 0)
	second := send(t, s, "b.mp4", "light", data, 1)
	half, err := s.Create("c", "normal", 1<<20, 0)
	if err != nil {
		t.Fatal(err)
	}
	for end := time.Now().Add(20 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		if v, _ := s.Get(first.ID); v.State == Converting && v.Percent > 0 {
			break
		}
		if time.Now().After(end) {
			t.Fatal("it does not say how far it is")
		}
	}
	s.Close() // the agent restarts in the middle
	mine := filepath.Join(dir, "videos", "mine.txt")
	if err := os.WriteFile(mine, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	s = open(t, dir)
	if v, err := s.Get(first.ID); err != nil || (v.State != Queued && v.State != Converting) {
		t.Fatalf("it does not go on: %v %+v", err, v)
	}
	if _, err := s.Get(half.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("half an upload stays: %v", err)
	}
	if err := s.Delete(first.ID); err != nil { // while it is made
		t.Fatal(err)
	}
	if v := settled(t, s, second.ID); v.State != Ready {
		t.Fatalf("the next one: %+v", v)
	}
	entries, _ := os.ReadDir(filepath.Join(dir, "videos"))
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), first.ID) || strings.HasPrefix(e.Name(), half.ID) {
			t.Errorf("left behind: %s", e.Name())
		}
	}
	if _, err := os.Stat(mine); err != nil {
		t.Error("it took away a file that is not its own")
	}
}

// A damaged list never keeps the agent from starting, nor takes away what a channel may be playing.
func TestDamagedList(t *testing.T) {
	dir := t.TempDir()
	at := filepath.Join(dir, "videos")
	if err := os.MkdirAll(at, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{"videos.json", "0123456789ab.ts", "0123456789ab.orig"} {
		if err := os.WriteFile(filepath.Join(at, n), []byte("{"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for range 2 {
		s := open(t, dir)
		if got := s.List(); len(got) != 0 {
			t.Errorf("list: %+v", got)
		}
		s.Close()
	}
	for n, stays := range map[string]bool{"0123456789ab.ts": true, "videos.json.damaged": true, "0123456789ab.orig": false} {
		if _, err := os.Stat(filepath.Join(at, n)); (err == nil) != stays {
			t.Errorf("%s: %v", n, err)
		}
	}
}
