package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	srt "github.com/datarhei/gosrt"
)

// fakeCheck answers /nodo/check like Nodo Radio for the password "secret" on the station "live".
func fakeCheck(t *testing.T) string {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Server", "Nodo Radio")
		if r.Method != http.MethodPost || r.URL.Path != "/nodo/check" {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if r.URL.Query().Get("mount") != "live" {
			http.NotFound(w, r)
			return
		}
		if _, p, _ := r.BasicAuth(); p != "secret" {
			http.Error(w, "wrong password", http.StatusUnauthorized)
			return
		}
		began := time.Now()
		n, _ := io.Copy(io.Discard, r.Body)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "bytes": n, "ms": max(1, time.Since(began).Milliseconds())})
	}))
	t.Cleanup(srv.Close)
	return strings.TrimPrefix(srv.URL, "http://")
}

func steps(r ProbeResult) string {
	var b []string
	for _, s := range r.Steps {
		v := "ok"
		if s.Skipped {
			v = "skipped"
		} else if !s.OK {
			v = "fail"
		}
		b = append(b, s.ID+"="+v)
	}
	return strings.Join(b, " ")
}

func TestProbeIcecast(t *testing.T) {
	host := fakeCheck(t)
	ctx := context.Background()
	o := Output{ID: "a", URL: "icecast://source:secret@" + host + "/live", Codec: "mp3", Kbps: 128}
	r := Probe(ctx, o, 0)
	if steps(r) != "dns=ok connect=ok password=ok" || r.RTTms <= 0 || r.Need != 128 {
		t.Fatalf("password check: %s %+v", steps(r), r)
	}
	r = Probe(ctx, o, 500*time.Millisecond)
	if steps(r) != "dns=ok connect=ok password=ok speed=ok" || r.UpKbps <= 0 {
		t.Fatalf("speed test: %s %+v", steps(r), r)
	}
	o.URL = "icecast://source:wrong@" + host + "/live"
	if r = Probe(ctx, o, 0); steps(r) != "dns=ok connect=ok password=fail" || !strings.Contains(r.Steps[2].Error, "password") {
		t.Fatalf("wrong password: %s %+v", steps(r), r)
	}
	o.URL = "icecast://source:secret@" + host + "/other"
	if r = Probe(ctx, o, 0); steps(r) != "dns=ok connect=ok password=fail" {
		t.Fatalf("no station: %s", steps(r))
	}
	// A plain Icecast server cannot answer: the password is checked when the booth goes on the air.
	plain := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "nope", http.StatusMethodNotAllowed)
	}))
	defer plain.Close()
	o.URL = "icecast://source:secret@" + strings.TrimPrefix(plain.URL, "http://") + "/live"
	if r = Probe(ctx, o, time.Second); steps(r) != "dns=ok connect=ok password=skipped" {
		t.Fatalf("plain Icecast: %s", steps(r))
	}
	// Nothing listening.
	ln, _ := net.Listen("tcp", "127.0.0.1:0")
	addr := ln.Addr().String()
	ln.Close()
	o.URL = "icecast://source:secret@" + addr + "/live"
	if r = Probe(ctx, o, 0); steps(r) != "dns=ok connect=fail" {
		t.Fatalf("closed port: %s", steps(r))
	}
	o.URL = "icecast://source:secret@name.invalid:8000/live"
	if r = Probe(ctx, o, 0); steps(r) != "dns=fail" {
		t.Fatalf("unknown name: %s", steps(r))
	}
}

// fakeSRTCheck answers "check:live:secret" like Nodo Radio: it counts what comes and says so every 100 ms.
func fakeSRTCheck(t *testing.T) string {
	cfg := srt.DefaultConfig()
	ln, err := srt.Listen("srt", "127.0.0.1:0", cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(ln.Close)
	go func() {
		for {
			req, err := ln.Accept2()
			if err != nil {
				return
			}
			if req.StreamId() != "check:live:secret" {
				req.Reject(srt.REJ_BADSECRET)
				continue
			}
			c, err := req.Accept()
			if err != nil {
				continue
			}
			go func() {
				defer c.Close()
				var got int64
				last := time.Now()
				buf := make([]byte, 1500)
				for {
					n, err := c.Read(buf)
					if err != nil {
						return
					}
					got += int64(n)
					if time.Since(last) > 100*time.Millisecond {
						last = time.Now()
						_, _ = fmt.Fprintf(c, "%d\n", got)
					}
				}
			}()
		}
	}()
	return ln.Addr().String()
}

func TestProbeSRT(t *testing.T) {
	addr := fakeSRTCheck(t)
	ctx := context.Background()
	o := Output{ID: "s", URL: "srt://" + addr + "?streamid=live:secret", Codec: "aac", Kbps: 96}
	r := Probe(ctx, o, time.Second)
	if steps(r) != "dns=ok connect=ok password=ok speed=ok" || r.UpKbps <= 0 || r.RTTms <= 0 {
		t.Fatalf("SRT probe: %s %+v", steps(r), r)
	}
	o.URL = "srt://" + addr + "?streamid=publish:live:wrong"
	if r = Probe(ctx, o, 0); steps(r) != "dns=ok connect=ok password=fail" {
		t.Fatalf("wrong password: %s %+v", steps(r), r)
	}
}
