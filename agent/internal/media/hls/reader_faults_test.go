package hls

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestReaderRetriesServerErrorsThenSkips(t *testing.T) {
	f := newFakeLive(t, 80*time.Millisecond, 6)
	fails := map[int64]int{}
	f.set(func(f *fakeLive) {
		f.hook = func(w http.ResponseWriter, r *http.Request, seq int64) bool {
			// Segment 5 fails twice then works; segment 7 never works.
			if (seq == 5 && fails[5] < 2) || seq == 7 {
				fails[seq]++
				http.Error(w, "oops", http.StatusBadGateway)
				return true
			}
			return false
		}
	})
	r := newTestReader(f.srv.URL+"/live.m3u8", nil, nil)
	var c collector
	if err := runFor(t, r, &c, 1500*time.Millisecond); err != nil {
		t.Fatal(err)
	}
	seqs, counts, _ := c.snapshot()
	if counts[5] != f.segPkts || counts[7] != 0 {
		t.Fatalf("%v %v", seqs, counts)
	}
	f.mu.Lock()
	n7 := f.segReqs[7]
	f.mu.Unlock()
	if n7 != 3 { // first try + 2 retries
		t.Fatalf("segment 7 tried %d times", n7)
	}
	if st := r.Stats(); st.Retries < 4 || st.Skipped != 1 {
		t.Fatalf("%+v", st)
	}
}

func TestReaderRespectsRetryAfter(t *testing.T) {
	f := newFakeLive(t, 100*time.Millisecond, 6)
	var first time.Time
	var second time.Time
	n := 0
	f.set(func(f *fakeLive) {
		f.hook = func(w http.ResponseWriter, r *http.Request, seq int64) bool {
			if r.URL.Path != "/live.m3u8" {
				return false
			}
			n++
			switch n {
			case 1:
				first = time.Now()
				w.Header().Set("Retry-After", "1")
				http.Error(w, "slow down", http.StatusTooManyRequests)
				return true
			case 2:
				second = time.Now()
			}
			return false
		}
	})
	r := newTestReader(f.srv.URL+"/live.m3u8", nil, nil)
	var c collector
	if err := runFor(t, r, &c, 2*time.Second); err != nil {
		t.Fatal(err)
	}
	f.mu.Lock()
	gap := second.Sub(first)
	f.mu.Unlock()
	if gap < 950*time.Millisecond {
		t.Fatalf("retried after %v despite Retry-After: 1", gap)
	}
	if seqs, _, _ := c.snapshot(); len(seqs) == 0 {
		t.Fatal("nothing read after the retry")
	}
}

func TestReaderRefreshesExpiredToken(t *testing.T) {
	f := newFakeLive(t, 60*time.Millisecond, 6)
	r := newTestReader(f.srv.URL+"/master.m3u8", nil, nil)
	var c collector
	go func() {
		time.Sleep(500 * time.Millisecond)
		f.set(func(f *fakeLive) { f.tokenGen++ }) // every old address now answers 403
	}()
	if err := runFor(t, r, &c, 1500*time.Millisecond); err != nil {
		t.Fatal(err)
	}
	seqs, _, bad := c.snapshot()
	if bad != "" || len(seqs) < 12 {
		t.Fatalf("%v %s", seqs, bad)
	}
	if gaps, reps := consecutive(seqs); gaps != 0 || reps != 0 {
		t.Fatalf("the token refresh lost or repeated segments: %v", seqs)
	}
	masters := 0
	for _, req := range f.requests() {
		if req.URL.Path == "/master.m3u8" {
			masters++
		}
	}
	if masters != 2 {
		t.Fatalf("master read %d times", masters)
	}
	if st := r.Stats(); st.Discontinuities != 0 || st.Skipped != 0 {
		t.Fatalf("a refreshed token must be seamless: %+v", st)
	}
}

func TestReaderPersistentDenialIsAuth(t *testing.T) {
	f := newFakeLive(t, 60*time.Millisecond, 6)
	f.set(func(f *fakeLive) {
		f.hook = func(w http.ResponseWriter, r *http.Request, seq int64) bool {
			if seq >= 0 {
				http.Error(w, "no", http.StatusForbidden)
				return true
			}
			return false
		}
	})
	r := newTestReader(f.srv.URL+"/master.m3u8?token="+canary, nil, nil)
	var c collector
	err := runFor(t, r, &c, 3*time.Second)
	if KindOf(err) != KindAuth || !strings.Contains(err.Error(), "403") {
		t.Fatal(err)
	}
	if strings.Contains(err.Error(), canary) || strings.Contains(err.Error(), "127.0.0.1") {
		t.Fatalf("error leaks the address: %v", err)
	}
	// Without a master there is nothing to refresh: the first denial ends the run.
	r2 := newTestReader(f.srv.URL+"/live.m3u8", nil, nil)
	if err := runFor(t, r2, &c, 3*time.Second); KindOf(err) != KindAuth {
		t.Fatal(err)
	}
}

func TestReaderFollowsPlaylistRestart(t *testing.T) {
	f := newFakeLive(t, 60*time.Millisecond, 6)
	f.set(func(f *fakeLive) { f.seqBase = 1000 })
	var events []string
	var mu sync.Mutex
	r := newTestReader(f.srv.URL+"/live.m3u8", &events, &mu)
	go func() {
		time.Sleep(500 * time.Millisecond)
		f.set(func(f *fakeLive) { f.seqBase = -int64(time.Since(f.start) / f.segDur) }) // the encoder restarted at 0
	}()
	var c collector
	if err := runFor(t, r, &c, 1800*time.Millisecond); err != nil {
		t.Fatal(err)
	}
	seqs, _, _ := c.snapshot()
	var low, high int
	for _, s := range seqs {
		if s >= 1000 {
			high++
		} else {
			low++
		}
	}
	if high < 3 || low < 5 {
		t.Fatalf("did not follow the restart: %v", seqs)
	}
	if st := r.Stats(); st.Discontinuities == 0 {
		t.Fatalf("%+v", st)
	}
	mu.Lock()
	defer mu.Unlock()
	if !strings.Contains(strings.Join(events, "|"), "restarted") {
		t.Fatal(events)
	}
}

func TestReaderJumpsWhenWindowMovesPast(t *testing.T) {
	f := newFakeLive(t, 60*time.Millisecond, 6)
	r := newTestReader(f.srv.URL+"/live.m3u8", nil, nil)
	go func() {
		time.Sleep(400 * time.Millisecond)
		f.set(func(f *fakeLive) { f.seqBase = 50 }) // 50 segments published at once: we are far behind
	}()
	var c collector
	if err := runFor(t, r, &c, 1500*time.Millisecond); err != nil {
		t.Fatal(err)
	}
	seqs, _, _ := c.snapshot()
	if gaps, reps := consecutive(seqs); gaps != 1 || reps != 0 {
		t.Fatalf("%v", seqs)
	}
	if st := r.Stats(); st.Skipped < 40 {
		t.Fatalf("%+v", st)
	}
}

func TestReaderDropsBadAndOversizedSegments(t *testing.T) {
	f := newFakeLive(t, 60*time.Millisecond, 6)
	f.set(func(f *fakeLive) {
		f.hook = func(w http.ResponseWriter, r *http.Request, seq int64) bool {
			switch seq {
			case 4:
				_, _ = w.Write([]byte("<html>captive portal</html>"))
				return true
			case 6:
				_, _ = w.Write(make([]byte, 64<<10))
				return true
			case 8: // announces more than it sends
				w.Header().Set("Content-Length", "100000")
				_, _ = w.Write(segment(8, 5))
				return true
			}
			return false
		}
	})
	r := newTestReader(f.srv.URL+"/live.m3u8", nil, nil)
	r.t.maxSegBytes = 32 << 10
	var c collector
	if err := runFor(t, r, &c, 1500*time.Millisecond); err != nil {
		t.Fatal(err)
	}
	_, counts, bad := c.snapshot()
	if bad != "" || counts[4] != 0 || counts[6] != 0 || counts[8] != 0 || counts[5] != f.segPkts || counts[9] != f.segPkts {
		t.Fatalf("%v %s", counts, bad)
	}
	if st := r.Stats(); st.Skipped != 3 {
		t.Fatalf("%+v", st)
	}
}

func TestReaderRedirectDropsHeadersAcrossHosts(t *testing.T) {
	f := newFakeLive(t, 60*time.Millisecond, 6)
	var mu sync.Mutex
	var seen []http.Header
	front := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		seen = append(seen, r.Header.Clone())
		mu.Unlock()
		http.Redirect(w, r, f.srv.URL+"/live.m3u8", http.StatusFound)
	}))
	t.Cleanup(front.Close)
	// Same IP, different port: a different host for the redirect rule.
	r := newTestReader(front.URL+"/index.m3u8", nil, nil)
	var c collector
	if err := runFor(t, r, &c, 800*time.Millisecond); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	if len(seen) == 0 || seen[0].Get("Cookie") == "" {
		t.Fatal("the first host did not get the headers")
	}
	mu.Unlock()
	for _, req := range f.requests() {
		if strings.HasSuffix(req.URL.Path, ".m3u8") && (req.Header.Get("Cookie") != "" || req.Header.Get("X-Custom") != "") {
			t.Fatalf("headers followed the redirect to another host: %v", req.Header)
		}
		if req.Header.Get("User-Agent") != "TestAgent/1.0" {
			t.Fatal("user agent lost on redirect")
		}
	}
	if seqs, _, _ := c.snapshot(); len(seqs) == 0 {
		t.Fatal("nothing read through the redirect")
	}
}

func TestReaderUnsupportedPlaylist(t *testing.T) {
	f := newFakeLive(t, 60*time.Millisecond, 6)
	f.set(func(f *fakeLive) { f.extraTags = "#EXT-X-MAP:URI=\"init.mp4\"\n" })
	r := newTestReader(f.srv.URL+"/live.m3u8", nil, nil)
	var c collector
	if err := runFor(t, r, &c, 2*time.Second); !errors.Is(err, ErrUnsupported) {
		t.Fatal(err)
	}
}

func TestReaderNotAPlaylist(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("<html>login</html>"))
	}))
	t.Cleanup(srv.Close)
	r := newTestReader(srv.URL+"/x.m3u8", nil, nil)
	var c collector
	if err := runFor(t, r, &c, 2*time.Second); KindOf(err) != KindBadPlaylist {
		t.Fatal(err)
	}
}

func TestReaderNetworkErrorsAreNamedWithoutAddress(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	addr := srv.URL
	srv.Close() // nothing listens there any more
	r := newTestReader(addr+"/live.m3u8?token="+canary, nil, nil)
	var c collector
	err := runFor(t, r, &c, 3*time.Second)
	if KindOf(err) != KindNetwork || !strings.Contains(err.Error(), "connection refused") {
		t.Fatal(err)
	}
	if strings.Contains(err.Error(), canary) || strings.Contains(err.Error(), "127.0.0.1") {
		t.Fatal(err)
	}
	// A server that accepts and never answers: a timeout, not a hang.
	hang := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
	}))
	t.Cleanup(hang.Close)
	r = newTestReader(hang.URL+"/live.m3u8", nil, nil)
	r.t.playlistTO = 200 * time.Millisecond
	start := time.Now()
	err = runFor(t, r, &c, 5*time.Second)
	if KindOf(err) != KindNetwork || !strings.Contains(err.Error(), "timeout") || time.Since(start) > 2*time.Second {
		t.Fatalf("%v after %v", err, time.Since(start))
	}
}

func TestReaderStopsPromptlyAndRunsAgain(t *testing.T) {
	before := runtime.NumGoroutine()
	f := newFakeLive(t, 200*time.Millisecond, 6)
	r := newTestReader(f.srv.URL+"/live.m3u8", nil, nil)
	for i := 0; i < 3; i++ {
		var c collector
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan error, 1)
		go func() { done <- r.Run(ctx, c.emit) }()
		time.Sleep(300 * time.Millisecond)
		start := time.Now()
		cancel()
		select {
		case err := <-done:
			if err != nil {
				t.Fatal(err)
			}
		case <-time.After(time.Second):
			t.Fatal("Run did not return after cancel")
		}
		if time.Since(start) > 200*time.Millisecond {
			t.Fatalf("stop took %v", time.Since(start))
		}
		if seqs, _, _ := c.snapshot(); len(seqs) == 0 {
			t.Fatalf("run %d read nothing", i)
		}
	}
	checkNoLeak(t, before)
}

func TestRetryAfter(t *testing.T) {
	if retryAfter("") != 0 || retryAfter("3") != 3*time.Second || retryAfter("999") != 30*time.Second || retryAfter("x") != 0 {
		t.Fatal("retryAfter")
	}
	if d := retryAfter(time.Now().Add(5 * time.Second).UTC().Format(http.TimeFormat)); d < 3*time.Second || d > 5*time.Second {
		t.Fatal(d)
	}
}

func TestEdge(t *testing.T) {
	r := New(Options{})
	pl := &Playlist{TargetDuration: 2, MediaSequence: 10}
	for i := 0; i < 10; i++ {
		pl.Segments = append(pl.Segments, Segment{Seq: int64(10 + i), Duration: 2})
	}
	if e := r.edge(pl); e != 15 { // 5 x 2 s >= 9 s
		t.Fatal(e)
	}
	pl.Segments = pl.Segments[:2]
	if e := r.edge(pl); e != 10 {
		t.Fatal(e)
	}
	r.t.edgeMin = 0
	pl.Segments = nil
	for i := 0; i < 10; i++ {
		pl.Segments = append(pl.Segments, Segment{Seq: int64(10 + i), Duration: 6})
	}
	if e := r.edge(pl); e != 17 {
		t.Fatal(e)
	}
}
