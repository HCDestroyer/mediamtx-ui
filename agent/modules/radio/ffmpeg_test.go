package radio

import (
	"context"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// TestFFmpegEncoderAndPlayer broadcasts with FFmpeg's Icecast client (the libshout protocol most encoders speak) in
// MP3 and Ogg Opus, and plays the station back with FFmpeg, which must decode it without errors. Skipped without
// FFmpeg (it runs in WSL: go test ./modules/radio -run FFmpeg).
func TestFFmpegEncoderAndPlayer(t *testing.T) {
	ff, err := exec.LookPath("ffmpeg")
	fp, err2 := exec.LookPath("ffprobe")
	if err != nil || err2 != nil || testing.Short() {
		t.Skip("no ffmpeg")
	}
	for _, c := range []struct {
		mount, codec, format, ctype, want string
	}{
		{"mp3", "libmp3lame", "mp3", "audio/mpeg", "mp3"},
		{"opus", "libopus", "ogg", "audio/ogg", "opus"},
	} {
		t.Run(c.mount, func(t *testing.T) {
			s := newSuite(t)
			st := s.station(c.mount)
			addr, _ := s.addrs()
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			enc := exec.CommandContext(ctx, ff, "-hide_banner", "-loglevel", "error", "-re", "-f", "lavfi", "-i",
				"sine=frequency=440:duration=8", "-c:a", c.codec, "-b:a", "96k", "-content_type", c.ctype, "-f", c.format,
				"icecast://source:"+st.Inputs[0].Password+"@"+addr+"/"+c.mount)
			out := &strings.Builder{}
			enc.Stderr = out
			if err := enc.Start(); err != nil {
				t.Fatal(err)
			}
			defer func() { _ = enc.Process.Kill(); _ = enc.Wait() }()
			waitFor(t, "on the air", func() bool { return s.live(c.mount).OnAir && s.live(c.mount).Format != "" })
			play := exec.CommandContext(ctx, ff, "-hide_banner", "-loglevel", "error", "-i", "http://"+addr+"/"+c.mount,
				"-t", "2", "-f", "null", "-")
			res, err := play.CombinedOutput()
			if err != nil || len(strings.TrimSpace(string(res))) > 0 {
				t.Fatalf("player: %v\n%s\nencoder: %s", err, res, out)
			}
			probe := exec.CommandContext(ctx, fp, "-v", "error", "-show_entries",
				"stream=codec_name", "-of", "csv=p=0", "http://"+addr+"/"+c.mount)
			if got, err := probe.Output(); err != nil || !strings.Contains(string(got), c.want) {
				t.Fatalf("probe: %q %v", got, err)
			}
			if v := s.live(c.mount); v.Kbps == 0 && c.format == "mp3" {
				t.Fatalf("live view %+v", v)
			}
		})
	}
}
