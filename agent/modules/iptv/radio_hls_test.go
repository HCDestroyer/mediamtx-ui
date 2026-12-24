package iptv

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestHLSMasterPlaylistPicksWhatARadioPlays(t *testing.T) {
	base, _ := url.Parse("http://radio.example/live/master.m3u8")
	audioOnly := parseHLS(base, []byte(`#EXTM3U
#EXT-X-STREAM-INF:BANDWIDTH=48000,CODECS="mp4a.40.5"
low/index.m3u8
#EXT-X-STREAM-INF:BANDWIDTH=128000,CODECS="mp4a.40.2"
mid/index.m3u8
#EXT-X-STREAM-INF:BANDWIDTH=512000,CODECS="mp4a.40.2"
high/index.m3u8
`))
	if got := audioOnly.pick(); got != "http://radio.example/live/mid/index.m3u8" {
		t.Errorf("audio variants: %q", got)
	}
	video := parseHLS(base, []byte(`#EXTM3U
#EXT-X-MEDIA:TYPE=AUDIO,GROUP-ID="aud",NAME="English",URI="audio/en.m3u8"
#EXT-X-MEDIA:TYPE=AUDIO,GROUP-ID="aud",NAME="Español",DEFAULT=YES,URI="audio/es.m3u8"
#EXT-X-STREAM-INF:BANDWIDTH=2000000,CODECS="avc1.4d401f,mp4a.40.2",AUDIO="aud"
video.m3u8
`))
	if got := video.pick(); got != "http://radio.example/live/audio/es.m3u8" {
		t.Errorf("video with an audio rendition: %q", got)
	}
	media := parseHLS(base, []byte("#EXTM3U\n#EXT-X-TARGETDURATION:4\n#EXT-X-MEDIA-SEQUENCE:70\n#EXT-X-KEY:METHOD=NONE\n#EXTINF:4,\na.ts\n#EXTINF:4,\nhttp://cdn.example/b.ts\n"))
	if media.seq != 70 || media.target != 4*time.Second || media.key || len(media.segs) != 2 || media.segs[1] != "http://cdn.example/b.ts" {
		t.Errorf("media playlist: %+v", media)
	}
	if l := parseHLS(base, []byte("#EXTM3U\n#EXT-X-KEY:METHOD=AES-128,URI=\"k\"\n#EXTINF:4,\na.ts\n")); !l.key {
		t.Error("an encrypted playlist is not seen")
	}
	if a := hlsAttrs(`BANDWIDTH=1,CODECS="a, b",NAME=x`); a["CODECS"] != "a, b" || a["NAME"] != "x" || a["BANDWIDTH"] != "1" {
		t.Errorf("attributes: %v", a)
	}
}

func TestSkipID3(t *testing.T) {
	tag := []byte("ID3\x04\x00\x10\x00\x00\x00\x02ab3DI\x04\x00\x10\x00\x00\x00\x02")
	if got := skipID3(append(tag, 0xff, 0xf1)); !bytes.Equal(got, []byte{0xff, 0xf1}) {
		t.Errorf("tag with a footer: % x", got)
	}
	if got := skipID3([]byte{0xff, 0xfb}); !bytes.Equal(got, []byte{0xff, 0xfb}) {
		t.Errorf("no tag: % x", got)
	}
}

// A live playlist that moves: the radio starts at its live edge and then sends each new segment once, in order.
func TestHLSRadioFollowsALivePlaylist(t *testing.T) {
	var mu sync.Mutex
	first := 10 // the playlist's first segment; it moves by one on every playlist read after the first
	reads := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if r.URL.Path == "/live.m3u8" {
			if reads++; reads > 1 {
				first++
			}
			fmt.Fprintf(w, "#EXTM3U\n#EXT-X-TARGETDURATION:1\n#EXT-X-MEDIA-SEQUENCE:%d\n", first)
			for i := first; i < first+5; i++ {
				fmt.Fprintf(w, "#EXTINF:1,\ns%d.mp3\n", i)
			}
			return
		}
		var n int
		fmt.Sscanf(r.URL.Path, "/s%d.mp3", &n)
		_, _ = w.Write([]byte{0xff, 0xfb, byte(n)})
	}))
	defer srv.Close()
	u, _ := url.Parse(srv.URL + "/live.m3u8")
	body, _, err := hlsGet(t.Context(), u.String(), 1<<16)
	if err != nil {
		t.Fatal(err)
	}
	reads = 1
	h, err := openHLS(t.Context(), &hlsPlaylist{url: u, body: body})
	if err != nil {
		t.Fatal(err)
	}
	if h.ctype != "audio/mpeg" {
		t.Fatalf("type %q", h.ctype)
	}
	var got []byte
	buf := make([]byte, 3)
	for len(got) < 6*3 {
		n, err := io.ReadFull(h, buf)
		if err != nil {
			t.Fatal(err)
		}
		got = append(got, buf[n-1])
	}
	// The live edge of 10..14 is 12, 13, 14; then 15, 16, 17 as the playlist moves.
	if want := []byte{12, 13, 14, 15, 16, 17}; !bytes.Equal(got[:6], want) {
		t.Fatalf("segments % d, want % d", got[:6], want)
	}
}

func TestICYReaderTakesTitlesOut(t *testing.T) {
	meta := func(s string) []byte {
		b := []byte(s)
		n := (len(b) + 15) / 16
		return append([]byte{byte(n)}, append(b, make([]byte, n*16-len(b))...)...)
	}
	var in bytes.Buffer
	in.WriteString("abcd")
	in.Write(meta("StreamTitle='Los Tigres - Jefe de jefes';StreamUrl='';"))
	in.WriteString("efgh")
	in.WriteByte(0) // an empty block: the title stays
	in.WriteString("ijkl")
	in.Write(meta("StreamTitle='Caf\xe9 Tacvba - Eres';"))
	in.WriteString("mn")
	var titles []string
	r := newICYReader(&in, 4, func(t string, ok bool) {
		if ok {
			titles = append(titles, t)
		}
	})
	out, err := io.ReadAll(r)
	if err != nil || string(out) != "abcdefghijklmn" {
		t.Fatalf("audio %q %v", out, err)
	}
	if strings.Join(titles, "|") != "Los Tigres - Jefe de jefes|Café Tacvba - Eres" {
		t.Fatalf("titles %q", titles)
	}
	if s, ok := streamTitle([]byte("StreamTitle='It's a song';")); !ok || s != "It's a song" {
		t.Errorf("apostrophe: %q", s)
	}
}

// What a station plays reaches the TVs that hear it, and only while someone listens.
func TestRadioNowPlaying(t *testing.T) {
	const metaint = 1024
	block := []byte("StreamTitle='Grupo Bryndis - Te vi llorar';")
	stream := func(w io.Writer) {
		chunk := bytes.Repeat([]byte{0xff, 0xfb, 0x90, 0x64}, metaint/4)
		n := (len(block) + 15) / 16
		meta := append([]byte{byte(n)}, append(block, make([]byte, n*16-len(block))...)...)
		for range 8 {
			_, _ = w.Write(chunk)
			_, _ = w.Write(meta)
		}
	}
	gate := make(chan struct{})
	stations := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Icy-MetaData") != "1" {
			t.Error("the relay does not ask for titles")
		}
		w.Header().Set("Content-Type", "audio/mpeg")
		w.Header().Set("icy-metaint", fmt.Sprint(metaint))
		stream(w)
		w.(http.Flusher).Flush()
		<-gate // the station plays on until the test ends
	}))
	defer stations.Close()
	defer close(gate)

	m, _ := newModule(t)
	st, err := m.store.PutRadio(RadioStation{Name: "Radio Romántica", URL: stations.URL + "/live", Active: true})
	if err != nil {
		t.Fatal(err)
	}
	done := m.radio.listen(st.ID)
	in, err := openRadio(t.Context(), st.URL, func(s string) { m.radio.heard(st.ID, s) })
	if err != nil {
		t.Fatal(err)
	}
	defer in.close()
	if !in.titles {
		t.Fatal("the station's titles are not seen")
	}
	audioIn, err := io.ReadAll(io.LimitReader(in, 4*metaint))
	if err != nil || bytes.Contains(audioIn, []byte("StreamTitle")) {
		t.Fatalf("the title reached the audio: %v", err)
	}
	if got := m.radio.title(st.ID); got != "Grupo Bryndis - Te vi llorar" {
		t.Fatalf("title %q", got)
	}
	done()
	if got := m.radio.title(st.ID); got != "" {
		t.Fatalf("the title stays with nobody listening: %q", got)
	}
}
