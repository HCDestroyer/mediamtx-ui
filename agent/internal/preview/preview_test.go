package preview

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"nodo/agent/internal/service"
	"nodo/agent/internal/testutil"
)

// fakeSource plays a recorded stream in a loop for every opened id, like a running service would.
type fakeSource struct {
	ts []byte

	mu      sync.Mutex
	opens   int
	release int
}

func (f *fakeSource) Open(id string) (<-chan []byte, func(), error) {
	switch id {
	case "missing":
		return nil, nil, service.ErrNotFound
	case "stopped":
		return nil, nil, service.ErrNotRunning
	}
	f.mu.Lock()
	f.opens++
	f.mu.Unlock()
	ch := make(chan []byte, 16)
	stop := make(chan struct{})
	var once sync.Once
	go func() {
		defer close(ch)
		for {
			for off := 0; off < len(f.ts); off += 188 * 7 {
				end := min(off+188*7, len(f.ts))
				select {
				case ch <- f.ts[off:end]:
				case <-stop:
					return
				}
				time.Sleep(time.Millisecond)
			}
		}
	}()
	return ch, func() {
		once.Do(func() {
			close(stop)
			f.mu.Lock()
			f.release++
			f.mu.Unlock()
		})
	}, nil
}

func newTestManager(t *testing.T, opt Options) (*Manager, *fakeSource) {
	t.Helper()
	src := &fakeSource{ts: testutil.MakeTS(t, 256, []string{"spa"}, 4)}
	if opt.StartTimeout == 0 {
		opt.StartTimeout = 20 * time.Second
	}
	m := New("ffmpeg", src, filepath.Join(t.TempDir(), "preview"), opt)
	t.Cleanup(m.Close)
	return m, src
}

func TestStartProducesAPlayableHLSAndCleansUp(t *testing.T) {
	m, src := newTestManager(t, Options{Idle: 2 * time.Second})
	if err := m.Start(context.Background(), "ch1"); err != nil {
		t.Fatal(err)
	}
	if m.Active() != 1 {
		t.Fatalf("active %d", m.Active())
	}

	rec := httptest.NewRecorder()
	m.ServeFile(rec, httptest.NewRequest("GET", "/x", nil), "ch1", "index.m3u8")
	body := rec.Body.String()
	if rec.Code != 200 || !strings.HasPrefix(body, "#EXTM3U") || !strings.Contains(rec.Header().Get("Content-Type"), "mpegurl") {
		t.Fatalf("playlist: %d %q %v", rec.Code, body, rec.Header())
	}
	var seg string
	for _, line := range strings.Split(body, "\n") {
		if strings.HasSuffix(line, ".ts") {
			seg = line
		}
	}
	rec = httptest.NewRecorder()
	m.ServeFile(rec, httptest.NewRequest("GET", "/x", nil), "ch1", seg)
	if rec.Code != 200 || rec.Body.Len() < 188 || rec.Body.Bytes()[0] != 0x47 {
		t.Fatalf("segment %q: %d, %d bytes", seg, rec.Code, rec.Body.Len())
	}

	// A second Start joins the running session instead of opening another subscription.
	if err := m.Start(context.Background(), "ch1"); err != nil {
		t.Fatal(err)
	}
	src.mu.Lock()
	opens := src.opens
	src.mu.Unlock()
	if opens != 1 {
		t.Fatalf("opened %d subscriptions", opens)
	}

	// Nobody asks for files any more: FFmpeg, the subscription and the files are gone.
	deadline := time.Now().Add(8 * time.Second)
	for m.Active() != 0 && time.Now().Before(deadline) {
		time.Sleep(100 * time.Millisecond)
	}
	if m.Active() != 0 {
		t.Fatal("the idle session was not ended")
	}
	src.mu.Lock()
	released := src.release
	src.mu.Unlock()
	if released != 1 {
		t.Fatalf("released %d subscriptions", released)
	}
	if entries, _ := os.ReadDir(m.dir); len(entries) != 0 {
		t.Fatalf("files left: %v", entries)
	}
}

func TestStartErrors(t *testing.T) {
	m, _ := newTestManager(t, Options{MaxSessions: 1})
	if err := m.Start(context.Background(), "missing"); !errors.Is(err, service.ErrNotFound) {
		t.Fatalf("missing: %v", err)
	}
	if err := m.Start(context.Background(), "stopped"); !errors.Is(err, service.ErrNotRunning) {
		t.Fatalf("stopped: %v", err)
	}
	if err := m.Start(context.Background(), "a"); err != nil {
		t.Fatal(err)
	}
	if err := m.Start(context.Background(), "b"); !errors.Is(err, ErrBusy) {
		t.Fatalf("over the limit: %v", err)
	}
	m.Stop("a")
	if m.Active() != 0 {
		t.Fatal("Stop left the session")
	}
	if err := m.Start(context.Background(), "b"); err != nil {
		t.Fatalf("after Stop the slot is free: %v", err)
	}
}

func TestNoFFmpeg(t *testing.T) {
	m := New("definitely-not-ffmpeg", &fakeSource{}, filepath.Join(t.TempDir(), "p"), Options{})
	if err := m.Start(context.Background(), "x"); !errors.Is(err, ErrNoFFmpeg) {
		t.Fatalf("got %v", err)
	}
}

func TestServeFileOnlyAnswersPlaylistAndSegments(t *testing.T) {
	m, _ := newTestManager(t, Options{})
	if err := m.Start(context.Background(), "ch1"); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"../index.m3u8", "..%2Fsecret", "seg1.ts/../../x", "index.m3u8.bak", "seg.ts", "", "a/b"} {
		rec := httptest.NewRecorder()
		m.ServeFile(rec, httptest.NewRequest("GET", "/x", nil), "ch1", name)
		if rec.Code != http.StatusNotFound {
			t.Errorf("%q answered %d", name, rec.Code)
		}
	}
	rec := httptest.NewRecorder()
	m.ServeFile(rec, httptest.NewRequest("GET", "/x", nil), "other", "index.m3u8")
	if rec.Code != http.StatusNotFound {
		t.Errorf("a service with no preview answered %d", rec.Code)
	}
}
