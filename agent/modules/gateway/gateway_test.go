package gateway

import (
	"bufio"
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"nodo/agent/internal/module"
)

type plan struct{}

func (plan) Groups() []module.Group {
	return []module.Group{{Channel: "uno", IP: "239.10.0.1", Port: 1234}}
}

// fakeInput sends a numbered 188-byte packet every few milliseconds and counts the joins.
type fakeInput struct {
	joins  atomic.Int32
	active atomic.Int32
}

func (f *fakeInput) open(ctx context.Context, _ string, emit func([]byte)) error {
	f.joins.Add(1)
	f.active.Add(1)
	defer f.active.Add(-1)
	pkt := make([]byte, 188)
	pkt[0] = 0x47
	t := time.NewTicker(2 * time.Millisecond)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-t.C:
			emit(pkt)
		}
	}
}

func newGateway(t *testing.T, c Config) (*Module, *fakeInput, *httptest.Server) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	f := &fakeInput{}
	m := &Module{open: f.open}
	if err := m.Setup(&module.Host{Ctx: ctx, Log: slog.New(slog.NewTextHandler(io.Discard, nil)), DataDir: t.TempDir()}); err != nil {
		t.Fatal(err)
	}
	m.source = plan{}
	if _, err := m.setConfig(c); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(m.Handler())
	t.Cleanup(srv.Close)
	return m, f, srv
}

func readSome(t *testing.T, url string, n int) (*http.Response, error) {
	t.Helper()
	resp, err := http.Get(url)
	if err != nil || resp.StatusCode != http.StatusOK {
		return resp, err
	}
	buf := make([]byte, n)
	if _, err := io.ReadFull(bufio.NewReader(resp.Body), buf); err != nil {
		t.Fatalf("read: %v", err)
	}
	return resp, nil
}

func TestAccess(t *testing.T) {
	m, _, srv := newGateway(t, Config{})
	// With no allowed address and no token nobody gets in.
	if resp, _ := http.Get(srv.URL + "/udp/239.10.0.1:1234"); resp.StatusCode != http.StatusForbidden {
		t.Fatalf("open gateway: %d", resp.StatusCode)
	}
	tok, err := m.rotateToken()
	if err != nil {
		t.Fatal(err)
	}
	if resp, _ := http.Get(srv.URL + "/udp/239.10.0.1:1234?token=wrong"); resp.StatusCode != http.StatusForbidden {
		t.Fatalf("wrong token: %d", resp.StatusCode)
	}
	// Only the site's groups.
	if resp, _ := http.Get(srv.URL + "/udp/239.99.0.1:1234?token=" + tok); resp.StatusCode != http.StatusNotFound {
		t.Fatalf("foreign group: %d", resp.StatusCode)
	}
	if resp, _ := http.Get(srv.URL + "/udp/10.0.0.1:1234?token=" + tok); resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("unicast: %d", resp.StatusCode)
	}
	resp, err := readSome(t, srv.URL+"/udp/239.10.0.1:1234?token="+tok, 188*10)
	if err != nil || resp.StatusCode != http.StatusOK || resp.Header.Get("Content-Type") != "video/mp2t" {
		t.Fatalf("with token: %v %v", err, resp)
	}
	resp.Body.Close()
	// Extra networks of groups the node receives.
	c := m.config()
	c.ExtraGroups = []string{"239.99.0.0/16"}
	c.AllowIPs = []string{"127.0.0.1"}
	if _, err := m.setConfig(c); err != nil {
		t.Fatal(err)
	}
	resp, err = readSome(t, srv.URL+"/udp/239.99.0.1:1234", 188)
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("allowed address and extra group: %v %v", err, resp)
	}
	resp.Body.Close()
}

func TestOneJoinPerGroup(t *testing.T) {
	old := linger
	linger = 50 * time.Millisecond
	defer func() { linger = old }()
	m, f, srv := newGateway(t, Config{AllowIPs: []string{"127.0.0.0/8"}})

	var wg sync.WaitGroup
	resps := make([]*http.Response, 3)
	for i := range resps {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			r, err := readSome(t, srv.URL+"/udp/239.10.0.1:1234", 188*20)
			if err != nil || r.StatusCode != http.StatusOK {
				t.Errorf("viewer %d: %v", i, err)
			}
			resps[i] = r
		}(i)
	}
	wg.Wait()
	if n := f.joins.Load(); n != 1 {
		t.Fatalf("joins for three viewers: %d", n)
	}
	if st := m.status(); len(st) != 1 || len(st[0].Viewers) != 3 {
		t.Fatalf("status: %+v", st)
	}
	for _, r := range resps {
		if r != nil {
			r.Body.Close()
		}
	}
	// The group is left shortly after the last viewer.
	deadline := time.Now().Add(3 * time.Second)
	for f.active.Load() != 0 && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if f.active.Load() != 0 || len(m.status()) != 0 {
		t.Fatal("the group stayed joined without viewers")
	}
}

func TestCap(t *testing.T) {
	_, _, srv := newGateway(t, Config{AllowIPs: []string{"127.0.0.1"}, MaxClients: 1})
	r1, err := readSome(t, srv.URL+"/udp/239.10.0.1:1234", 188)
	if err != nil {
		t.Fatal(err)
	}
	defer r1.Body.Close()
	if r2, _ := http.Get(srv.URL + "/udp/239.10.0.1:1234"); r2.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("over the cap: %d", r2.StatusCode)
	}
}

func TestPlaylistCarriesToken(t *testing.T) {
	m, _, srv := newGateway(t, Config{})
	tok, _ := m.rotateToken()
	resp, err := http.Get(srv.URL + "/playlist.m3u?token=" + tok)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	want := "/udp/239.10.0.1:1234?token=" + tok
	if !strings.Contains(string(body), want) {
		t.Fatalf("playlist: %s", body)
	}
}
