package playout

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestHlsSong(t *testing.T) {
	for in, want := range map[string]string{
		"9.9,":                              "",
		"9.9,no desc":                       "",
		"9.9,segmento_0012":                 "",
		"9.9,Artista - Canción":             "Artista - Canción",
		`10,title="Canción",artist="Uno"`:   "Uno - Canción",
		`10,title="Las noticias",artist=""`: "Las noticias",
		"9.9, - ":                           "",
	} {
		if got := hlsSong(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
	l := parseHLS("http://radio.example/a.m3u8", []byte("#EXTM3U\n#EXTINF:4,Uno - A\n1.ts\n#EXTINF:4,\n2.ts\n"))
	if len(l.parts) != 2 || l.parts[0].song != "Uno - A" || l.parts[1].song != "" {
		t.Fatalf("%+v", l.parts)
	}
}

func TestIcySong(t *testing.T) {
	for in, want := range map[string]string{
		"StreamTitle='Guns N' Roses - Patience';StreamUrl='';\x00\x00": "Guns N' Roses - Patience",
		"StreamTitle='Jos\xe9 Jos\xe9 - Amar y querer';":               "José José - Amar y querer",
		"StreamTitle='Uno\r\nDos';":                                    "Uno Dos",
		"StreamTitle=' - ';":                                           "",
		"StreamTitle='';":                                              "",
	} {
		if got, ok := icySong(in); !ok || got != want {
			t.Errorf("%q: %q %v, want %q", in, got, ok, want)
		}
	}
	if _, ok := icySong("StreamUrl='x';"); ok {
		t.Error("a block with no title gave one")
	}
}

// What is between the title blocks comes out byte for byte, however it is read.
func TestIcyBodyKeepsTheSound(t *testing.T) {
	var sound, wire []byte
	for i := range 1000 {
		sound = append(sound, byte(i*7))
	}
	for i := 0; i < len(sound); i += 100 {
		wire = append(wire, sound[i:min(i+100, len(sound))]...)
		if i%300 == 0 {
			wire = append(wire, icyBlock(fmt.Sprintf("Tema %d", i))...)
		} else {
			wire = append(wire, 0)
		}
	}
	for _, size := range []int{1, 7, 100, 4096} {
		var songs []string
		b := &icyBody{ReadCloser: io.NopCloser(strings.NewReader(string(wire))), every: 100, left: 100, song: func(s string) { songs = append(songs, s) }}
		got, buf := []byte{}, make([]byte, size)
		for {
			n, err := b.Read(buf)
			got = append(got, buf[:n]...)
			if err != nil {
				break
			}
		}
		if string(got) != string(sound) || strings.Join(songs, ",") != "Tema 0,Tema 300,Tema 600,Tema 900" {
			t.Fatalf("by %d: %d bytes, songs %q", size, len(got), songs)
		}
	}
}

func icyBlock(title string) []byte {
	s := "StreamTitle='" + title + "';"
	n := (len(s) + 15) / 16
	return append([]byte{byte(n)}, append([]byte(s), make([]byte, n*16-len(s))...)...)
}

// Another station that says its songs: they become this one's title when they sound, and its own comes back with a spot
// and at the end.
func TestRelaySongs(t *testing.T) {
	ff := ffmpegOr(t)
	dir := t.TempDir()
	read := func(name string, volume float64) []byte {
		file := filepath.Join(dir, name)
		tone(t, ff, file, 1000, 4, 0, 0, volume, "", "")
		raw, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	loud, soft := read("fuerte.mp3", 0.5), read("suave.mp3", 0.02)
	const every = 2000
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Icy-MetaData") != "1" {
			t.Error("the titles were not asked for")
		}
		w.Header().Set("Content-Type", "audio/mpeg")
		w.Header().Set("Icy-Name", "Radio Red")
		w.Header().Set("Icy-Metaint", fmt.Sprint(every))
		sent, said := 0, "?"
		put := func(raw []byte, title string) {
			for ; len(raw) > 0 && r.Context().Err() == nil; raw = raw[min(every, len(raw)):] {
				if len(raw) < every { // whole blocks only
					raw = append(slices.Clone(raw), make([]byte, every-len(raw))...)
				}
				block := []byte{0}
				if title != said {
					block, said = icyBlock(title), title
				}
				if _, err := w.Write(append(slices.Clone(raw[:every]), block...)); err != nil {
					return
				}
				w.(http.Flusher).Flush()
				if sent += every; sent > 48<<10 {
					time.Sleep(125 * time.Millisecond) // 16 kB/s
				}
			}
		}
		put(loud, "Uno - Fuerte")
		put(soft, "Dos - Suave")
		put(loud, "")
		put(loud, "")
		put(loud, "")
	}))
	defer srv.Close()
	defer srv.CloseClientConnections()

	var mu sync.Mutex
	type told struct {
		title string
		at    time.Time
	}
	var titles []told
	p, src := newPlaying(t, ff, dir)
	p.onTitle = func(s string) {
		mu.Lock()
		titles = append(titles, told{s, time.Now()})
		mu.Unlock()
	}
	readFor(t, src, 300*time.Millisecond, nil)
	if err := p.Relay(srv.URL+"/vivo", 1, true); err != nil {
		t.Fatal(err)
	}
	var quietAt time.Time // when the soft song is heard
	heard, shown := false, false
	readFor(t, src, 12*time.Second, func(b []float32) {
		top := float32(0)
		for _, v := range b {
			top = max(top, v, -v)
		}
		if st := p.Status(); st.Now != nil && strings.HasPrefix(st.Now.Track.Path, relayPath) {
			heard = heard || top > 0.3
			if heard && quietAt.IsZero() && top > 0.001 && top < 0.1 {
				quietAt = time.Now()
			}
			shown = shown || st.Now.Track.Title == "Uno - Fuerte" && st.Now.Track.Artist == "Radio Red"
		}
	})
	mu.Lock()
	defer mu.Unlock()
	var names []string
	var dos time.Time
	for _, x := range titles {
		if len(names) == 0 || names[len(names)-1] != x.title {
			names = append(names, x.title)
		}
		if x.title == "Dos - Suave" {
			dos = x.at
		}
	}
	if !strings.HasSuffix(strings.Join(names, "|"), "Uno - Fuerte|Dos - Suave|") {
		t.Fatalf("titles %q", names)
	}
	if off := dos.Sub(quietAt); quietAt.IsZero() || off < -2*time.Second || off > 2*time.Second {
		t.Fatalf("the title came %v after its song", off)
	} else {
		t.Logf("the title came %v after its song", off)
	}
	if !shown {
		t.Fatal("the page never showed the song and the station")
	}
	var log []string
	for _, l := range p.Status().Log {
		if l.Kind == KindRelay {
			log = append(log, l.Name)
		}
	}
	if s := strings.Join(log, "|"); s != "Radio Red: Uno - Fuerte|Dos - Suave" && s != "Radio Red|Uno - Fuerte|Dos - Suave" {
		t.Fatalf("log %q", log)
	}
}

func TestOpenRelayTellsHLSSongs(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/a.m3u8", func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, "#EXTM3U\n#EXTINF:4,Uno - A\n1.aac\n#EXTINF:4,Dos - B\n2.aac\n#EXT-X-ENDLIST\n")
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, "sonido") })
	srv := httptest.NewServer(mux)
	defer srv.Close()
	var h heardOf
	b, err := openRelay(context.Background(), srv.URL+"/a.m3u8", 0, &h)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	if raw, _ := io.ReadAll(b); string(raw) != "sonidosonido" {
		t.Fatalf("got %q", raw)
	}
	if song, news := h.due(0); song != "Dos - B" || !news {
		t.Fatalf("%q %v", song, news)
	}
}
