package tunnel

import (
	"bufio"
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestRelayTo(t *testing.T) {
	m, _ := newServer(t)
	if err := m.EnableServer(ServerSettings{Endpoint: "203.0.113.10"}); err != nil {
		t.Fatal(err)
	}
	add := func(name, kind string) string {
		s, _, err := m.AddSite(SiteInput{Name: name, Kind: kind})
		if err != nil {
			t.Fatal(err)
		}
		return s.TunnelIP
	}
	phone, booth, router := add("celular", KindNodo), add("cabina", KindNodo), add("router", KindMikroTik)
	server, _, _ := strings.Cut(m.st.Address, "/")
	for _, c := range []struct {
		from, to string
		ok       bool
	}{
		{phone + ":40000", booth + ":8097", true},
		{phone + ":40000", booth + ":8106", true},
		{phone + ":40000", booth + ":8107", false}, // only the ports of a remote control
		{phone + ":40000", booth + ":22", false},
		{phone + ":40000", router + ":8097", false},
		{router + ":40000", booth + ":8097", false},
		{phone + ":40000", server + ":8097", false}, // nor the server itself
		{phone + ":40000", "127.0.0.1:8097", false},
		{phone + ":40000", "tv.example:8097", false},
		{"203.0.113.9:40000", booth + ":8097", false}, // not from the tunnel
	} {
		if _, ok := m.relayTo(c.from, c.to); ok != c.ok {
			t.Errorf("%s to %s: %v", c.from, c.to, ok)
		}
	}
}

func TestRelayPassesBothWays(t *testing.T) {
	m, _ := newServer(t)
	if err := m.EnableServer(ServerSettings{Endpoint: "203.0.113.10"}); err != nil {
		t.Fatal(err)
	}
	s, _, err := m.AddSite(SiteInput{Name: "cabina"})
	if err != nil {
		t.Fatal(err)
	}
	booth, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer booth.Close()
	gone := make(chan struct{})
	go func() {
		c, err := booth.Accept()
		if err != nil {
			return
		}
		_, _ = io.Copy(c, c)
		_ = c.Close()
		close(gone)
	}()
	asked := make(chan string, 1)
	m.dial = func(ctx context.Context, network, address string) (net.Conn, error) {
		asked <- address
		return (&net.Dialer{}).DialContext(ctx, network, booth.Addr().String())
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.RemoteAddr = s.TunnelIP + ":40000"
		m.serveRelay(w, r)
	}))
	defer srv.Close()
	c, err := net.Dial("tcp", srv.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(5 * time.Second))
	// What comes right behind the question is not lost.
	to := s.TunnelIP + ":8097"
	if _, err := io.WriteString(c, "CONNECT "+to+" HTTP/1.1\r\nHost: "+to+"\r\n\r\nhola"); err != nil {
		t.Fatal(err)
	}
	br := bufio.NewReader(c)
	line, _ := br.ReadString('\n')
	if !strings.Contains(line, " 200 ") {
		t.Fatalf("answer %q", line)
	}
	_, _ = br.ReadString('\n')
	b := make([]byte, 4)
	if _, err := io.ReadFull(br, b); err != nil || string(b) != "hola" {
		t.Fatalf("back: %q %v", b, err)
	}
	if got := <-asked; got != to {
		t.Fatalf("dialled %s", got)
	}
	_ = c.Close()
	select {
	case <-gone:
	case <-time.After(5 * time.Second):
		t.Fatal("the booth's side stays open")
	}
}
