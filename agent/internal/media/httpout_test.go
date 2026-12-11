package media

import (
	"context"
	"io"
	"net"
	"net/http"
	"testing"
	"time"

	"nodo/agent/internal/addr"
)

func freeAddr(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	return ln.Addr().String()
}

func startHTTPOut(t *testing.T, raw string) (chan []byte, context.CancelFunc, chan error) {
	t.Helper()
	a, err := addr.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	o, err := NewOutput(a, Config{})
	if err != nil {
		t.Fatal(err)
	}
	in := make(chan []byte, 16)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- o.Run(ctx, in) }()
	return in, cancel, done
}

func waitListening(t *testing.T, hostport string) {
	t.Helper()
	for i := 0; i < 100; i++ {
		if c, err := net.DialTimeout("tcp", hostport, 50*time.Millisecond); err == nil {
			c.Close()
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("the HTTP output never started listening")
}

func TestHTTPOutputServesTSToEveryClientAndSharesThePort(t *testing.T) {
	hp := freeAddr(t)
	in1, stop1, done1 := startHTTPOut(t, "http://"+hp+"/play.m3u8")
	defer stop1()
	in2, stop2, _ := startHTTPOut(t, "http://"+hp+"/otro")
	defer stop2()
	waitListening(t, hp)
	time.Sleep(100 * time.Millisecond)

	get := func(path string) *http.Response {
		resp, err := http.Get("http://" + hp + path)
		if err != nil {
			t.Fatal(err)
		}
		return resp
	}
	a, b, other := get("/play.m3u8"), get("/play.m3u8"), get("/otro")
	defer a.Body.Close()
	defer b.Body.Close()
	defer other.Body.Close()
	if ct := a.Header.Get("Content-Type"); ct != "video/mp2t" {
		t.Fatalf("content type %q", ct)
	}
	if r := get("/nada"); r.StatusCode != 404 {
		t.Fatalf("unknown path = %d", r.StatusCode)
	}
	time.Sleep(100 * time.Millisecond)
	pkt := make([]byte, 188)
	pkt[0] = 0x47
	in1 <- pkt
	in2 <- append([]byte(nil), pkt...)
	for i, r := range []*http.Response{a, b, other} {
		buf := make([]byte, 188)
		if _, err := io.ReadFull(r.Body, buf); err != nil || buf[0] != 0x47 {
			t.Fatalf("client %d: %v %x", i, err, buf[:1])
		}
	}
	// A second output on a path already served is refused.
	_, stop3, done3 := startHTTPOut(t, "http://"+hp+"/play.m3u8")
	defer stop3()
	select {
	case err := <-done3:
		if err == nil {
			t.Fatal("the repeated path must be an error")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("the repeated path was accepted")
	}
	stop1()
	<-done1
}

func TestHTTPOutputAddressChecks(t *testing.T) {
	for _, bad := range []string{"http://10.0.0.1/play.m3u8", "http://host.example:80/x", "http://10.0.0.1:0/x", "http://10.0.0.1:70000/x"} {
		a, err := addr.Parse(bad)
		if err != nil {
			continue
		}
		if _, err := NewOutput(a, Config{}); err == nil {
			t.Fatalf("%s should be rejected", bad)
		}
	}
	a, _ := addr.Parse("http://172.31.254.3:8970/play.m3u8")
	if _, err := NewOutput(a, Config{}); err != nil {
		t.Fatal(err)
	}
}
