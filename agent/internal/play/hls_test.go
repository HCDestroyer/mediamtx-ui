package play

import (
	"bufio"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"nodo/agent/internal/testutil"
	"nodo/agent/internal/ts"
)

// fakeClock advances one millisecond per call, so a stream fed at once still has time in it.
func fakeClock() func() time.Time {
	var n atomic.Int64
	start := time.Unix(10_000, 0)
	return func() time.Time { return start.Add(time.Duration(n.Add(1)) * time.Millisecond) }
}

func TestSegmentsStartAtKeyframesWithTheTables(t *testing.T) {
	data := testutil.MakeTS(t, 256, []string{"spa"}, 14) // keyframe every second
	s := newHLSSession("c", nil, fakeClock())
	s.feed(data)
	if len(s.segs) < 2 {
		t.Fatalf("%d segments from 14 s", len(s.segs))
	}
	for _, g := range s.segs {
		// Every segment ends at the first keyframe after hlsTarget: here, one picture group.
		want := hlsTarget
		if g.dur < want.Seconds()-0.05 || g.dur > want.Seconds()+1.1 {
			t.Errorf("segment %d lasts %.2f s", g.seq, g.dur)
		}
		if len(g.data)%ts.PacketSize != 0 || ts.PID(g.data) != ts.PIDPAT || ts.PID(g.data[ts.PacketSize:]) != s.pmtPID {
			t.Fatalf("segment %d must start with PAT and PMT", g.seq)
		}
		// The first packet of the video in the segment starts a keyframe.
		for off := 0; off < len(g.data); off += ts.PacketSize {
			p := g.data[off : off+ts.PacketSize]
			if ts.PID(p) == s.videoPID {
				if !ts.PUSI(p) || !ts.RandomAccess(p) {
					t.Fatalf("segment %d does not start at a keyframe", g.seq)
				}
				break
			}
		}
	}
	text, ok := s.playlist("", "")
	if !ok || !(strings.Contains(text, "#EXT-X-TARGETDURATION:1\n") || strings.Contains(text, "#EXT-X-TARGETDURATION:2\n")) || !strings.Contains(text, "#EXTINF:1.000,\n") {
		t.Fatalf("playlist:\n%s", text)
	}
	if s.segs[1].seq != s.segs[0].seq+1 || s.segs[0].seq != 10_000 {
		t.Fatal("sequence numbers must follow each other and start from the clock")
	}
}

func TestOnlyTheLastSegmentsAreKept(t *testing.T) {
	s := newHLSSession("c", nil, time.Now)
	for i := 0; i < 12; i++ {
		s.add(hlsSegment{seq: uint64(i), dur: 4, data: []byte{1}})
	}
	// Kept: the last 32 s (8 segments of 4 s); listed: the last 24 s (6).
	if len(s.segs) != 8 || s.segs[0].seq != 4 {
		t.Fatalf("kept %d from %d", len(s.segs), s.segs[0].seq)
	}
	text, _ := s.playlist("x/", "?token=a")
	if strings.Count(text, "#EXTINF") != 6 || !strings.Contains(text, "#EXT-X-MEDIA-SEQUENCE:6\n") || !strings.Contains(text, "\nx/11.ts?token=a\n") {
		t.Fatalf("playlist:\n%s", text)
	}
	if _, ok := s.segment(5); !ok {
		t.Fatal("a segment just out of the playlist must still be served")
	}
}

func TestParseHLSPath(t *testing.T) {
	for in, want := range map[string]string{
		"cine/index.m3u8": "cine playlist 0", "cine.m3u8": "cine playlist 0", "cine/1700000001.ts": "cine segment 1700000001",
		"cine": "  0", "cine.ts": "  0", "cine/x.ts": "  0", "a/b/index.m3u8": "  0",
	} {
		id, kind, seq := parseHLSPath(in)
		if got := strings.Join([]string{id, kind, strconv.FormatUint(seq, 10)}, " "); got != want {
			t.Errorf("%s: %q, want %q", in, got, want)
		}
	}
}


// publish feeds the stream to the channel's viewers at a pace the hub keeps up with.
func publish(fs *fakeStreams, data []byte) {
	const chunk = 64 * ts.PacketSize
	for off := 0; off < len(data); off += chunk {
		end := min(off+chunk, len(data))
		fs.hub.Publish(append([]byte(nil), data[off:end]...))
		time.Sleep(200 * time.Microsecond)
	}
}

func TestHLSOverHTTP(t *testing.T) {
	data := testutil.MakeTS(t, 256, []string{"spa"}, 14)
	srv, h, fs, saved := setup(t, Config{Enabled: true, RequireAuth: true, Users: []User{{Name: "ana"}}})
	token := saved.Users[0].Token

	type answer struct {
		resp *http.Response
		body string
	}
	got := make(chan answer, 1)
	go func() {
		resp, err := http.Get(srv.URL + "/play/deportes-hd/index.m3u8?token=" + token)
		if err != nil {
			got <- answer{}
			return
		}
		b, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		got <- answer{resp, string(b)}
	}()
	deadline := time.Now().Add(5 * time.Second)
	for fs.hub.Viewers() == 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	go publish(fs, data)
	a := <-got
	if a.resp == nil || a.resp.StatusCode != 200 || a.resp.Header.Get("Content-Type") != "application/vnd.apple.mpegurl" {
		t.Fatalf("playlist: %+v %q", a.resp, a.body)
	}
	var segURI string
	sc := bufio.NewScanner(strings.NewReader(a.body))
	for sc.Scan() {
		if line := sc.Text(); line != "" && !strings.HasPrefix(line, "#") {
			segURI = line
			break
		}
	}
	if !strings.HasSuffix(segURI, ".ts?token="+token) || strings.Contains(segURI, "/") {
		t.Fatalf("segment URI %q", segURI)
	}
	resp, body := get(t, srv.URL+"/play/deportes-hd/"+segURI)
	if resp.StatusCode != 200 || resp.Header.Get("Content-Type") != "video/mp2t" || len(body) < ts.PacketSize || body[0] != ts.SyncByte {
		t.Fatalf("segment: %d %s, %d bytes", resp.StatusCode, resp.Header.Get("Content-Type"), len(body))
	}
	// Without the token nothing is served.
	if resp, _ := get(t, srv.URL+"/play/deportes-hd/"+strings.Split(segURI, "?")[0]); resp.StatusCode != 401 {
		t.Fatalf("segment without token: %d", resp.StatusCode)
	}
	// /play/<id>.m3u8 answers the same playlist, with segment URIs under the channel.
	if _, body := get(t, srv.URL+"/play/deportes-hd.m3u8?token="+token); !strings.Contains(body, "\ndeportes-hd/") {
		t.Fatalf("playlist at /play/<id>.m3u8:\n%s", body)
	}
	// The viewer shows in the list once, however many requests it made.
	n := 0
	for _, c := range h.Clients() {
		if c.Service == "deportes-hd" && c.User == "ana" {
			n++
			if c.Bytes == 0 {
				t.Fatal("the bytes of the segments must be counted")
			}
		}
	}
	if n != 1 {
		t.Fatalf("%d viewers listed for one HLS player", n)
	}
	// A segment that does not exist.
	if resp, _ := get(t, srv.URL+"/play/deportes-hd/1.ts?token="+token); resp.StatusCode != 404 {
		t.Fatalf("unknown segment: %d", resp.StatusCode)
	}
	// Idle sessions and viewers go away.
	h.now = func() time.Time { return time.Now().Add(2 * hlsIdle) }
	h.reapHLS()
	h.mu.Lock()
	left := len(h.hls) + len(h.hlsViewers)
	h.mu.Unlock()
	if left != 0 || fs.hub.Viewers() != 0 {
		t.Fatal("an idle HLS session must end and unsubscribe")
	}
}

func TestHLSOfHiddenOrStoppedChannels(t *testing.T) {
	srv, _, _, _ := setup(t, Config{Enabled: true})
	for path, want := range map[string]int{
		"/play/oculto/index.m3u8": 404, "/play/nadie/index.m3u8": 404, "/play/parado/index.m3u8": 503, "/play/oculto/5.ts": 404,
	} {
		if resp, _ := get(t, srv.URL+path); resp.StatusCode != want {
			t.Errorf("%s: %d, want %d", path, resp.StatusCode, want)
		}
	}
}

func TestHLSChannelList(t *testing.T) {
	srv, _, _, _ := setup(t, Config{Enabled: true})
	resp, body := get(t, srv.URL+"/play/playlist-hls.m3u8")
	host := strings.TrimPrefix(srv.URL, "http://")
	if !strings.Contains(body, "http://"+host+"/play/deportes-hd/index.m3u8\n") || !strings.Contains(resp.Header.Get("Content-Disposition"), "nodo-hls.m3u8") {
		t.Fatalf("HLS channel list:\n%s", body)
	}
	if _, plain := get(t, srv.URL+"/play/playlist.m3u"); strings.Contains(plain, "index.m3u8") {
		t.Fatal("the plain list keeps the continuous MPEG-TS links")
	}
}

// The continuous stream goes out raw, without chunked transfer encoding: some IPTV clients cannot read chunks.
func TestStreamIsNotChunked(t *testing.T) {
	srv, _, fs, _ := setup(t, Config{Enabled: true})
	conn, err := net.Dial("tcp", strings.TrimPrefix(srv.URL, "http://"))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	conn.Write([]byte("GET /play/deportes-hd HTTP/1.1\r\nHost: x\r\nUser-Agent: Streamer 26.12\r\n\r\n"))
	deadline := time.Now().Add(3 * time.Second)
	for fs.hub.Viewers() == 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	fs.hub.Publish([]byte{ts.SyncByte, 1, 2, 3})
	conn.SetReadDeadline(time.Now().Add(3 * time.Second))
	r := bufio.NewReader(conn)
	head := ""
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			t.Fatal(err)
		}
		if line == "\r\n" {
			break
		}
		head += line
	}
	if strings.Contains(strings.ToLower(head), "chunked") {
		t.Fatalf("chunked response:\n%s", head)
	}
	b := make([]byte, 4)
	if _, err := io.ReadFull(r, b); err != nil || b[0] != ts.SyncByte {
		t.Fatalf("the body must start with the TS packet itself, got % x", b)
	}
}
