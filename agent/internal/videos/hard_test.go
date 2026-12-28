package videos

import (
	"bytes"
	"errors"
	"fmt"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// made runs FFmpeg to write a file, and gives its bytes.
func made(t *testing.T, name string, args ...string) []byte {
	t.Helper()
	out := filepath.Join(t.TempDir(), name)
	if b, err := exec.Command("ffmpeg", append(append([]string{"-hide_banner", "-loglevel", "error", "-y"}, args...), out)...).CombinedOutput(); err != nil {
		t.Skipf("%s: this FFmpeg cannot make it: %v %s", name, err, b)
	}
	b, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

const moving = "testsrc2=s=640x360:r=25:d=3"

// What people really have, and what somebody would send to do harm: each ends as a video that plays or as a failure that
// is told, and the next one is converted all the same.
func TestStrangeFiles(t *testing.T) {
	s := open(t, t.TempDir())
	needFFmpeg(t, s)
	noise := rand.New(rand.NewPCG(1, 2))
	hurt := func(b []byte, from, every int) []byte {
		b = slices.Clone(b)
		for i := from; i < len(b); i += 1 + noise.IntN(every*2) {
			b[i] = byte(noise.Uint32())
		}
		return b
	}
	junk := make([]byte, 300_000)
	for i := range junk {
		junk[i] = byte(noise.Uint32())
	}
	src := func(filter string, more ...string) []string {
		return append([]string{"-f", "lavfi", "-i", filter}, more...)
	}
	x264 := []string{"-c:v", "libx264", "-preset", "ultrafast", "-pix_fmt", "yuv420p"}
	tone := []string{"-f", "lavfi", "-i", "sine=r=44100:d=3"}
	mp4 := func(t *testing.T) []byte { return made(t, "a.mp4", append(append(src(moving), tone...), x264...)...) }
	mkv := func(t *testing.T) []byte { return made(t, "a.mkv", append(append(src(moving), tone...), x264...)...) }
	mts := func(t *testing.T) []byte { return made(t, "a.ts", append(append(src(moving), tone...), x264...)...) }
	const either = "either"
	for _, c := range []struct {
		name string
		data func(*testing.T) []byte
		want string
	}{
		{"half an MP4", func(t *testing.T) []byte { b := mp4(t); return b[:len(b)/2] }, Failed},
		{"half an MKV", func(t *testing.T) []byte { b := mkv(t); return b[:len(b)/2] }, Ready},
		{"half a TS", func(t *testing.T) []byte { b := mts(t); return b[:len(b)/2+77] }, Ready},
		{"MP4 with errors", func(t *testing.T) []byte { return hurt(mp4(t), 200, 4000) }, either},
		{"MKV with errors", func(t *testing.T) []byte { return hurt(mkv(t), 2000, 4000) }, either},
		{"TS with errors", func(t *testing.T) []byte { return hurt(mts(t), 2000, 4000) }, either},
		{"MP4 of noise", func(t *testing.T) []byte {
			return append([]byte("\x00\x00\x00\x18ftypmp42\x00\x00\x00\x00mp42isom"), junk...)
		}, Failed},
		{"MKV of noise", func(t *testing.T) []byte { return append([]byte("\x1a\x45\xdf\xa3"), junk...) }, Failed},
		{"AVI of noise", func(t *testing.T) []byte { return append([]byte("RIFF\xff\xff\xff\xffAVI LIST"), junk...) }, Failed},
		{"only sound", func(t *testing.T) []byte { return made(t, "a.m4a", tone...) }, Failed},
		{"one frame", func(t *testing.T) []byte {
			return made(t, "a.mp4", append(src(moving), append(x264, "-frames:v", "1")...)...)
		}, either},
		{"odd size", func(t *testing.T) []byte {
			return made(t, "a.mkv", src("testsrc2=s=333x217:r=25:d=2", "-c:v", "libx264", "-pix_fmt", "yuv444p")...)
		}, Ready},
		{"tiny", func(t *testing.T) []byte {
			return made(t, "a.mkv", src("testsrc=s=32x32:r=25:d=2", "-c:v", "libx264", "-pix_fmt", "yuv420p")...)
		}, either},
		{"very wide", func(t *testing.T) []byte { return made(t, "a.mkv", src("testsrc2=s=4000x64:r=25:d=2", x264...)...) }, either},
		{"very tall", func(t *testing.T) []byte { return made(t, "a.mkv", src("testsrc2=s=64x4000:r=25:d=2", x264...)...) }, either},
		{"8K", func(t *testing.T) []byte { return made(t, "a.mp4", src("testsrc2=s=7680x4320:r=25:d=0.6", x264...)...) }, Ready},
		{"240 pictures a second", func(t *testing.T) []byte { return made(t, "a.mp4", src("testsrc2=s=640x360:r=240:d=2", x264...)...) }, Ready},
		{"one picture a second", func(t *testing.T) []byte { return made(t, "a.mp4", src("testsrc2=s=640x360:r=1:d=5", x264...)...) }, Ready},
		{"pictures at any time", func(t *testing.T) []byte {
			return made(t, "a.mkv", append(src("testsrc2=s=640x360:r=30:d=3,select='not(mod(n\\,7))+not(mod(n\\,3))'", "-fps_mode", "vfr"), x264...)...)
		}, Ready},
		{"ten bits HEVC", func(t *testing.T) []byte {
			return made(t, "a.mkv", src(moving, "-c:v", "libx265", "-pix_fmt", "yuv420p10le", "-x265-params", "log-level=none", "-color_primaries", "bt2020", "-color_trc", "smpte2084", "-colorspace", "bt2020nc")...)
		}, Ready},
		{"turned by the phone", func(t *testing.T) []byte {
			f := filepath.Join(t.TempDir(), "p.mp4")
			if err := os.WriteFile(f, mp4(t), 0o600); err != nil {
				t.Fatal(err)
			}
			return made(t, "a.mov", "-display_rotation", "90", "-i", f, "-c", "copy")
		}, Ready},
		{"interlaced DVD", func(t *testing.T) []byte {
			return made(t, "a.mpg", append(src("testsrc2=s=720x480:r=30000/1001:d=3"), append(tone, "-target", "ntsc-dvd", "-flags", "+ilme+ildct")...)...)
		}, Ready},
		{"sound of six channels", func(t *testing.T) []byte {
			return made(t, "a.mkv", append(src(moving, "-f", "lavfi", "-i", "anoisesrc=d=3:a=0.1,aformat=channel_layouts=5.1"), append(x264, "-c:a", "ac3")...)...)
		}, Ready},
		{"several sounds and subtitles", func(t *testing.T) []byte {
			sub := filepath.Join(t.TempDir(), "s.srt")
			_ = os.WriteFile(sub, []byte("1\n00:00:00,000 --> 00:00:02,000\nhola\n"), 0o600)
			return made(t, "a.mkv", append(append(src(moving), append(tone, "-f", "lavfi", "-i", "sine=f=900:d=3", "-i", sub, "-map", "0", "-map", "1", "-map", "2", "-map", "3")...), x264...)...)
		}, Ready},
		{"sound longer than its picture", func(t *testing.T) []byte {
			return made(t, "a.mp4", append(append(src(moving), "-f", "lavfi", "-i", "sine=d=20"), x264...)...)
		}, Ready},
		{"times that begin late", func(t *testing.T) []byte {
			return made(t, "a.ts", append(src(moving, "-output_ts_offset", "95000"), x264...)...)
		}, Ready},
		{"times that jump", func(t *testing.T) []byte {
			return append(made(t, "a.ts", append(src(moving, "-output_ts_offset", "5000"), x264...)...), mts(t)...)
		}, Ready},
		{"WMV", func(t *testing.T) []byte { return made(t, "a.wmv", append(src(moving), tone...)...) }, Ready},
		{"FLV", func(t *testing.T) []byte { return made(t, "a.flv", append(src(moving), x264...)...) }, Ready},
		{"WebM", func(t *testing.T) []byte {
			return made(t, "a.webm", src(moving, "-c:v", "libvpx-vp9", "-deadline", "realtime")...)
		}, Ready},
	} {
		t.Run(c.name, func(t *testing.T) {
			data := c.data(t)
			began := time.Now()
			v, err := s.Create(c.name, "light", int64(len(data)), 0)
			for err == nil && v.State == Uploading {
				v, err = s.Write(v.ID, v.Received, bytes.NewReader(data[v.Received:min(v.Received+100_000, v.Size)]))
			}
			if err != nil {
				t.Fatal(err)
			}
			v = settled(t, s, v.ID)
			t.Logf("%s %s %dx%d %.1f s %d kb/s, in %v", v.State, v.Why, v.Width, v.Height, v.DurationSec, v.Kbps, time.Since(began).Round(time.Millisecond))
			if c.want != either && v.State != c.want {
				t.Fatalf("%+v", v)
			}
			if v.State == Failed {
				if v.Why == "" || v.URL != "" {
					t.Errorf("a failure without its reason: %+v", v)
				}
			} else {
				plays(t, s, v)
			}
			if err := s.Delete(v.ID); err != nil {
				t.Error(err)
			}
		})
	}
	if left := files(t, s); len(left) > 1 {
		t.Errorf("left behind: %v", left)
	}
}

// plays checks that a result is what a channel expects.
func plays(t *testing.T, s *Store, v Video) {
	t.Helper()
	b, err := os.ReadFile(s.Path(v.ID))
	if err != nil || len(b) == 0 || len(b)%188 != 0 {
		t.Fatalf("%v, %d bytes", err, len(b))
	}
	for i := 0; i < len(b); i += 188 {
		if b[i] != 0x47 {
			t.Fatalf("packet %d is not one", i/188)
		}
	}
	if v.Width%2 != 0 || v.Height%2 != 0 || v.DurationSec <= 0 || v.Kbps <= 0 {
		t.Errorf("%+v", v)
	}
	if out, err := exec.Command("ffmpeg", "-hide_banner", "-loglevel", "error", "-xerror", "-i", s.Path(v.ID), "-map", "0:v:0", "-map", "0:a:0", "-f", "null", "-").CombinedOutput(); err != nil || len(out) > 0 {
		t.Errorf("it does not decode clean: %v %s", err, out)
	}
}

func files(t *testing.T, s *Store) (names []string) {
	t.Helper()
	entries, _ := os.ReadDir(s.dir)
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}

// Many at once, with cuts, pieces twice, pieces that do not follow and some taken away in the middle: what stays is
// converted, and nothing is left of the others.
func TestManyUploadsAtOnce(t *testing.T) {
	s := open(t, t.TempDir())
	needFFmpeg(t, s)
	data := film(t, "a.mp4", "320x180", 2)
	var wg sync.WaitGroup
	var mu sync.Mutex
	var stay []string
	stop := make(chan struct{})
	go func() {
		for {
			select {
			case <-stop:
				return
			default:
				s.List()
				s.FreeMB()
				time.Sleep(time.Millisecond)
			}
		}
	}()
	for n := range 24 {
		wg.Go(func() {
			r := rand.New(rand.NewPCG(uint64(n), 7))
			v, err := s.Create(fmt.Sprintf("v%d", n), "light", int64(len(data)), 0)
			if err != nil {
				t.Error(err)
				return
			}
			for v.State == Uploading {
				end := min(v.Received+1+r.Int64N(60_000), v.Size)
				part := data[v.Received:end]
				at := v.Received
				switch r.IntN(6) {
				case 0: // cut
					_, _ = s.Write(v.ID, at, &cutReader{b: part[:len(part)/2]})
				case 1: // the same piece from two places at once
					var two sync.WaitGroup
					for range 2 {
						two.Go(func() { _, _ = s.Write(v.ID, at, bytes.NewReader(part)) })
					}
					two.Wait()
				case 2:
					if _, err := s.Write(v.ID, at+9, bytes.NewReader(part)); !errors.Is(err, ErrOffset) && !errors.Is(err, ErrInvalid) {
						t.Errorf("a hole was taken: %v", err)
					}
				default:
					_, _ = s.Write(v.ID, at, bytes.NewReader(part))
				}
				if n%4 == 3 && at > int64(len(data)/2) {
					go func() { _, _ = s.Write(v.ID, at, bytes.NewReader(part)) }()
					if err := s.Delete(v.ID); err != nil {
						t.Error(err)
					}
					return
				}
				if v, err = s.Get(v.ID); err != nil {
					t.Error(err)
					return
				}
			}
			mu.Lock()
			stay = append(stay, v.ID)
			mu.Unlock()
		})
	}
	wg.Wait()
	for _, id := range stay {
		if v := settled(t, s, id); v.State != Ready {
			t.Errorf("%+v", v)
		}
	}
	close(stop)
	time.Sleep(100 * time.Millisecond)
	if got := len(files(t, s)); len(stay) < 15 || got != 1+2*len(stay) { // the list, and each with its picture
		t.Errorf("%d stay and there are %d files: %v", len(stay), got, files(t, s))
	}
}

type cutReader struct{ b []byte }

func (c *cutReader) Read(p []byte) (int, error) {
	if len(c.b) == 0 {
		return 0, errors.New("the network fell")
	}
	n := copy(p, c.b)
	c.b = c.b[n:]
	return n, nil
}

// An FFmpeg that never ends does not keep the others waiting for ever.
func TestStuckConversion(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("it needs a shell script")
	}
	real, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip(err)
	}
	data := film(t, "a.mp4", "320x180", 2)
	dir := t.TempDir()
	fake := filepath.Join(dir, "ffmpeg")
	// It stops with the first video both times, and with the others only when they ask for the silence at the end.
	script := "#!/bin/sh\ncd " + dir + "\ncase \"$*\" in *progress*) if [ ! -e one ]; then touch one; exec sleep 600; elif [ ! -e two ]; then touch two; echo out_time=00:00:00.10; exec sleep 600; fi;; esac\n" +
		"case \"$*\" in *apad*) echo out_time=00:00:01.00; exec sleep 600;; esac\nexec " + real + " \"$@\"\n"
	if err := os.WriteFile(fake, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	s, err := Open(t.Context(), dir, fake, quiet)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	needFFmpeg(t, s)
	s.stalled = 2 * time.Second
	first, second := send(t, s, "a.mp4", "light", data, 0), send(t, s, "b.mp4", "light", data, 0)
	if v := settled(t, s, first.ID); v.State != Failed || v.Why != WhyRead {
		t.Errorf("%+v", v)
	}
	if v := settled(t, s, second.ID); v.State != Ready || v.DurationSec < 1.8 {
		t.Errorf("%+v", v)
	}
}

// With the disk full the upload ends, says why and gives back what it took. FULL is a small file system for it.
func TestFullDisk(t *testing.T) {
	dir := os.Getenv("FULL")
	if dir == "" {
		t.Skip("FULL is not set")
	}
	s := open(t, dir)
	needFFmpeg(t, s)
	s.freeMB = func(string) (uint64, bool) { return 1 << 20, true } // it does not see it coming
	head := []byte("\x00\x00\x00\x20ftypisom")
	v, err := s.Create("x", "normal", 1<<30, 0)
	if err != nil {
		t.Fatal(err)
	}
	for n := 0; err == nil && n < 1000; n++ {
		b := make([]byte, 1<<20)
		copy(b, head)
		v, err = s.Write(v.ID, v.Received, bytes.NewReader(b))
	}
	if !errors.Is(err, ErrSpace) {
		t.Fatalf("%v %+v", err, v)
	}
	if got := s.List(); len(got) != 0 {
		t.Errorf("it stays: %+v", got)
	}
	for _, n := range files(t, s) {
		if strings.HasSuffix(n, ".orig") {
			t.Errorf("%s takes the disk", n)
		}
	}
	// The next one that fits goes on as if nothing had happened.
	if v := settled(t, s, send(t, s, "a.mp4", "light", film(t, "a.mp4", "320x180", 2), 0).ID); v.State != Ready {
		t.Errorf("%+v", v)
	}
}

func FuzzSniff(f *testing.F) {
	f.Add([]byte("\x00\x00\x00\x20ftypisom"))
	f.Add(bytes.Repeat([]byte("G"), 600))
	f.Fuzz(func(t *testing.T, b []byte) { sniff(b) })
}

func FuzzProbe(f *testing.F) {
	f.Add("  Duration: 00:00:05.00, start: 0\n  Stream #0:0: Video: h264, yuv420p, 1920x1080, 25 fps\n", 10)
	f.Add("Stream #0:0: Video: h264, 99999x99999, 0.0001 fps", 1)
	f.Fuzz(func(t *testing.T, s string, size int) {
		i := parseProbe(s)
		for name := range qualities {
			args, mux := arguments(codecs{audio: "aac"}, Video{Quality: name, Format: "mov", Size: int64(size)}, i, "a", "b")
			if mux <= 0 || mux > 20000 || slices.ContainsFunc(args, func(a string) bool {
				return strings.Contains(a, "NaN") || strings.Contains(a, "Inf") || strings.Contains(a, "fps=0,")
			}) {
				t.Errorf("%d %v", mux, args)
			}
		}
	})
}
