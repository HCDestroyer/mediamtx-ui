package service

import (
	"context"
	"encoding/json"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"sync"
	"testing"
	"time"

	"nodo/agent/internal/media"
	"nodo/agent/internal/stabilizer"
	"nodo/agent/internal/testutil"
	"nodo/agent/internal/ts"
)

// An audio that comes without a language (a file whose track has none) goes out with the one chosen in the editor,
// and an input's own choice beats the profile's while that input is on air.
func TestChosenAudioLanguageReachesTheOutputPMT(t *testing.T) {
	src := testutil.MakeTS(t, 1331, []string{"", "eng"}, 2) // video 1331, untagged 1332, eng 1333
	in, out, raw := freePort(t), freePort(t), freePort(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	col := startCollector(t, ctx, out)
	capture := captureUDP(t, raw)
	svc := Service{
		ID: "parroquial", Name: "Parroquial", Enabled: true,
		Inputs: []Input{{
			URL: "udp://127.0.0.1:" + strconv.Itoa(in), TimeoutSec: 1,
			// This source labels its second audio "eng", but it is really German.
			Map: []stabilizer.MapRule{{OutPID: 258, OutLang: "deu"}},
		}},
		Backup:  Backup{Mode: ModeActive, ReturnDelaySec: 1},
		Outputs: []Output{{URL: "udp://127.0.0.1:" + strconv.Itoa(out)}, {URL: "udp://127.0.0.1:" + strconv.Itoa(raw)}},
		Profile: stabilizer.Profile{
			ServiceID: 100, PMTPID: 4096, Name: "Parroquial",
			Streams: []stabilizer.OutStream{
				{PID: 256, Selector: stabilizer.Selector{Kind: ts.KindVideo}},
				{PID: 257, Selector: stabilizer.Selector{Kind: ts.KindAudio}, OutLang: "spa"},
				{PID: 258, Selector: stabilizer.Selector{Kind: ts.KindAudio}, OutLang: "eng"},
			},
		},
	}
	svc.Normalize()
	if err := svc.Validate(media.Config{}); err != nil {
		t.Fatal(err)
	}
	rt, err := Start(ctx, svc, media.Config{}, quiet)
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Stop()
	time.Sleep(200 * time.Millisecond)
	s := startSender(t, src, in, 1500)
	defer s.Stop()

	langs := func() map[uint16]string {
		p, _, _ := col.snapshot()
		got := map[uint16]string{}
		if p != nil {
			for _, st := range p.Streams {
				got[st.PID] = st.Lang
			}
		}
		return got
	}
	waitFor(t, "the output announces the chosen languages", 10*time.Second, func() bool {
		got := langs()
		return got[257] == "spa" && got[258] == "deu"
	})
	byOut := map[uint16]stabilizer.MapEntry{}
	for _, m := range rt.Status().Mapping {
		byOut[m.OutPID] = m
	}
	if m := byOut[257]; m.Lang != "spa" || m.SrcLang != "" {
		t.Fatalf("mapping of 257: %+v", m)
	}
	if m := byOut[258]; m.Lang != "deu" || m.SrcLang != "eng" {
		t.Fatalf("mapping of 258: %+v", m)
	}

	// What a player sees: ffprobe of the output.
	ffprobe, err := exec.LookPath("ffprobe")
	if err != nil {
		t.Log("ffprobe not installed: output not probed")
		return
	}
	// Before the input is on air the PMT announces the profile's languages (258 = eng): look from here on.
	capture.reset()
	waitFor(t, "a second of output captured", 10*time.Second, func() bool { return capture.size() > 500_000 })
	file := filepath.Join(t.TempDir(), "out.ts")
	if err := os.WriteFile(file, capture.bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	probe, err := exec.Command(ffprobe, "-v", "error", "-show_entries", "stream=id,codec_type:stream_tags=language", "-of", "json", file).Output()
	if err != nil {
		t.Fatalf("ffprobe: %v", err)
	}
	var res struct {
		Streams []struct {
			ID   string            `json:"id"`
			Type string            `json:"codec_type"`
			Tags map[string]string `json:"tags"`
		} `json:"streams"`
	}
	if err := json.Unmarshal(probe, &res); err != nil {
		t.Fatalf("ffprobe output: %v\n%s", err, probe)
	}
	got := map[string]string{}
	for _, st := range res.Streams {
		got[st.ID] = st.Tags["language"]
	}
	if got["0x101"] != "spa" || got["0x102"] != "deu" {
		t.Fatalf("ffprobe sees %v, want 0x101=spa and 0x102=deu\n%s", got, probe)
	}
}

// udpCapture keeps every datagram sent to a port, to look at the output with external tools.
type udpCapture struct {
	mu   sync.Mutex
	data []byte
}

func (c *udpCapture) size() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.data)
}

func (c *udpCapture) reset() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.data = nil
}

func (c *udpCapture) bytes() []byte {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]byte(nil), c.data...)
}

func captureUDP(t *testing.T, port int) *udpCapture {
	t.Helper()
	conn, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: port})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	c := &udpCapture{}
	go func() {
		buf := make([]byte, 65536)
		for {
			n, err := conn.Read(buf)
			if err != nil {
				return
			}
			c.mu.Lock()
			if len(c.data) < 8<<20 {
				c.data = append(c.data, buf[:n]...)
			}
			c.mu.Unlock()
		}
	}()
	return c
}

func TestPerInputLanguageIsRefusedInPassthrough(t *testing.T) {
	svc := Service{
		ID: "directo", Name: "Directo", Enabled: true, Passthrough: true,
		Inputs: []Input{{URL: "udp://127.0.0.1:5000", Map: []stabilizer.MapRule{{OutPID: 257, OutLang: "spa"}}}},
		Backup: Backup{Mode: ModeActive},
	}
	svc.Normalize()
	if err := svc.Validate(media.Config{}); err == nil {
		t.Fatal("a passthrough service does not rebuild its PMT: a per-input language must be refused")
	}
}
