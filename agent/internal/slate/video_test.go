package slate

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseProbe(t *testing.T) {
	out := `Input #0, mov,mp4,m4a,3gp,3g2,mj2, from 'x.mp4':
  Duration: 00:00:29.03, start: 0.000000, bitrate: 2563 kb/s
  Stream #0:0[0x1](und): Video: h264 (High) (avc1 / 0x31637661), yuv420p, 1280x720, 2427 kb/s, 29.97 fps (default)
  Stream #0:1[0x2](eng): Audio: aac (LC) (mp4a / 0x6134706D), 48000 Hz, stereo, fltp, 128 kb/s (default)`
	vi := parseProbe(out)
	if !vi.video || !vi.audio || vi.duration < 29.02 || vi.duration > 29.04 {
		t.Fatalf("%+v", vi)
	}
	// A song with a cover picture is not a video.
	song := `  Duration: 00:03:10.00, start: 0.000000, bitrate: 320 kb/s
  Stream #0:0: Audio: mp3, 44100 Hz, stereo, fltp, 320 kb/s
  Stream #0:1: Video: mjpeg (Baseline), yuvj420p(pc), 600x600, 90k tbr, 90k tbn (attached pic)`
	if vi := parseProbe(song); vi.video || !vi.audio {
		t.Fatalf("%+v", vi)
	}
}

func TestSniffVideo(t *testing.T) {
	mp4 := append([]byte{0, 0, 0, 0x20}, []byte("ftypisom\x00\x00\x02\x00")...)
	tsb := bytes.Repeat(append([]byte{0x47}, make([]byte, 187)...), 3)
	for _, c := range []struct {
		data []byte
		want string
	}{{mp4, "mp4"}, {tsb, "mts"}, {pngBytes(t, 32, 32), ""}, {[]byte("hello"), ""}} {
		if got := sniffVideo(c.data); got != c.want {
			t.Errorf("%q: got %q, want %q", c.data[:min(len(c.data), 8)], got, c.want)
		}
	}
	if !IsVideoID("0123456789abcdef.mp4") || !IsVideoID("0123456789abcdef.mts") || IsVideoID("0123456789abcdef.png") || IsVideoID("0123456789abcdef.ts") {
		t.Fatal("video ids")
	}
}

// makeVideo has FFmpeg make a short test video: a dark blue picture (no white, so every white pixel of a frame is
// text) at 29.97 fps, with an English-tagged tone unless silent.
func makeVideo(t *testing.T, ffmpeg, format string, secs string, silent bool) []byte {
	t.Helper()
	out := filepath.Join(t.TempDir(), "v."+format)
	args := []string{"-hide_banner", "-loglevel", "error", "-y", "-f", "lavfi", "-i", "color=c=0x203070:s=640x360:r=30000/1001:d=" + secs}
	if !silent {
		args = append(args, "-f", "lavfi", "-i", "sine=frequency=440:sample_rate=48000:duration="+secs, "-c:a", "aac", "-metadata:s:a:0", "language=eng")
	}
	args = append(args, "-c:v", "libx264", "-pix_fmt", "yuv420p", "-t", secs)
	if format == "ts" {
		args = append(args, "-f", "mpegts")
	}
	args = append(args, out)
	if b, err := exec.Command(ffmpeg, args...).CombinedOutput(); err != nil {
		t.Skipf("this FFmpeg cannot make the test video: %v %s", err, b)
	}
	data, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func firstFrame(t *testing.T, ffmpeg, path string) image.Image {
	t.Helper()
	out, err := exec.Command(ffmpeg, "-hide_banner", "-loglevel", "error", "-i", path, "-frames:v", "1", "-f", "image2pipe", "-vcodec", "png", "-").Output()
	if err != nil {
		t.Fatal(err)
	}
	img, err := png.Decode(bytes.NewReader(out))
	if err != nil {
		t.Fatal(err)
	}
	return img
}

// An uploaded video becomes a clip as long as the video, with its own sound and language, the title and the text
// over it (or not), and a poster for the panel.
func TestVideoSlate(t *testing.T) {
	bin := ffmpegOrSkip(t)
	s, _ := Open(t.TempDir(), bin)
	if err := s.Available(); err != nil {
		t.Skip(err)
	}
	id, err := s.SaveMedia(makeVideo(t, bin, "mp4", "3", false))
	if err != nil {
		t.Fatal(err)
	}
	if !IsVideoID(id) || !strings.HasSuffix(id, ".mp4") {
		t.Fatalf("id %q", id)
	}
	if again, err := s.SaveMedia(makeVideo(t, bin, "mp4", "3", false)); err != nil || again == "" {
		t.Fatalf("%q %v", again, err)
	}
	// The thumbnail is the poster, not megabytes of video.
	poster, ct, err := s.ReadImage(id)
	if err != nil || ct != "image/jpeg" || len(poster) == 0 {
		t.Fatalf("%s %d %v", ct, len(poster), err)
	}
	// The preview is the poster with the text over it.
	frame, err := s.Frame(Spec{Name: "Canal Parroquial", Text: "Volvemos enseguida", Image: id})
	if err != nil {
		t.Fatal(err)
	}
	if n := brightIn(frame, lowerBand); n < 2000 {
		t.Fatalf("the preview has %d white pixels of title", n)
	}

	sp := Spec{Name: "Canal Parroquial", Text: "Volvemos enseguida", Image: id, AfterSec: 10}
	res, err := s.Ensure(context.Background(), sp)
	if err != nil || res.Note != "" {
		t.Fatalf("%+v %v", res, err)
	}
	if n := brightIn(firstFrame(t, bin, res.Path), lowerBand); n < 1000 {
		t.Fatalf("the title is not over the video (%d white pixels)", n)
	}
	probe, _ := exec.Command(bin, "-hide_banner", "-i", res.Path).CombinedOutput()
	if vi := parseProbe(string(probe)); !vi.video || !vi.audio || vi.duration < 2.5 || vi.duration > 3.5 {
		t.Fatalf("clip: %+v\n%s", vi, probe)
	}
	if !strings.Contains(string(probe), "(eng)") {
		t.Fatalf("the audio lost its language:\n%s", probe)
	}

	sp.HideText = true
	bare, err := s.Ensure(context.Background(), sp)
	if err != nil || bare.Path == res.Path {
		t.Fatalf("%+v %v", bare, err)
	}
	if n := brightIn(firstFrame(t, bin, bare.Path), lowerBand); n != 0 {
		t.Fatalf("%d white pixels with the text hidden", n)
	}

	// A silent transport stream works too: silence is added.
	tsID, err := s.SaveMedia(makeVideo(t, bin, "ts", "2", true))
	if err != nil || !strings.HasSuffix(tsID, ".mts") {
		t.Fatalf("%q %v", tsID, err)
	}
	if _, err := s.Ensure(context.Background(), Spec{Name: "C", Text: "t", Image: tsID, AfterSec: 10}); err != nil {
		t.Fatal(err)
	}

	// Deleting a video deletes its poster.
	if err := s.DeleteImage(tsID); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(s.dir, posterName(tsID))); !os.IsNotExist(err) {
		t.Fatalf("poster left behind: %v", err)
	}
}

func TestVideoUploadIsChecked(t *testing.T) {
	bin := ffmpegOrSkip(t)
	s, _ := Open(t.TempDir(), bin)
	if err := s.Available(); err != nil {
		t.Skip(err)
	}
	fake := append([]byte{0, 0, 0, 0x20}, []byte("ftypisom")...)
	fake = append(fake, bytes.Repeat([]byte("garbage!"), 1000)...)
	if _, err := s.SaveMedia(fake); !errors.Is(err, ErrImage) {
		t.Fatalf("a file that only looks like an MP4 was accepted: %v", err)
	}
	if _, err := s.SaveMedia(append(fake, make([]byte, MaxVideoBytes)...)); !errors.Is(err, ErrImage) {
		t.Fatalf("an oversized video was accepted: %v", err)
	}
	if left := s.Images(); len(left) != 0 {
		t.Fatalf("rejected uploads were kept: %v", left)
	}
}
