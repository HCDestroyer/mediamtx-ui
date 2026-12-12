package hls

import (
	"errors"
	"net/url"
	"strings"
	"testing"
)

func mustURL(t testing.TB, s string) *url.URL {
	t.Helper()
	u, err := url.Parse(s)
	if err != nil {
		t.Fatal(err)
	}
	return u
}

func TestParseMediaBasics(t *testing.T) {
	text := "\ufeff#EXTM3U\r\n#EXT-X-VERSION:3\r\n#EXT-X-TARGETDURATION:6\r\n#EXT-X-MEDIA-SEQUENCE:100\r\n" +
		"#EXT-X-DISCONTINUITY-SEQUENCE:7\r\n#EXT-X-PROGRAM-DATE-TIME:2026-01-01T00:00:00Z\r\n#EXT-X-UNKNOWN-TAG:x\r\n" +
		"#EXTINF:6.006,title\r\nseg100.ts?tok=a\r\n\r\n#EXT-X-DISCONTINUITY\r\n#EXTINF:5.5,\r\n/abs/seg101.ts\r\n" +
		"#EXTINF:6,\r\nhttps://cdn.example/seg102.ts\r\n"
	p, err := ParseMedia(text, mustURL(t, "http://h.example/live/index.m3u8?tok=a"))
	if err != nil {
		t.Fatal(err)
	}
	if p.TargetDuration != 6 || p.MediaSequence != 100 || p.DiscSequence != 7 || p.Ended || len(p.Segments) != 3 {
		t.Fatalf("%+v", p)
	}
	want := []Segment{
		{Seq: 100, URI: "http://h.example/live/seg100.ts?tok=a", Duration: 6.006},
		{Seq: 101, URI: "http://h.example/abs/seg101.ts", Duration: 5.5, Discontinuity: true},
		{Seq: 102, URI: "https://cdn.example/seg102.ts", Duration: 6},
	}
	for i, s := range p.Segments {
		if s != want[i] {
			t.Fatalf("segment %d: %+v, want %+v", i, s, want[i])
		}
	}
	if p.Last() != 102 {
		t.Fatal(p.Last())
	}
}

func TestParseMediaEndedAndByteRange(t *testing.T) {
	text := "#EXTM3U\n#EXT-X-TARGETDURATION:4\n#EXT-X-PLAYLIST-TYPE:VOD\n" +
		"#EXTINF:4,\n#EXT-X-BYTERANGE:1000@0\nall.ts\n#EXTINF:4,\n#EXT-X-BYTERANGE:500\nall.ts\n#EXTINF:4,\n#EXT-X-BYTERANGE:200@5000\nall.ts\n"
	p, err := ParseMedia(text, mustURL(t, "http://h/x.m3u8"))
	if err != nil {
		t.Fatal(err)
	}
	if !p.Ended || p.MediaSequence != 0 {
		t.Fatalf("%+v", p)
	}
	got := [][2]int64{}
	for _, s := range p.Segments {
		got = append(got, [2]int64{s.Offset, s.Length})
	}
	if want := [][2]int64{{0, 1000}, {1000, 500}, {5000, 200}}; len(got) != 3 || got[0] != want[0] || got[1] != want[1] || got[2] != want[2] {
		t.Fatal(got)
	}
}

func TestParseMediaMissingTargetDuration(t *testing.T) {
	p, err := ParseMedia("#EXTM3U\n#EXTINF:3.2,\na.ts\n#EXTINF:4.1,\nb.ts\n", mustURL(t, "http://h/x.m3u8"))
	if err != nil || p.TargetDuration != 4.1 {
		t.Fatal(p, err)
	}
}

func TestParseMediaUnsupported(t *testing.T) {
	for name, text := range map[string]string{
		"map":        "#EXTM3U\n#EXT-X-TARGETDURATION:4\n#EXT-X-MAP:URI=\"init.mp4\"\n#EXTINF:4,\na.m4s\n",
		"m4s":        "#EXTM3U\n#EXT-X-TARGETDURATION:4\n#EXTINF:4,\na.m4s?x=1\n",
		"aes":        "#EXTM3U\n#EXT-X-TARGETDURATION:4\n#EXT-X-KEY:METHOD=AES-128,URI=\"https://k/key?token=SECRET\"\n#EXTINF:4,\na.ts\n",
		"sample-aes": "#EXTM3U\n#EXT-X-TARGETDURATION:4\n#EXT-X-KEY:METHOD=SAMPLE-AES,URI=\"skd://x\"\n#EXTINF:4,\na.ts\n",
		"ll-hls":     "#EXTM3U\n#EXT-X-TARGETDURATION:4\n#EXT-X-PART-INF:PART-TARGET=1\n#EXTINF:4,\na.ts\n",
		"preload":    "#EXTM3U\n#EXT-X-TARGETDURATION:4\n#EXTINF:4,\na.ts\n#EXT-X-PRELOAD-HINT:TYPE=PART,URI=\"b.ts\"\n",
	} {
		_, err := ParseMedia(text, mustURL(t, "http://h/x.m3u8"))
		if !errors.Is(err, ErrUnsupported) {
			t.Fatalf("%s: %v", name, err)
		}
		if strings.Contains(err.Error(), "SECRET") || strings.Contains(err.Error(), "http") {
			t.Fatalf("%s: message leaks the playlist: %v", name, err)
		}
	}
	// METHOD=NONE is a plain playlist.
	if _, err := ParseMedia("#EXTM3U\n#EXT-X-KEY:METHOD=NONE\n#EXTINF:4,\na.ts\n", mustURL(t, "http://h/x.m3u8")); err != nil {
		t.Fatal(err)
	}
}

func TestParseMediaRefusesBadInput(t *testing.T) {
	for name, text := range map[string]string{
		"html":        "<html>403 Forbidden</html>",
		"empty":       "",
		"master":      "#EXTM3U\n#EXT-X-STREAM-INF:BANDWIDTH=1\nlow.m3u8\n",
		"bad extinf":  "#EXTM3U\n#EXTINF:abc,\na.ts\n",
		"neg extinf":  "#EXTM3U\n#EXTINF:-1,\na.ts\n",
		"bad target":  "#EXTM3U\n#EXT-X-TARGETDURATION:0\n#EXTINF:1,\na.ts\n",
		"bad seq":     "#EXTM3U\n#EXT-X-MEDIA-SEQUENCE:-4\n#EXTINF:1,\na.ts\n",
		"scheme":      "#EXTM3U\n#EXTINF:1,\nfile:///etc/passwd\n",
		"ended empty": "#EXTM3U\n#EXT-X-ENDLIST\n",
		"range":       "#EXTM3U\n#EXTINF:1,\n#EXT-X-BYTERANGE:10\na.ts\n",
		"long uri":    "#EXTM3U\n#EXTINF:1,\n" + strings.Repeat("a", maxURILen+1) + ".ts\n",
	} {
		_, err := ParseMedia(text, mustURL(t, "http://h/x.m3u8"))
		if KindOf(err) != KindBadPlaylist {
			t.Fatalf("%s: %v", name, err)
		}
	}
}

func TestParseMediaLimits(t *testing.T) {
	var b strings.Builder
	b.WriteString("#EXTM3U\n#EXT-X-TARGETDURATION:1\n")
	for i := 0; i <= maxSegments; i++ {
		b.WriteString("#EXTINF:1,\ns.ts\n")
	}
	if _, err := ParseMedia(b.String(), mustURL(t, "http://h/x.m3u8")); KindOf(err) != KindBadPlaylist {
		t.Fatal(err)
	}
	if _, err := ParseMedia("#EXTM3U\n"+strings.Repeat("#", maxPlaylistBytes), mustURL(t, "http://h/x.m3u8")); KindOf(err) != KindBadPlaylist {
		t.Fatal(err)
	}
}

func TestAttrValue(t *testing.T) {
	list := `METHOD=AES-128,URI="https://k/a,b",IV=0x01`
	if attrValue(list, "METHOD") != "AES-128" || attrValue(list, "URI") != "https://k/a,b" || attrValue(list, "IV") != "0x01" || attrValue(list, "X") != "" {
		t.Fatal("attrValue")
	}
}

// FuzzParseMedia: no panic, limits respected, sequence numbers consecutive, every address absolute http(s).
func FuzzParseMedia(f *testing.F) {
	for _, s := range []string{
		"#EXTM3U\n#EXT-X-TARGETDURATION:6\n#EXT-X-MEDIA-SEQUENCE:5\n#EXTINF:6,\na.ts\n#EXT-X-DISCONTINUITY\n#EXTINF:6,\nb.ts\n",
		"#EXTM3U\n#EXTINF:4,\n#EXT-X-BYTERANGE:1000@0\nall.ts\n#EXTINF:4,\n#EXT-X-BYTERANGE:500\nall.ts\n#EXT-X-ENDLIST\n",
		"#EXTM3U\n#EXT-X-KEY:METHOD=AES-128,URI=\"k\"\n#EXTINF:1,\na.ts\n",
		"#EXTM3U\r\n#EXTINF:1,\r\n../../x.ts\r\n",
	} {
		f.Add(s)
	}
	base, _ := url.Parse("http://h.example/a/b/index.m3u8")
	f.Fuzz(func(t *testing.T, text string) {
		p, err := ParseMedia(text, base)
		if err != nil {
			if KindOf(err) == "" {
				t.Fatalf("untyped error %v", err)
			}
			return
		}
		if len(p.Segments) > maxSegments || p.TargetDuration <= 0 {
			t.Fatalf("%+v", p)
		}
		for i, s := range p.Segments {
			if s.Seq != p.MediaSequence+int64(i) || s.Length < 0 || s.Offset < 0 {
				t.Fatalf("%+v", s)
			}
			u, err := url.Parse(s.URI)
			if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
				t.Fatalf("address %q", s.URI)
			}
		}
	})
}
