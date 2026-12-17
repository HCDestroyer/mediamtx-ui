package hls

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"sort"
	"strings"
	"testing"
	"time"

	"nodo/agent/internal/ts"
)

// vbrSegment builds secs seconds of a variable-bitrate stream starting at stream time from: a PCR every 40 ms,
// 20 packets per interval and 300 in the first interval of every second (a large picture, as at a segment start).
func vbrSegment(from, secs float64) []byte {
	var b []byte
	for at := from; at < from+secs-1e-9; at += 0.04 {
		p := make([]byte, ts.PacketSize)
		p[0], p[1], p[2], p[3] = 0x47, 0x01, 0x00, 0x20
		p[4], p[5] = 183, 0x10
		base := uint64(at * 90000)
		p[6], p[7], p[8], p[9], p[10] = byte(base>>25), byte(base>>17), byte(base>>9), byte(base>>1), byte(base&1)<<7|0x7e
		b = append(b, p...)
		n := 20
		if int((at-from)*25+0.5)%25 == 0 {
			n = 300
		}
		for i := 0; i < n; i++ {
			d := make([]byte, ts.PacketSize)
			d[0], d[1], d[2], d[3] = 0x47, 0x01, 0x01, 0x10
			b = append(b, d...)
		}
	}
	return b
}

// lateness records, for every PCR delivered, wall time minus stream time (seconds), relative to the first.
func lateness(r *Reader, d time.Duration) []float64 {
	var lat []float64
	ctx, cancel := context.WithTimeout(context.Background(), d)
	defer cancel()
	_ = r.Run(ctx, func(b []byte) {
		now := float64(time.Now().UnixNano()) / 1e9
		for off := 0; off+ts.PacketSize <= len(b); off += ts.PacketSize {
			if pcr, ok := ts.PCR(b[off : off+ts.PacketSize]); ok {
				lat = append(lat, now-float64(pcr)/27e6)
			}
		}
	})
	for i := len(lat) - 1; i >= 0; i-- {
		lat[i] -= lat[0]
	}
	return lat
}

// A variable-bitrate segment must leave on its own clock, not spread evenly over its bytes: the large picture at
// its start would otherwise make every PCR after it hundreds of milliseconds late, at every segment.
func TestReaderPacesSegmentsByTheirClock(t *testing.T) {
	segs := [][]byte{vbrSegment(0, 1), vbrSegment(1, 1), vbrSegment(2, 1)}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		switch req.URL.Path {
		case "/v.m3u8":
			fmt.Fprint(w, "#EXTM3U\n#EXT-X-TARGETDURATION:1\n#EXT-X-MEDIA-SEQUENCE:0\n#EXTINF:1.0,\n0.ts\n#EXTINF:1.0,\n1.ts\n#EXTINF:1.0,\n2.ts\n#EXT-X-ENDLIST\n")
		default:
			var i int
			fmt.Sscanf(strings.TrimPrefix(req.URL.Path, "/"), "%d.ts", &i)
			w.Write(segs[i])
		}
	}))
	defer srv.Close()
	lat := lateness(New(Options{URL: srv.URL + "/v.m3u8"}), 4*time.Second)
	if len(lat) < 70 {
		t.Fatalf("only %d PCRs", len(lat))
	}
	worst := 0.0
	for _, l := range lat {
		worst = max(worst, l)
	}
	if worst > 0.03 {
		t.Fatalf("a PCR arrived %.0f ms after its time", worst*1000)
	}
}

// TestPaceJitter measures a real recording (HLS_JITTER_DIR with HLS_JITTER_LIST, default index.m3u8): how far the
// delivery strays from the stream's clock.
func TestPaceJitter(t *testing.T) {
	dir := os.Getenv("HLS_JITTER_DIR")
	if dir == "" {
		t.Skip("set HLS_JITTER_DIR to measure a recording")
	}
	list := os.Getenv("HLS_JITTER_LIST")
	if list == "" {
		list = "index.m3u8"
	}
	srv := httptest.NewServer(http.FileServer(http.Dir(dir)))
	defer srv.Close()
	lat := lateness(New(Options{URL: srv.URL + "/" + list}), 40*time.Second)
	if len(lat) == 0 {
		t.Fatal("no PCR")
	}
	sort.Float64s(lat)
	t.Logf("%d PCRs, ms after their time: min %.0f p50 %.0f p99 %.0f max %.0f", len(lat),
		lat[0]*1000, lat[len(lat)/2]*1000, lat[len(lat)*99/100]*1000, lat[len(lat)-1]*1000)
}
