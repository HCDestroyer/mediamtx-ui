package radio

import (
	"bytes"
	"context"
	"os/exec"
	"strings"
	"testing"
	"time"

	srt "github.com/datarhei/gosrt"

	"nodo/agent/internal/ts"
)

// tsMux puts audio in a transport stream: PAT, PMT with one track of streamType on PID 0x101 (and a video track on
// 0x100 when video), then PES packets of up to 2000 bytes.
func tsMux(audio []byte, streamType byte, video bool) []byte {
	var out []byte
	var ccPAT, ccPMT, ccA byte
	for _, p := range ts.SectionPackets(0, ts.BuildPAT(1, 0, 1, 0x1000), &ccPAT) {
		out = append(out, p...)
	}
	streams := []ts.ESInfo{{StreamType: streamType, PID: 0x101}}
	if video {
		streams = append([]ts.ESInfo{{StreamType: 0x1b, PID: 0x100}}, streams...)
	}
	for _, p := range ts.SectionPackets(0x1000, ts.BuildPMT(ts.PMT{Program: 1, PCRPID: 0x101, Streams: streams}), &ccPMT) {
		out = append(out, p...)
	}
	for len(audio) > 0 {
		n := min(len(audio), 2000)
		pes := append([]byte{0, 0, 1, 0xc0, 0, 0, 0x80, 0, 0}, audio[:n]...)
		audio = audio[n:]
		for first := true; len(pes) > 0; first = false {
			p := make([]byte, ts.PacketSize)
			p[0], p[1], p[2] = ts.SyncByte, 0x01, 0x01
			if first {
				p[1] |= 0x40
			}
			room := ts.PacketSize - 4
			if len(pes) < room { // stuff with an adaptation field
				af := room - len(pes)
				p[3] = 0x30 | ccA
				p[4] = byte(af - 1)
				if af > 1 {
					p[5] = 0
					for i := 6; i < 4+af; i++ {
						p[i] = 0xff
					}
				}
				copy(p[4+af:], pes)
				pes = nil
			} else {
				p[3] = 0x10 | ccA
				copy(p[4:], pes[:room])
				pes = pes[room:]
			}
			ccA = (ccA + 1) & 0x0f
			out = append(out, p...)
		}
	}
	return out
}

func TestTSAudio(t *testing.T) {
	audio := mp3Frames(7, 20)
	for _, video := range []bool{false, true} {
		var d tsAudio
		stream := tsMux(audio, stMPEG1Audio, video)
		var got []byte
		for i := 0; i < len(stream); i += 1316 { // SRT-sized pieces, not aligned to the TS packets' starts
			got = append(got, d.write(stream[i:min(i+1316, len(stream))])...)
		}
		if !bytes.Equal(got, audio) {
			t.Fatalf("video %v: got %d bytes, want %d", video, len(got), len(audio))
		}
	}
	var d tsAudio
	d.write(tsMux(audio, 0x81, false)) // AC-3: found, not read
	if d.pid != 0 || d.other != 0x81 {
		t.Fatalf("AC-3: pid %d other %x", d.pid, d.other)
	}
}

func TestParseStreamID(t *testing.T) {
	for in, want := range map[string][2]string{
		"live:s3cretPass":         {"live", "s3cretPass"},
		"publish:live:s3cretPass": {"live", "s3cretPass"},
		"/live":                   {"live", ""},
		" live ":                  {"live", ""},
	} {
		if m, p := parseStreamID(in); m != want[0] || p != want[1] {
			t.Fatalf("%q: %q %q", in, m, p)
		}
	}
}

// srtSend connects to the station's SRT port like an encoder and sends MPEG audio in a transport stream until the
// context ends.
func srtSend(ctx context.Context, addr, streamID, passphrase string) error {
	c := srt.DefaultConfig()
	c.StreamId, c.Passphrase = streamID, passphrase
	c.ConnectionTimeout = 2 * time.Second
	conn, err := srt.Dial("srt", addr, c)
	if err != nil {
		return err
	}
	go func() {
		defer conn.Close()
		stream := tsMux(mp3Frames(3, 400), stMPEG1Audio, true)
		for i := 0; ctx.Err() == nil; i = (i + 1316) % (len(stream) - len(stream)%1316) {
			if _, err := conn.Write(stream[i : i+1316]); err != nil {
				return
			}
			time.Sleep(2 * time.Millisecond)
		}
	}()
	return nil
}

func TestSRTSource(t *testing.T) {
	s := newSuite(t)
	st := s.station("live", Input{ID: "base", Priority: 0}, Input{ID: "booth", Priority: 10})
	s.m.mu.Lock()
	addr := s.m.srv.srtAddr()
	s.m.mu.Unlock()
	if addr == "" {
		t.Fatal("no SRT listener")
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	if err := srtSend(ctx, addr, "live:wrong-password", ""); err == nil {
		t.Fatal("a wrong password was let in")
	}
	if err := srtSend(ctx, addr, "nowhere:"+st.Inputs[0].Password, ""); err == nil {
		t.Fatal("a missing station was let in")
	}
	if err := srtSend(ctx, addr, "publish:live:"+st.Inputs[0].Password, ""); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "base on the air over SRT", func() bool {
		v := s.live("live")
		return v.Input == "base" && v.Format == FormatMP3
	})
	// The booth, encrypted, names only the station: its password is the passphrase.
	if err := srtSend(ctx, addr, "live", st.Inputs[1].Password); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "encrypted booth on the air", func() bool { return s.live("live").Input == "booth" })
	for _, x := range s.live("live").Sources {
		if x.Agent != "SRT" || x.Addr == "" {
			t.Fatalf("source %+v", x)
		}
	}
	// Taken input: refused.
	if err := srtSend(ctx, addr, "live:"+st.Inputs[1].Password, ""); err == nil {
		t.Fatal("a second source on a busy input was let in")
	}
	// Listeners get the audio.
	p := listen(t, s.addrsMain(), "live", false)
	if got := p.audio(t, 2000); !bytes.Contains(got, mp3Frame(3)[:8]) {
		t.Fatal("listener got no audio from SRT")
	}
}

func (s *suite) addrsMain() string {
	a, _ := s.addrs()
	return a
}

// TestFFmpegSRT sends AAC in MPEG-TS over SRT with FFmpeg, as OBS or a hardware encoder would, and plays it back.
func TestFFmpegSRT(t *testing.T) {
	ff, err := exec.LookPath("ffmpeg")
	if err != nil || testing.Short() {
		t.Skip("no ffmpeg")
	}
	if out, _ := exec.Command(ff, "-hide_banner", "-protocols").Output(); !strings.Contains(string(out), "srt") {
		t.Skip("ffmpeg without SRT")
	}
	s := newSuite(t)
	st := s.station("live")
	s.m.mu.Lock()
	srtAddr := s.m.srv.srtAddr()
	s.m.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	enc := exec.CommandContext(ctx, ff, "-hide_banner", "-loglevel", "error", "-re", "-f", "lavfi", "-i",
		"testsrc=size=320x240:rate=25", "-f", "lavfi", "-i", "sine=frequency=440", "-t", "10",
		"-c:v", "mpeg2video", "-c:a", "aac", "-b:a", "96k", "-f", "mpegts",
		"srt://"+srtAddr+"?streamid=live:"+st.Inputs[0].Password)
	out := &strings.Builder{}
	enc.Stderr = out
	if err := enc.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = enc.Process.Kill(); _ = enc.Wait() }()
	waitFor(t, "on the air", func() bool { return s.live("live").Format == FormatAAC })
	play := exec.CommandContext(ctx, ff, "-hide_banner", "-loglevel", "error", "-i", "http://"+s.addrsMain()+"/live",
		"-t", "2", "-f", "null", "-")
	if res, err := play.CombinedOutput(); err != nil || len(strings.TrimSpace(string(res))) > 0 {
		t.Fatalf("player: %v\n%s\nencoder: %s", err, res, out)
	}
}
