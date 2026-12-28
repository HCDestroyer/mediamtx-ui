package restream

import (
	"context"
	"os/exec"
	"testing"
	"time"

	"nodo/agent/internal/ts"
)

// A waiting video whose sound came a moment after its first picture was taken as mute, and its music went out as silence.
func TestSoundThatComesAMomentLaterIsHeard(t *testing.T) {
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("it needs FFmpeg")
	}
	all, err := exec.Command(ffmpeg, "-loglevel", "error", "-f", "lavfi", "-i", "testsrc=s=320x180:r=25:d=6", "-f", "lavfi", "-i", "sine=d=6", "-c:v", "libx264", "-g", "25",
		"-c:a", "mp2", "-f", "mpegts", "pipe:1").Output()
	if err != nil {
		t.Fatal(err)
	}
	// The same stream without its sound, that is announced all the same.
	stuffing := append([]byte{0x47, 0x1F, 0xFF, 0x10}, make([]byte, ts.PacketSize-4)...)
	mute := func(b []byte) []byte {
		an, out := ts.NewAnalyzer(0), []byte(nil)
		for i := 0; i+ts.PacketSize <= len(b); i += ts.PacketSize {
			p := b[i : i+ts.PacketSize]
			an.Feed(p)
			if prog := an.Current(); prog != nil {
				for _, s := range prog.Streams {
					if s.Kind == ts.KindAudio && s.PID == ts.PID(p) {
						p = stuffing
					}
				}
			}
			out = append(out, p...)
		}
		return out
	}
	// It comes as on air, in pieces of 40 ms.
	look := func(b []byte) (Media, time.Duration) {
		q := newQueue(encodeQueue)
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		go func() {
			step := len(b) / 188 / 150 * 188
			for ; len(b) >= step && ctx.Err() == nil; b = b[step:] {
				q.push(b[:step])
				time.Sleep(40 * time.Millisecond)
			}
		}()
		began := time.Now()
		_, m, err := identify(ctx, ffmpeg, q, 2*time.Second)
		if err != nil {
			t.Fatal(err)
		}
		return m, time.Since(began)
	}
	fifth := len(all) / 188 / 5 * 188
	m, _ := look(append(mute(all[:fifth]), all[fifth:]...))
	if len(m.Audio) != 1 || m.Audio[0].Rate == 0 || makePlan(m, Quality{Mode: ModeEncode}).Silent {
		t.Errorf("its sound was not heard: %+v", m.Audio)
	}
	// One that never sounds goes out all the same, and does not keep the picture waiting for long.
	m, took := look(mute(all))
	if m.Video == nil || !makePlan(m, Quality{Mode: ModeEncode}).Silent {
		t.Errorf("a mute one: %+v", m)
	}
	if took > (soundLooks+3)*time.Second {
		t.Errorf("a mute one waited %s", took)
	}
}
