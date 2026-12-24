package iptv

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

// audio is what the test stations play: enough bytes for the probe to call it audio.
var audio = bytes.Repeat([]byte{0xFF, 0xFB, 0x90, 0x64}, 2048)

// icyServer is an old SHOUTcast server: it answers "ICY 200 OK", not HTTP.
func icyServer(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				r := bufio.NewReader(c)
				for {
					line, err := r.ReadString('\n')
					if err != nil || line == "\r\n" {
						break
					}
				}
				_, _ = io.WriteString(c, "ICY 200 OK\r\nicy-name:Radio Vieja\r\nicy-br:64\r\ncontent-type:audio/mpeg\r\n\r\n")
				_, _ = c.Write(audio)
			}()
		}
	}()
	return "http://" + ln.Addr().String() + "/"
}

func TestRadioStationsReachTheirSubscribersThroughNodo(t *testing.T) {
	stations := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/stream":
			w.Header().Set("Content-Type", "audio/aac")
			_, _ = w.Write(audio)
		case "/listen.pls":
			w.Header().Set("Content-Type", "audio/x-scpls")
			_, _ = io.WriteString(w, "[playlist]\nNumberOfEntries=1\nFile1=/stream\nTitle1=Radio\n")
		case "/hls.m3u8":
			w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
			_, _ = io.WriteString(w, "#EXTM3U\n#EXT-X-TARGETDURATION:6\n#EXTINF:6,\nseg1.aac\n#EXTINF:6,\nseg2.aac\n#EXT-X-ENDLIST\n")
		case "/seg1.aac":
			// Packed audio starts with an ID3 tag (its time), which the TV must not get.
			_, _ = w.Write(append([]byte("ID3\x04\x00\x00\x00\x00\x00\x04time"), audio[:4096]...))
		case "/seg2.aac":
			_, _ = w.Write(audio[4096:])
		default:
			http.NotFound(w, r)
		}
	}))
	defer stations.Close()

	m, _ := newModule(t)
	sub := seed(t, m, 1)
	other, err := m.store.PutPackage(Package{Name: "Otro", Screens: 1, Active: true})
	if err != nil {
		t.Fatal(err)
	}

	// The panel's checks: a name and an http(s) address; packages that exist.
	for _, bad := range []RadioStation{{Name: "", URL: stations.URL + "/stream"}, {Name: "X", URL: "ftp://x/y"}, {Name: "X", URL: "radio"},
		{Name: "X", URL: "http://user:pw@x/"}, {Name: "X", URL: stations.URL, Packages: []int64{9999}}} {
		if _, err := m.store.PutRadio(bad); !errors.Is(err, ErrInvalid) {
			t.Fatalf("%+v accepted: %v", bad, err)
		}
	}
	plain, err := m.store.PutRadio(RadioStation{Name: "  Radio Uno ", URL: stations.URL + "/stream", Logo: "https://example.com/r.png", Genre: "Noticias", Active: true, Pos: 2})
	if err != nil || plain.Name != "Radio Uno" || len(plain.Packages) != 0 {
		t.Fatalf("%+v %v", plain, err)
	}
	pls, _ := m.store.PutRadio(RadioStation{Name: "Radio Dos", URL: stations.URL + "/listen.pls", Kids: true, Packages: []int64{sub.PackageID, sub.PackageID}, Active: true, Pos: 1})
	icy, _ := m.store.PutRadio(RadioStation{Name: "Radio Vieja", URL: icyServer(t), Active: true, Pos: 3})
	hls, _ := m.store.PutRadio(RadioStation{Name: "Radio HLS", URL: stations.URL + "/hls.m3u8", Active: true, Pos: 4})
	if _, err := m.store.PutRadio(RadioStation{Name: "Otro paquete", URL: stations.URL + "/stream", Packages: []int64{other.ID}, Active: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := m.store.PutRadio(RadioStation{Name: "Pausada", URL: stations.URL + "/stream"}); err != nil {
		t.Fatal(err)
	}
	if len(pls.Packages) != 1 {
		t.Fatalf("packages %+v", pls.Packages)
	}

	// The panel's «Probar».
	if p := m.probeStream(t.Context(), plain.URL); !p.OK || p.Format != "audio/aac" {
		t.Fatalf("plain %+v", p)
	}
	if p := m.probeStream(t.Context(), pls.URL); !p.OK {
		t.Fatalf("pls %+v", p)
	}
	if p := m.probeStream(t.Context(), icy.URL); !p.OK || p.Name != "Radio Vieja" || p.Bitrate != 64 {
		t.Fatalf("icy %+v", p)
	}
	if p := m.probeStream(t.Context(), hls.URL); !p.OK || !p.HLS || p.Format != "audio/mpeg" {
		t.Fatalf("hls %+v", p)
	}
	if p := m.probeStream(t.Context(), stations.URL+"/nada"); p.OK || p.Code != "http" || p.Detail != "404" {
		t.Fatalf("404 %+v", p)
	}

	// A device of the subscriber: before it is enabled it gets no stations.
	a := &app{t: t, h: m.Handler(), ip: "10.20.0.8"}
	st := a.status(a.do(http.MethodPost, "/nodo/v1/equipos", Registration{MAC: "aa-bb-cc-00-00-71", Kind: "webos", Tests: map[string]bool{"hls": true}}))
	a.token = st.Token
	radios := func() []TVRadio {
		t.Helper()
		var out struct{ Radios []TVRadio }
		w := a.do(http.MethodGet, "/nodo/v1/radios", nil)
		if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &out) != nil {
			t.Fatalf("radios: %d %s", w.Code, w.Body.String())
		}
		return out.Radios
	}
	if got := radios(); len(got) != 0 {
		t.Fatalf("pending device hears %+v", got)
	}
	if _, err := m.store.Configure(st.ID, DeviceConfig{SubscriberID: sub.ID}); err != nil {
		t.Fatal(err)
	}
	got := radios()
	var names []string
	for _, r := range got {
		names = append(names, r.Name)
		if strings.Contains(r.URL, stations.URL) || !strings.Contains(r.URL, "/nodo/v1/radio/t") {
			t.Fatalf("the station's address reached the TV: %s", r.URL)
		}
	}
	// In their order, only the active ones of the subscriber's package or of every package.
	if strings.Join(names, ",") != "Radio Dos,Radio Uno,Radio Vieja,Radio HLS" || !got[0].Kids || got[1].Logo != "https://example.com/r.png" || got[0].Key != fmt.Sprintf("radio:%d", pls.ID) {
		t.Fatalf("%+v", got)
	}

	// Listening goes through Nodo: plain, through the playlist, and from the old SHOUTcast server.
	listen := func(r TVRadio) *httptest.ResponseRecorder {
		t.Helper()
		u, _ := url.Parse(r.URL)
		return a.do(http.MethodGet, u.Path, nil)
	}
	for i, wantType := range []string{"audio/aac", "audio/aac", "audio/mpeg"} {
		w := listen(got[[]int{1, 0, 2}[i]])
		if w.Code != http.StatusOK || w.Header().Get("Content-Type") != wantType || !bytes.Equal(w.Body.Bytes(), audio) {
			t.Fatalf("station %d: %d %q %d bytes", i, w.Code, w.Header().Get("Content-Type"), w.Body.Len())
		}
	}
	if m.radio.get(pls.ID) != stations.URL+"/stream" {
		t.Fatalf("the playlist's stream is not remembered: %q", m.radio.get(pls.ID))
	}
	if w := listen(got[3]); w.Code != http.StatusOK || w.Header().Get("Content-Type") != "audio/mpeg" || !bytes.Equal(w.Body.Bytes(), audio) {
		t.Fatalf("hls station: %d %q %d bytes", w.Code, w.Header().Get("Content-Type"), w.Body.Len())
	}
	// Another package's station, a bad ticket, and a cut account.
	if w := a.do(http.MethodGet, strings.Replace(mustPath(got[1].URL), fmt.Sprint(plain.ID), "99", 1), nil); w.Code != http.StatusNotFound {
		t.Fatalf("unknown station: %d", w.Code)
	}
	if w := a.do(http.MethodGet, fmt.Sprintf("/nodo/v1/radio/tmalo/%d", plain.ID), nil); w.Code != http.StatusUnauthorized {
		t.Fatalf("bad ticket: %d", w.Code)
	}
	sub.State = StateCut
	if _, err := m.store.UpdateSubscriber(sub); err != nil {
		t.Fatal(err)
	}
	if w := listen(got[1]); w.Code != http.StatusForbidden {
		t.Fatalf("cut account listens: %d", w.Code)
	}
	if got := radios(); len(got) != 0 {
		t.Fatalf("cut account lists %+v", got)
	}

	// The panel lists, changes and deletes.
	if err := m.store.DeleteRadio(hls.ID); err != nil {
		t.Fatal(err)
	}
	if err := m.store.DeleteRadio(hls.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("deleted twice: %v", err)
	}
	if _, err := m.store.PutRadio(RadioStation{ID: 9999, Name: "X", URL: stations.URL}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("changed a missing one: %v", err)
	}
}

func mustPath(raw string) string {
	u, _ := url.Parse(raw)
	return u.Path
}

func TestPlaylistStream(t *testing.T) {
	base, _ := url.Parse("http://radio.example/dir/listen.m3u")
	for in, want := range map[string]string{
		"#EXTM3U\n#EXTINF:-1,Radio\nhttp://s.example:8000/live\n": "http://s.example:8000/live",
		"[playlist]\nFile1=stream.mp3\n":                          "http://radio.example/dir/stream.mp3",
		"\n\nhttps://s.example/a.aac\nhttp://s.example/b\n":       "https://s.example/a.aac",
	} {
		if got, err := playlistStream(base, strings.NewReader(in)); err != nil || got != want {
			t.Errorf("%q: %q %v", in, got, err)
		}
	}
	if _, err := playlistStream(base, strings.NewReader("[playlist]\nNumberOfEntries=0\n")); !errors.Is(err, errRadioPlaylist) {
		t.Errorf("empty: %v", err)
	}
}
