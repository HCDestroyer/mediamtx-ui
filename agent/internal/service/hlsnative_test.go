package service

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"nodo/agent/internal/media"
	"nodo/agent/internal/stabilizer"
	"nodo/agent/internal/ts"
)

// liveOrigin turns four real one-second segments made by FFmpeg into an endless live playlist: segment n is file
// n%4, the loop is marked with #EXT-X-DISCONTINUITY as a real origin does, and segment `missing` answers 404.
func liveOrigin(t *testing.T, missing int64) string {
	t.Helper()
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg not installed")
	}
	dir := t.TempDir()
	cmd := exec.Command(ffmpeg, "-hide_banner", "-loglevel", "error", "-y",
		"-f", "lavfi", "-i", "testsrc=size=160x120:rate=25", "-f", "lavfi", "-i", "sine=frequency=440",
		"-t", "4", "-c:v", "libx264", "-preset", "ultrafast", "-g", "25", "-c:a", "aac",
		"-f", "hls", "-hls_time", "1", "-hls_list_size", "0", "-hls_segment_filename", filepath.Join(dir, "s%d.ts"),
		filepath.Join(dir, "index.m3u8"))
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	var files [][]byte
	for i := 0; ; i++ {
		b, err := os.ReadFile(filepath.Join(dir, fmt.Sprintf("s%d.ts", i)))
		if err != nil {
			break
		}
		files = append(files, b)
	}
	if len(files) < 3 {
		t.Fatalf("ffmpeg made %d segments", len(files))
	}
	start := time.Now()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		head := int64(time.Since(start)/time.Second) + 3
		switch {
		case r.URL.Path == "/live.m3u8":
			var b strings.Builder
			fmt.Fprintf(&b, "#EXTM3U\n#EXT-X-VERSION:3\n#EXT-X-TARGETDURATION:1\n#EXT-X-MEDIA-SEQUENCE:%d\n", max(head-3, 0))
			for n := max(head-3, 0); n <= head; n++ {
				if n > 0 && n%int64(len(files)) == 0 {
					b.WriteString("#EXT-X-DISCONTINUITY\n")
				}
				fmt.Fprintf(&b, "#EXTINF:1.000,\nseg%d.ts\n", n)
			}
			_, _ = w.Write([]byte(b.String()))
		case strings.HasPrefix(r.URL.Path, "/seg"):
			n, _ := strconv.ParseInt(strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/seg"), ".ts"), 10, 64)
			if n == missing || n > head {
				http.NotFound(w, r)
				return
			}
			_, _ = w.Write(files[n%int64(len(files))])
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv.URL + "/live.m3u8"
}

// A channel fed by the native reader: it plays, reports the reader in its status, and neither a missing segment
// nor the loop of the origin shows as lost packets on the input.
func TestNativeHLSInputInAService(t *testing.T) {
	src := liveOrigin(t, 6)
	out := freePort(t)
	svc := Service{
		ID: "hls", Name: "HLS", Enabled: true,
		Inputs:  []Input{{URL: src + "#native=1", TimeoutSec: 3}},
		Backup:  Backup{Mode: ModeActive, ReturnDelaySec: 1},
		Outputs: []Output{{URL: "udp://127.0.0.1:" + strconv.Itoa(out)}},
		Profile: stabilizer.Profile{
			ServiceID: 100, PMTPID: 4096, Name: "HLS", Provider: "Nodo",
			Streams: []stabilizer.OutStream{
				{PID: 256, Selector: stabilizer.Selector{Kind: ts.KindVideo}},
				{PID: 257, Selector: stabilizer.Selector{Kind: ts.KindAudio}},
			},
		},
	}
	if err := svc.Validate(media.Config{}); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	col := startCollector(t, ctx, out)
	rt, err := Start(ctx, svc, media.Config{}, quiet)
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Stop()

	var st Status
	waitFor(t, "the reader to pass the missing segment and the loop", 20*time.Second, func() bool {
		st = rt.Status()
		h := st.Inputs[0].HLS
		return h != nil && h.Segments >= 7 && h.Skipped >= 1
	})
	in := st.Inputs[0]
	if !in.Up || in.HLS.Engine != "native" || in.HLS.Discontinuities < 2 {
		t.Fatalf("%+v %+v (%s)", in, in.HLS, in.LastError)
	}
	if in.CCErrors != 0 {
		t.Fatalf("the input analyzer counted %d lost packets across the reader's discontinuities", in.CCErrors)
	}
	prog, _, packets := col.snapshot()
	if packets < 300 || prog == nil || len(prog.Streams) < 2 {
		t.Fatalf("output: %d packets, program %+v", packets, prog)
	}
	if strings.Contains(fmt.Sprint(in.HLS), "127.0.0.1") {
		t.Fatal("the status carries the address")
	}
}

func TestNativeOptionIsValidated(t *testing.T) {
	s := testService(1111, 2222, 3333)
	s.Inputs[0].URL = "https://cdn.example/live.m3u8#native=maybe"
	if err := s.Validate(media.Config{}); err == nil || !strings.Contains(err.Error(), "native") {
		t.Fatal(err)
	}
}
