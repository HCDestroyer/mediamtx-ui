package playout

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestRelayPath(t *testing.T) {
	p, err := RelayPath(" https://radio.example:8443/vivo?a=1:2 ", 90)
	if err != nil {
		t.Fatal(err)
	}
	if tr, ok := relayTrack(p); !ok || tr.Duration != 5400 || tr.Name() != "radio.example:8443" || cleanPath(p) != p {
		t.Fatalf("%q %+v %v", p, tr, ok)
	}
	for _, bad := range []string{"", "radio.example", "file:///c:/x.mp3", "http://", "ftp://radio.example/x"} {
		if _, err := RelayPath(bad, 10); err == nil {
			t.Errorf("%q was taken", bad)
		}
	}
	for _, m := range []int{0, -1, 1441} {
		if _, err := RelayPath("http://radio.example/", m); err == nil {
			t.Errorf("%d minutes were taken", m)
		}
	}
	for _, bad := range []string{"nodo:radio:", "nodo:radio:x:http://a/", "nodo:radio:5:file:///x", "nodo:radio:05:http://a/", "x.mp3"} {
		if _, ok := relayTrack(bad); ok {
			t.Errorf("%q is no stream", bad)
		}
	}
}

// station serves an MP3 file as a live stream, that cuts every so many bytes (0: never), at about 16 kB/s after a burst.
func station(raw []byte, cut int, asked *atomic.Int32) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		asked.Add(1)
		w.Header().Set("Content-Type", "audio/mpeg")
		for sent := 0; r.Context().Err() == nil && (cut == 0 || sent < cut); {
			n := min(4096, len(raw))
			if _, err := w.Write(raw[:n]); err != nil {
				return
			}
			w.(http.Flusher).Flush()
			if sent += n; sent > 64<<10 {
				time.Sleep(200 * time.Millisecond)
			}
		}
	}
}

func TestRelay(t *testing.T) {
	ff := ffmpegOr(t)
	dir := t.TempDir()
	file := filepath.Join(dir, "otra.mp3")
	tone(t, ff, file, 1000, 4, 0, 0, 0.5, "", "")
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	var asked atomic.Int32
	mux := http.NewServeMux()
	mux.Handle("/vivo", station(raw, 48<<10, &asked)) // it cuts every three seconds
	mux.HandleFunc("/pagina", func(w http.ResponseWriter, _ *http.Request) { w.Header().Set("Content-Type", "text/html") })
	srv := httptest.NewServer(mux)
	defer srv.Close()
	mux.HandleFunc("/lista.m3u", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "audio/x-mpegurl")
		fmt.Fprintf(w, "#EXTM3U\n#EXTINF:0,Otra\n%s/vivo\n", srv.URL)
	})
	p, src := newPlaying(t, ff, dir)
	readFor(t, src, 300*time.Millisecond, nil)
	if err := p.Relay("nada", 1, true); err == nil {
		t.Fatal("a bad address was taken")
	}
	if err := p.Relay(srv.URL+"/lista.m3u", 1, true); err != nil {
		t.Fatal(err)
	}
	readFor(t, src, 2500*time.Millisecond, nil)
	st := p.Status()
	if st.Now == nil || !strings.HasPrefix(st.Now.Track.Path, relayPath) || st.Now.Left < 50 {
		t.Fatalf("now %+v, error %q", st.Now, st.Error)
	}
	loud, all := 0, 0
	readFor(t, src, 5*time.Second, func(b []float32) {
		for i := 0; i < len(b); i += 480 {
			all++
			top := float32(0)
			for _, v := range b[i:min(i+480, len(b))] {
				top = max(top, v, -v)
			}
			if top > 0.1 {
				loud++
			}
		}
	})
	if asked.Load() < 2 || loud < all*8/10 {
		t.Fatalf("connected %d times, %d of %d with sound", asked.Load(), loud, all)
	}
	if l := p.Status().Log; l[len(l)-1].Kind != KindRelay {
		t.Fatalf("log %+v", l)
	}
	// The station that goes away does not leave this one silent: what was queued goes on.
	if _, err := p.Add(filepath.Join(dir, "music", "largo.mp3"), 0); err != nil {
		t.Fatal(err)
	}
	srv.CloseClientConnections()
	srv.Close()
	readFor(t, src, 14*time.Second, nil)
	if st = p.Status(); st.Now == nil || strings.HasPrefix(st.Now.Track.Path, relayPath) {
		t.Fatalf("after the stream died: %+v", st.Now)
	}
	// One that is not there gives its place at once, and says why.
	if err := p.Relay(srv.URL+"/vivo", 1, true); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Add(filepath.Join(dir, "music", "largo.mp3"), 1); err != nil {
		t.Fatal(err)
	}
	seen := ""
	readFor(t, src, 6*time.Second, func([]float32) {
		if e := p.Status().Error; e != "" {
			seen = e
		}
	})
	if st = p.Status(); st.Now == nil || strings.HasPrefix(st.Now.Track.Path, relayPath) || seen == "" {
		t.Fatalf("after a dead address: %+v %q", st.Now, seen)
	}
}

func TestOpenRelayKinds(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/pagina", func(w http.ResponseWriter, _ *http.Request) { w.Header().Set("Content-Type", "text/html") })
	mux.HandleFunc("/hls", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
		fmt.Fprint(w, "#EXTM3U\n#EXT-X-VERSION:3\nhttp://radio.example/1.ts\n")
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	for _, at := range []string{"/pagina", "/hls", "/nada"} {
		if b, err := openRelay(context.Background(), srv.URL+at, 0, nil); err == nil {
			b.Close()
			t.Errorf("%s was opened", at)
		}
	}
	if got := listAddress([]byte("[playlist]\nFile1=http://radio.example:8000/vivo\n")); got != "http://radio.example:8000/vivo" {
		t.Errorf("pls: %q", got)
	}
	// An old SHOUTcast answers «ICY 200 OK».
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	go func() {
		c, err := l.Accept()
		if err != nil {
			return
		}
		_, _ = c.Read(make([]byte, 2048))
		_, _ = io.WriteString(c, "ICY 200 OK\r\nicy-name: Vieja\r\ncontent-type: audio/mpeg\r\n\r\nsonido")
		c.Close()
	}()
	b, err := openRelay(context.Background(), "http://"+l.Addr().String()+"/", 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	if raw, _ := io.ReadAll(b); string(raw) != "sonido" {
		t.Fatalf("got %q", raw)
	}
}
