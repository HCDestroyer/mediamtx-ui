package radio

import (
	"net"
	"os/exec"
	"sync/atomic"
	"testing"
	"time"
)

// quietShare is the share of the frames of an MP3 stream that mp3Quiet calls quiet, and how many it could not read.
func quietShare(t *testing.T, data []byte, ctype string) (float64, int) {
	t.Helper()
	f := newFramer(ctype)
	var quiet, total, unknown int
	f.push(data, func(fr frame) {
		total++
		switch frameQuiet(fr.data) {
		case quietYes:
			quiet++
		case quietUnknown:
			unknown++
		}
	})
	if total == 0 {
		t.Fatal("no frames")
	}
	return float64(quiet) / float64(total), unknown
}

// TestMP3QuietWithFFmpeg encodes digital silence, quiet and loud tones, and noise with LAME through FFmpeg and checks
// what is called quiet. Skipped without FFmpeg.
func TestMP3QuietWithFFmpeg(t *testing.T) {
	ff, err := exec.LookPath("ffmpeg")
	if err != nil || testing.Short() {
		t.Skip("no ffmpeg")
	}
	type tc struct {
		name, src, br string
		quiet         bool
	}
	var cases []tc
	for _, br := range []string{"64k", "128k", "320k"} {
		cases = append(cases,
			tc{"silence stereo", "anullsrc=r=44100:cl=stereo", br, true},
			tc{"tone at -60 dB", "sine=f=1000:r=44100,volume=-60dB", br, true},
			tc{"low tone at -40 dB", "sine=f=100:r=44100,volume=-40dB", br, false},
			tc{"tone at -40 dB", "sine=f=1000:r=44100,volume=-40dB", br, false},
			tc{"high tone at -40 dB", "sine=f=8000:r=44100,volume=-40dB", br, false},
			tc{"tone at -10 dB", "sine=f=440:r=44100,volume=-10dB", br, false},
			tc{"noise at -40 dB", "anoisesrc=r=44100:a=0.01", br, false})
	}
	cases = append(cases, tc{"silence mono 22kHz (MPEG-2)", "anullsrc=r=22050:cl=mono", "32k", true})
	for _, c := range cases {
		t.Run(c.name+" "+c.br, func(t *testing.T) {
			out, err := exec.Command(ff, "-hide_banner", "-loglevel", "error", "-f", "lavfi", "-t", "3", "-i", c.src,
				"-c:a", "libmp3lame", "-b:a", c.br, "-f", "mp3", "-").Output()
			if err != nil {
				t.Fatal(err)
			}
			share, unknown := quietShare(t, out, "audio/mpeg")
			if unknown > 2 { // the Xing/Info frame and the last one may be odd
				t.Fatalf("%d frames not read", unknown)
			}
			if c.quiet && share < 0.9 || !c.quiet && share > 0.1 {
				t.Fatalf("quiet share %.2f", share)
			}
		})
	}
}

// TestAACQuietWithFFmpeg checks that FFmpeg's AAC encoder's digital silence is quiet and a quiet tone is not.
func TestAACQuietWithFFmpeg(t *testing.T) {
	ff, err := exec.LookPath("ffmpeg")
	if err != nil || testing.Short() {
		t.Skip("no ffmpeg")
	}
	for _, c := range []struct {
		name, src string
		quiet     bool
	}{
		{"silence stereo", "anullsrc=r=44100:cl=stereo", true},
		{"silence mono", "anullsrc=r=48000:cl=mono", true},
		{"tone at -50 dB", "sine=f=1000:r=44100,volume=-50dB", false},
		{"music-like noise", "anoisesrc=r=44100:a=0.1", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			out, err := exec.Command(ff, "-hide_banner", "-loglevel", "error", "-f", "lavfi", "-t", "3", "-i", c.src,
				"-c:a", "aac", "-b:a", "96k", "-f", "adts", "-").Output()
			if err != nil {
				t.Fatal(err)
			}
			share, unknown := quietShare(t, out, "audio/aac")
			if c.quiet && share < 0.9 || !c.quiet && share > 0.1 {
				t.Fatalf("quiet share %.2f, %d unread", share, unknown)
			}
		})
	}
}

func TestMP3QuietSynthetic(t *testing.T) {
	// MPEG-1 layer III, stereo, no CRC: side info of 32 bytes, all zero = every granule empty.
	silent := mp3Frame(0)
	for i := 4; i < 36; i++ {
		silent[i] = 0
	}
	if got := mp3Quiet(silent); got != quietYes {
		t.Fatalf("empty side info: %d", got)
	}
	loud := append([]byte(nil), silent...)
	for i := 6; i < 10; i++ { // part2_3_length, big_values and global_gain of the first granule
		loud[i] = 0xff
	}
	if got := mp3Quiet(loud); got != quietNo {
		t.Fatalf("big values: %d", got)
	}
	if got := mp3Quiet(adtsFrame(100, 0)); got != quietUnknown {
		t.Fatalf("AAC: %d", got)
	}
}

// feed sends MP3 frames at about four times real time, loud (0xff side information) or silent (zero), until stop.
type feed struct {
	loud atomic.Bool
	stop chan struct{}
	done chan struct{}
}

func startFeed(c net.Conn, loud bool) *feed {
	f := &feed{stop: make(chan struct{}), done: make(chan struct{})}
	f.loud.Store(loud)
	go func() {
		defer close(f.done)
		for {
			select {
			case <-f.stop:
				return
			default:
			}
			fill := byte(0)
			if f.loud.Load() {
				fill = 0xff
			}
			if _, err := c.Write(mp3Frames(fill, 4)); err != nil {
				return
			}
			time.Sleep(25 * time.Millisecond)
		}
	}()
	return f
}

func (f *feed) close() { close(f.stop); <-f.done }

func TestSilentBoothGivesWay(t *testing.T) {
	s := newSuite(t)
	st := s.station("live", Input{ID: "base", Priority: 0}, Input{ID: "booth", Priority: 10})
	_, mt, _ := s.m.lookup("live")
	mt.setSilence(400 * time.Millisecond) // the API takes whole seconds from 5
	addr, _ := s.addrs()
	cb, _, _ := icecast(t, addr, "live", st.Inputs[0].Password, "SOURCE")
	defer cb.Close()
	base := startFeed(cb, true)
	defer base.close()
	cc, _, _ := icecast(t, addr, "live", st.Inputs[1].Password, "SOURCE")
	defer cc.Close()
	booth := startFeed(cc, true)
	defer booth.close()
	waitFor(t, "booth on the air", func() bool { return s.live("live").Input == "booth" })

	booth.loud.Store(false)
	waitFor(t, "base takes the air from the silent booth", func() bool { return s.live("live").Input == "base" })
	var src sourceView
	for _, x := range s.live("live").Sources {
		if x.Input == "booth" {
			src = x
		}
	}
	if !src.Silent || !src.Checked || src.SilentSince.IsZero() || !src.Alive {
		t.Fatalf("silent booth: %+v", src)
	}

	booth.loud.Store(true)
	waitFor(t, "booth back with sound", func() bool { return s.live("live").Input == "booth" })

	// Everyone silent: the booth with the highest priority stays rather than nothing.
	booth.loud.Store(false)
	base.loud.Store(false)
	time.Sleep(time.Second)
	if v := s.live("live"); v.Input != "booth" || !v.OnAir {
		t.Fatalf("all silent: on air %q", v.Input)
	}

	// Off: silence plays like anything else, and nothing is silent any more.
	mt.setSilence(0)
	for _, x := range s.live("live").Sources {
		if x.Silent {
			t.Fatalf("still silent with detection off: %+v", x)
		}
	}
}

func TestSilenceSetting(t *testing.T) {
	s := newSuite(t)
	st := s.station("live")
	for _, c := range []struct{ sec, code int }{{2, 400}, {4000, 400}, {-1, 400}, {30, 200}, {0, 200}} {
		st.SilenceSec = c.sec
		if code := s.call("PUT", "/api/v1/radio/stations/live", st, nil); code != c.code {
			t.Fatalf("silenceSec %d: %d", c.sec, code)
		}
	}
	st.SilenceSec = 30
	s.call("PUT", "/api/v1/radio/stations/live", st, nil)
	_, mt, _ := s.m.lookup("live")
	mt.mu.RLock()
	got := mt.silence
	mt.mu.RUnlock()
	if got != 30*time.Second {
		t.Fatalf("mount silence %v", got)
	}
}
