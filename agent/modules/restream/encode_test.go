package restream

import (
	"strings"
	"testing"
)

const listing = `Input #0, mpegts, from 'pipe:0':
  Program 1
    Metadata:
      service_name    : Uno
  Stream #0:0[0x100]: Video: h264 (High) ([27][0][0][0] / 0x001B), yuv420p(tv, bt709, top first), 1920x1080 [SAR 1:1 DAR 16:9], 25 fps, 50 tbr, 90k tbn
  Stream #0:1[0x101](spa): Audio: mp2 (mp2float) ([3][0][0][0] / 0x0003), 48000 Hz, stereo, fltp, 192 kb/s
  Stream #0:2[0x102](eng,spa): Audio: ac3 ([129][0][0][0] / 0x0081), 48000 Hz, 5.1(side), fltp, 384 kb/s
  Stream #0:3[0x103]: Subtitle: dvb_teletext`

func TestParseMedia(t *testing.T) {
	m := parseMedia(listing)
	if m.Video == nil || *m.Video != (Video{Codec: "h264", Width: 1920, Height: 1080, FPS: 25, Interlaced: true, pixfmt: "yuv420p", shape: 16.0 / 9}) {
		t.Fatalf("video: %+v", m.Video)
	}
	if len(m.Audio) != 2 || m.Audio[0] != (Audio{"mp2", 48000, "stereo", "spa"}) || m.Audio[1] != (Audio{"ac3", 48000, "5.1(side)", "eng"}) {
		t.Fatalf("audio: %+v", m.Audio)
	}
	m = parseMedia("Stream #0:0[0x1b]: Video: hevc (Main 10) (HEVC / 0x43564548), yuv420p10le(tv), 3840x2160, 59.94 fps, 59.94 tbr\nStream #0:1: Video: mjpeg, 320x240")
	if m.Video.Codec != "hevc" || m.Video.FPS != 59.94 || m.Video.pixfmt != "yuv420p10le" || len(m.Audio) != 0 {
		t.Fatalf("hevc: %+v", m.Video)
	}
}

func TestPlan(t *testing.T) {
	aac := []Audio{{Codec: "aac", Rate: 48000, Channels: "stereo"}}
	good := Media{Video: &Video{Codec: "h264", Width: 1920, Height: 1080, FPS: 25, pixfmt: "yuv420p"}, Audio: aac}
	with := func(edit func(v *Video)) Media {
		v := *good.Video
		edit(&v)
		return Media{Video: &v, Audio: aac}
	}
	for name, c := range map[string]struct {
		m    Media
		q    Quality
		copy bool
		why  string
		w, h int
	}{
		"ready for platforms": {good, Quality{Mode: ModeAuto}, true, "", 1920, 1080},
		"mpeg2":               {with(func(v *Video) { v.Codec = "mpeg2video"; v.Height = 576 }), Quality{Mode: ModeAuto}, false, "codec", 1024, 576},
		"interlaced":          {with(func(v *Video) { v.Interlaced = true }), Quality{Mode: ModeAuto}, false, "interlaced", 1920, 1080},
		"interlaced, copied":  {with(func(v *Video) { v.Interlaced = true }), Quality{Mode: ModeCopy}, true, "", 1920, 1080},
		"ten bits":            {with(func(v *Video) { v.pixfmt = "yuv420p10le" }), Quality{Mode: ModeAuto}, false, "format", 1920, 1080},
		"vertical":            {good, Quality{Mode: ModeAuto, Vertical: true}, false, "vertical", 1080, 1920},
		"smaller":             {good, Quality{Mode: ModeAuto, Height: 720}, false, "", 1280, 720},
		"never larger":        {with(func(v *Video) { v.Height = 480 }), Quality{Mode: ModeEncode, Height: 1080}, false, "", 854, 480},
		"4K comes down":       {with(func(v *Video) { v.Height = 2160 }), Quality{Mode: ModeEncode}, false, "", 1920, 1080},
	} {
		p := makePlan(c.m, c.q)
		if p.Copy != c.copy || p.Why != c.why || p.Video.Height != c.h || p.Video.Width != c.w {
			t.Errorf("%s: %+v", name, p)
		}
		if !p.Copy && p.Kbps == 0 {
			t.Errorf("%s: no bitrate", name)
		}
	}
	if p := makePlan(good, Quality{Mode: ModeAuto}); !p.AudioCopy || p.Silent {
		t.Errorf("stereo AAC is copied: %+v", p)
	}
	silent := good
	silent.Audio = nil
	if a := strings.Join(makePlan(silent, Quality{Mode: ModeAuto}).args(1), " "); !strings.Contains(a, "anullsrc") || !strings.Contains(a, "-map 1:a:0") {
		t.Errorf("a channel without audio goes out with silence: %s", a)
	}
	second := good
	second.Audio = append([]Audio{}, aac[0], Audio{Codec: "ac3", Rate: 48000, Channels: "5.1"})
	if a := strings.Join(makePlan(second, Quality{Mode: ModeAuto, AudioTrack: 1}).args(1), " "); !strings.Contains(a, "-map 0:a:1") || !strings.Contains(a, "-c:a aac") {
		t.Errorf("second track: %s", a)
	}
	if a := strings.Join(makePlan(good, Quality{Mode: ModeEncode, AudioTrack: 5}).args(1), " "); !strings.Contains(a, "-map 0:a:0") || !strings.Contains(a, "-g 50") {
		t.Errorf("a track that is not there is the first, with a keyframe every 2 s: %s", a)
	}
}

func TestClassify(t *testing.T) {
	for _, c := range []struct {
		text string
		live bool
		want string
	}{
		{"[tcp @ 0x1] Failed to resolve hostname live.example: Name or service not known", false, codeDNS},
		{"[tcp @ 0x1] Connection to tcp://127.0.0.1:1 failed: Connection refused\nError opening output: Connection refused", false, codeUnreachable},
		{"[rtmp @ 0x1] Server error: Stream not found\nOperation not permitted", false, codeRejected},
		{"[out#0/flv @ 0x1] Error writing trailer: Broken pipe", true, codeDropped},
		{"Error opening output file: Input/output error", false, codeRejected},
		{"[srt @ 0x1] Connection to srt://h:1 failed: Connection setup failure: connection timed out", false, codeUnreachable},
	} {
		if got := classify(c.text, c.live); got != c.want {
			t.Errorf("%q: %s, want %s", c.text, got, c.want)
		}
	}
	if got := lastLine("one\n[out#0/flv @ 0x55d] [x] Error writing trailer: Broken pipe\n"); got != "Error writing trailer: Broken pipe" {
		t.Error(got)
	}
}
