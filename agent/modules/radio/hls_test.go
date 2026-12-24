package radio

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"io"
	"log/slog"
	"regexp"
	"strings"
	"testing"
	"time"
)

// tagSize is how long the ID3 tag at the start of a segment is, checked.
func tagSize(t *testing.T, b []byte) int {
	t.Helper()
	if len(b) < 10 || string(b[:3]) != "ID3" {
		t.Fatalf("no tag: % x", b[:min(len(b), 16)])
	}
	return 10 + int(b[6])<<21 + int(b[7])<<14 + int(b[8])<<7 + int(b[9])
}

func newTestMount() (*mount, *feeder, func(data []byte)) {
	mt := newMount("live", slog.New(slog.NewTextHandler(io.Discard, nil)))
	f := &feeder{name: "a", since: time.Now()}
	mt.addFeeder(f)
	return mt, f, func(data []byte) {
		fr := newFramer("")
		var b batch
		fr.push(data, b.add)
		b.format = fr.format
		mt.writeBatch(f, &b)
	}
}

// TestHLSSegments: together the segments are the station's audio, whole and once, and their times follow each other.
func TestHLSSegments(t *testing.T) {
	mt, f, write := newTestMount()
	start, stopped := time.Now(), time.Duration(0)
	mt.hls.now = func() time.Time { return start.Add(mt.t + stopped) }
	var sent []byte
	for i := range 90 { // about 70 s
		b := mp3Frames(byte(i+1), 30)
		sent = append(sent, b...)
		write(b)
		if i == 45 {
			mt.setTitle(f, "Artista - Canción")
		}
	}
	if len(mt.hls.segs) != hlsKept {
		t.Fatalf("%d segments kept", len(mt.hls.segs))
	}
	first := mt.hls.segs[0]
	var got []byte
	for i, s := range mt.hls.segs {
		sg, data := mt.segmentData(s.seq)
		if sg != s || data == nil {
			t.Fatalf("segment %d is gone", i)
		}
		n := tagSize(t, data)
		owner := "com.apple.streaming.transportStreamTimestamp\x00"
		at := bytes.Index(data[:n], []byte(owner))
		ticks := binary.BigEndian.Uint64(data[at+len(owner):])
		if at < 0 || ticks != uint64(s.at.UnixMicro())*9/100%(1<<33) || s.dur < hlsTarget || s.dur > hlsTarget+200*time.Millisecond {
			t.Fatalf("segment %d at %d ticks, %v long from %v", i, ticks, s.dur, s.t)
		}
		if i > 0 && !s.at.Equal(mt.hls.segs[i-1].at.Add(mt.hls.segs[i-1].dur)) {
			t.Fatalf("segment %d does not follow the one before", i)
		}
		if hasTitle := bytes.Contains(data[:n], []byte("Canción")); hasTitle != (s.title != "") {
			t.Fatalf("segment %d title %q", i, s.title)
		}
		got = append(got, data[n:]...)
	}
	if !bytes.Equal(got, sent[first.off:int(first.off)+len(got)]) {
		t.Fatal("the segments are not the audio")
	}
	list, _ := mt.hlsPlaylist()
	if strings.Count(list, "#EXTINF") != hlsList || strings.Contains(list, "DISCONTINUITY") ||
		!strings.Contains(list, fmt.Sprintf("#EXT-X-MEDIA-SEQUENCE:%d\n", mt.hls.segs[hlsKept-hlsList].seq)) || !strings.Contains(list, "#EXT-X-TARGETDURATION:6\n") {
		t.Fatalf("playlist\n%s", list)
	}

	// Another format starts a segment of its own, marked; the count goes on when the mark leaves the list.
	var aac []byte
	for range 1000 {
		aac = append(aac, adtsFrame(300, 7)...)
	}
	write(aac[:len(aac)*3/4])
	list, _ = mt.hlsPlaylist()
	if strings.Count(list, "#EXT-X-DISCONTINUITY\n") != 1 || !strings.Contains(list, ".mp3\n") || !strings.Contains(list, ".aac\n") {
		t.Fatalf("after a change of format\n%s", list)
	}
	write(aac)
	write(aac)
	list, _ = mt.hlsPlaylist()
	if strings.Contains(list, "#EXT-X-DISCONTINUITY\n") || !strings.Contains(list, "#EXT-X-DISCONTINUITY-SEQUENCE:1\n") {
		t.Fatalf("later\n%s", list)
	}
	// A stop is marked too: the time jumps.
	stopped = time.Minute
	write(aac)
	list, _ = mt.hlsPlaylist()
	if strings.Count(list, "#EXT-X-DISCONTINUITY\n") != 1 {
		t.Fatalf("after a stop\n%s", list)
	}
	if s, data := mt.segmentData(first.seq); s != nil || data != nil {
		t.Fatal("an old segment is still served")
	}
}

func TestHLSPlayers(t *testing.T) {
	s := newSuite(t)
	st := s.station("live", Input{ID: "main", Name: "Estudio", Password: "password-1"})
	addr, _ := s.addrs()
	base := "http://" + addr
	if code, _, _ := fetchPage(t, base+listenPath(st)+".m3u8"); code != 404 {
		t.Fatalf("off the air: %d", code)
	}
	src := startSource(t, addr, "live", "password-1", 1)
	defer src.close()
	var master string
	for end := time.Now().Add(6 * time.Second); time.Now().Before(end) && !strings.HasPrefix(master, "#EXTM3U"); time.Sleep(50 * time.Millisecond) {
		_, _, master = fetchPage(t, base+listenPath(st)+".m3u8")
	}
	m := regexp.MustCompile(`BANDWIDTH=(\d+),AVERAGE-BANDWIDTH=\d+,CODECS="mp4a.40.34"\n(\S+)\n`).FindStringSubmatch(master)
	if m == nil {
		t.Fatalf("main playlist\n%s", master)
	}
	if _, _, again := fetchPage(t, base+listenPath(st)+".m3u8"); again == master {
		t.Fatal("two players got the same address")
	}
	if _, _, mine := fetchPage(t, base+listenPath(st)+".m3u8?s=whoiwasbefore"); !strings.Contains(mine, "hls.m3u8?s=whoiwasbefore\n") {
		t.Fatalf("a player that comes back\n%s", mine)
	}
	if n := s.live("live").Listeners; n != 0 {
		t.Fatalf("%d listeners before anyone plays", n)
	}
	code, h, list := fetchPage(t, base+"/"+m[2])
	if code != 200 || h.Get("Content-Type") != "application/vnd.apple.mpegurl" || h.Get("Cache-Control") != "no-store" {
		t.Fatalf("playlist %d %v\n%s", code, h, list)
	}
	fetchPage(t, base+"/"+m[2])
	if v := s.live("live"); v.Listeners != 1 || v.Sessions != 1 || s.m.srv.live.Load() != 1 {
		t.Fatalf("one player asking twice: %+v", v)
	}
	lines := strings.Split(strings.TrimSpace(list), "\n")
	code, h, data := fetchPage(t, base+listenPath(st)+"/"+lines[len(lines)-1])
	if code != 200 || h.Get("Content-Type") != "audio/mpeg" || !strings.Contains(h.Get("Cache-Control"), "max-age") || !strings.HasPrefix(data, "ID3") {
		t.Fatalf("segment %d %v", code, h)
	}
	for _, p := range []string{"/1.mp3", "/x.mp3", "/", "/hls", "/" + strings.Replace(lines[len(lines)-1], "mp3", "aac", 1)} {
		if code, _, _ := fetchPage(t, base+listenPath(st)+p); code != 404 {
			t.Errorf("%s: %d", p, code)
		}
	}

	// The limits count these listeners too, and those who stop asking leave.
	st.MaxListeners = 1
	if code := s.call("PUT", "/api/v1/radio/stations/live", st, nil); code != 200 {
		t.Fatalf("limit: %d", code)
	}
	if code, _, _ := fetchPage(t, base+listenPath(st)+"/hls.m3u8?s=someone1"); code != 503 {
		t.Fatalf("over the limit: %d", code)
	}
	if code, _, _ := fetchPage(t, base+"/"+m[2]); code != 200 {
		t.Fatalf("who was already in: %d", code)
	}
	s.m.srv.dropHLS(time.Now().Add(time.Second))
	if v := s.live("live"); v.Listeners != 0 || s.m.srv.live.Load() != 0 || len(s.m.srv.hls.addr) != 0 {
		t.Fatalf("after leaving: %+v", v)
	}
}
