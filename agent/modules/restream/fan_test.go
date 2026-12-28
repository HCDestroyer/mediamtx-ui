package restream

import (
	"bytes"
	"os/exec"
	"testing"
	"time"
)

// An encoder that starts again goes on from where the last one was, not from another hour.
func TestTheNextEncoderGoesOnFromTheLast(t *testing.T) {
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("it needs FFmpeg")
	}
	b, err := exec.Command(ffmpeg, "-loglevel", "error", "-f", "lavfi", "-i", "testsrc=s=320x180:r=25:d=6", "-c:v", "libx264", "-preset", "ultrafast",
		"-output_ts_offset", "1", "-muxdelay", "0", "-muxpreload", "0", "-f", "mpegts", "pipe:1").Output()
	if err != nil {
		t.Fatal(err)
	}
	f := newFan()
	f.write(b, time.Now())
	if at := f.next(); at < 6.9 || at > 7.5 {
		t.Errorf("6 s that began at 1 go on at %.2f", at)
	}
}

// What an encoder gets begins with the tables and a picture that can be seen, wherever the stream was taken up.
func TestAStretchBeginsWithAPicture(t *testing.T) {
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("it needs FFmpeg")
	}
	for _, codec := range []string{"libx264", "mpeg2video"} {
		b, err := exec.Command(ffmpeg, "-loglevel", "error", "-f", "lavfi", "-i", "testsrc=s=320x180:r=25:d=6", "-f", "lavfi", "-i", "sine=d=6", "-c:v", codec, "-g", "50",
			"-bf", "0", "-c:a", "aac", "-f", "mpegts", "pipe:1").Output()
		if err != nil {
			t.Fatal(err)
		}
		cut := b[len(b)/188/5*188:]
		out := fromPicture(cut)
		if len(out) == len(cut) || len(out) < len(cut)/2 || !bytes.HasSuffix(cut, out[len(out)/2:]) {
			t.Fatalf("%s: %d of %d", codec, len(out), len(cut))
		}
		cmd := exec.Command(ffmpeg, "-hide_banner", "-loglevel", "error", "-f", "mpegts", "-i", "pipe:0", "-map", "0:v", "-frames:v", "10", "-f", "null", "-")
		cmd.Stdin = bytes.NewReader(out)
		if said, err := cmd.CombinedOutput(); err != nil || len(said) > 0 {
			t.Errorf("%s: %s %v", codec, said, err)
		}
	}
	for _, b := range [][]byte{nil, make([]byte, 10), bytes.Repeat([]byte{0x47}, 188*9)} {
		if !bytes.Equal(fromPicture(b), b) {
			t.Error("what has no picture is left as it is")
		}
	}
}

func TestOnlyWholePicturesGoOut(t *testing.T) {
	packet := func(pid uint16, start bool, n byte) []byte {
		p := bytes.Repeat([]byte{n}, 188)
		p[0], p[1], p[2], p[3] = 0x47, byte(pid>>8), byte(pid), 0x10
		if start {
			p[1] |= 0x40
		}
		return p
	}
	var in, got []byte
	var p pictures
	emit := func(b []byte) { got = append(got, b...) }
	for i := range byte(30) {
		b := packet(0x100, i%5 == 0, i)
		if i%7 == 3 {
			b = packet(0x101, true, i)
		}
		in = append(in, b...)
		p.write(b, emit)
	}
	if !bytes.Equal(got, in[:25*188]) {
		t.Errorf("%d packets went out", len(got)/188)
	}
	p.flush(emit)
	if !bytes.Equal(got, in) {
		t.Error("the last picture is lost")
	}
	got = nil
	for range picturesMax/188 + 2 {
		p.write(packet(0x101, true, 1), emit)
	}
	if len(got) < picturesMax {
		t.Error("sound alone is held for ever")
	}
}

// Whoever comes in the middle gets the video from its last keyframe, once and with its tables; after a restart of the
// encoder nothing of before is given.
func TestWhoeverConnectsStartsAtOnce(t *testing.T) {
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("it needs FFmpeg")
	}
	b, err := exec.Command(ffmpeg, "-loglevel", "error", "-f", "lavfi", "-i", "testsrc=s=320x180:r=25:d=5", "-c:v", "libx264", "-g", "50", "-bf", "0",
		"-f", "mpegts", "pipe:1").Output()
	if err != nil {
		t.Fatal(err)
	}
	f := newFan()
	chunk := 188 * 13
	at := len(b) * 3 / 4 / chunk * chunk // about 3.7 s: the last keyframe was at 2
	for i := 0; i < at; i += chunk {
		f.write(bytes.Clone(b[i:i+chunk]), time.Now())
	}
	s := f.subscribe(nil)
	for i := at; i < len(b); i += chunk {
		f.write(bytes.Clone(b[i:min(i+chunk, len(b))]), time.Now())
	}
	var got []byte
	for !s.q.empty() {
		p, _ := s.q.pop(t.Context())
		got = append(got, p...)
	}
	if !bytes.HasSuffix(b, got[188*2:]) {
		t.Fatal("something is missing or comes twice")
	}
	cmd := exec.Command(ffmpeg, "-hide_banner", "-f", "mpegts", "-i", "pipe:0", "-map", "0:v", "-f", "framecrc", "-")
	cmd.Stdin = bytes.NewReader(got)
	out, err := cmd.Output()
	if n := bytes.Count(out, []byte("\n0,")); err != nil || n < 73 || n > 76 {
		t.Errorf("%d pictures, %v", n, err)
	}
	f.reset()
	if s := f.subscribe(nil); !s.q.empty() {
		t.Error("it gives what the last encoder made")
	}
}
