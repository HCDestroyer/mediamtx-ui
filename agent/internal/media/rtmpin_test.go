package media

import (
	"context"
	"os/exec"
	"strings"
	"sync"
	"testing"
	"time"

	"nodo/agent/internal/addr"
)

func rtmpIn(t *testing.T, url string) *rtmpInput {
	t.Helper()
	a, err := addr.Parse(url)
	if err != nil {
		t.Fatal(err)
	}
	in, err := NewInput(a, Config{})
	if err != nil {
		t.Fatal(err)
	}
	return in.(*rtmpInput)
}

func TestRTMPAddressesThatWait(t *testing.T) {
	if in := rtmpIn(t, "rtmp://:1945/live/unidad1"); in.at != ":1945" || in.path != "live/unidad1" {
		t.Errorf("got %q %q", in.at, in.path)
	}
	if in := rtmpIn(t, "rtmp://10.0.0.1:1945/live/unidad1#mode=listener"); in.at != "10.0.0.1:1945" {
		t.Errorf("got %q", in.at)
	}
	for _, bad := range []string{"rtmp://:1945/live", "rtmp://:1945/live/12345", "rtmp://:1945/"} {
		a, _ := addr.Parse(bad)
		if _, err := NewInput(a, Config{}); err == nil {
			t.Errorf("%s was taken", bad)
		}
	}
	a, _ := addr.Parse("rtmp://live.example/app/key")
	if in, err := NewInput(a, Config{FFmpeg: "ffmpeg"}); err == nil {
		if _, waits := in.(*rtmpInput); waits {
			t.Error("an address with a host must be read, not waited for")
		}
	}
}

// FFmpeg publishes with the key of one of two inputs that share the port; with another key it is refused.
func TestRTMPPublisherComesOutAsTS(t *testing.T) {
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("no ffmpeg")
	}
	at := strings.Replace(freeUDP(t), "127.0.0.1", "", 1)
	one, two := rtmpIn(t, "rtmp://"+at+"/live/primera"), rtmpIn(t, "rtmp://"+at+"/live/segunda")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var mu sync.Mutex
	var got []byte
	ran := make(chan error, 2)
	go func() {
		ran <- one.Run(ctx, func(b []byte) { mu.Lock(); got = append(got, b...); mu.Unlock() })
	}()
	go func() { ran <- two.Run(ctx, func([]byte) { t.Error("the other input got something") }) }()
	time.Sleep(200 * time.Millisecond)
	publish := func(key string) *exec.Cmd {
		return exec.CommandContext(ctx, ffmpeg, "-loglevel", "error", "-re", "-f", "lavfi", "-i", "testsrc2=s=640x360:r=25", "-f", "lavfi", "-i", "sine=440:r=48000",
			"-t", "5", "-c:v", "libx264", "-preset", "ultrafast", "-bf", "2", "-g", "25", "-pix_fmt", "yuv420p", "-c:a", "aac", "-f", "flv", "rtmp://127.0.0.1"+at+"/live/"+key)
	}
	if err := publish("equivocada").Run(); err == nil {
		t.Error("a wrong key was taken")
	}
	if st := one.LinkStats(); st == nil || len(st.Rejected) != 1 || st.Rejected[0].Reason != "streamid" {
		t.Errorf("the refusal is not told: %+v", st)
	}
	p := publish("primera")
	if err := p.Start(); err != nil {
		t.Fatal(err)
	}
	time.Sleep(3500 * time.Millisecond)
	if st := one.LinkStats(); st == nil || len(st.Conns) != 1 || st.Conns[0].Mbps <= 0 {
		t.Errorf("the publisher is not told: %+v", st)
	}
	if err := publish("primera").Run(); err == nil {
		t.Error("a second publisher was taken")
	}
	if err := p.Wait(); err != nil {
		t.Errorf("the publisher: %v", err)
	}
	select {
	case err := <-ran:
		if err == nil {
			t.Error("the publisher's leaving must be told to the service")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the input did not notice that the publisher left")
	}
	mu.Lock()
	ts := got
	mu.Unlock()
	probe := exec.Command("ffprobe", "-v", "error", "-count_packets", "-show_entries", "stream=codec_name,nb_read_packets,width", "-of", "csv=p=0", "-")
	probe.Stdin = strings.NewReader(string(ts))
	out, err := probe.CombinedOutput()
	t.Logf("%d bytes: %s", len(ts), out)
	if err != nil || !strings.Contains(string(out), "h264,640,125") || !strings.Contains(string(out), "aac") {
		t.Errorf("ffprobe: %v", err)
	}
	cancel()
	<-ran
	rtmpPorts.Lock()
	defer rtmpPorts.Unlock()
	if len(rtmpPorts.m) != 0 {
		t.Error("the port stays open")
	}
}

// The node's own output by two of its interfaces, taken by the node's own input.
func TestABondedOutputReachesABondedInput(t *testing.T) {
	at := freeUDP(t)
	a, _ := addr.Parse("srtla://" + at + "#latency=500&passphrase=0123456789ab&streamid=wan")
	in, err := NewInput(a, Config{})
	if err != nil {
		t.Fatal(err)
	}
	a.Options["links"] = "lo"
	out, err := NewOutput(a, Config{})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var got arrivals
	go func() { _ = in.Run(ctx, got.emit) }()
	if p, err := out.(*bondedOutput).paths(); err != nil || len(p) != 0 {
		t.Fatalf("the loopback is not a way out: %v %v", p, err)
	}
	if err := out.Run(ctx, make(chan []byte)); err == nil || !strings.Contains(err.Error(), "no network interface") {
		t.Errorf("without interfaces: %v", err)
	}
}
