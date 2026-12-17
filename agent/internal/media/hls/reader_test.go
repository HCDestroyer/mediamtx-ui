package hls

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"nodo/agent/internal/ts"
)

const canary = "CANARY-SECRET-7f3a"

// fakeLive is a live HLS origin whose window slides in real time. Every packet of segment n carries n, so the
// output shows which segments were sent, in which order and whole or not.
type fakeLive struct {
	mu        sync.Mutex
	start     time.Time
	segDur    time.Duration
	window    int
	segPkts   int
	seqBase   int64 // added to every sequence number (a restart sets it back)
	frozen    int64 // >= 0: the head stays at this sequence number
	ended     bool  // VOD: window fixed, #EXT-X-ENDLIST
	tokenGen  int   // the master hands out ?token=<gen>; segments with an older token get 403
	etag      bool
	hook      func(w http.ResponseWriter, r *http.Request, seq int64) bool // true when it answered
	reqs      []*http.Request
	notMod    int
	srv       *httptest.Server
	segReqs   map[int64]int
	extraTags string
}

func newFakeLive(t *testing.T, segDur time.Duration, window int) *fakeLive {
	f := &fakeLive{start: time.Now(), segDur: segDur, window: window, segPkts: 20, frozen: -1, segReqs: map[int64]int{}}
	f.srv = httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeLive) head() int64 {
	if f.frozen >= 0 {
		return f.frozen
	}
	if f.ended {
		return int64(f.window-1) + f.seqBase
	}
	return int64(time.Since(f.start)/f.segDur) + int64(f.window-1) + f.seqBase
}

func (f *fakeLive) serve(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.reqs = append(f.reqs, r.Clone(context.Background()))
	seq := int64(-1)
	if strings.HasPrefix(r.URL.Path, "/seg/") {
		seq, _ = strconv.ParseInt(strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/seg/"), ".ts"), 10, 64)
		f.segReqs[seq]++
	}
	if f.hook != nil && f.hook(w, r, seq) {
		return
	}
	switch {
	case r.URL.Path == "/master.m3u8":
		fmt.Fprintf(w, "#EXTM3U\n#EXT-X-STREAM-INF:BANDWIDTH=800000,RESOLUTION=640x360\nlive.m3u8?token=%d\n"+
			"#EXT-X-STREAM-INF:BANDWIDTH=200000,RESOLUTION=320x180\nlow.m3u8?token=%d\n", f.tokenGen, f.tokenGen)
	case r.URL.Path == "/live.m3u8" || r.URL.Path == "/low.m3u8":
		if r.URL.Query().Get("token") != "" && r.URL.Query().Get("token") != strconv.Itoa(f.tokenGen) {
			http.Error(w, "expired", http.StatusForbidden)
			return
		}
		head := f.head()
		first := max(head-int64(f.window)+1, 0)
		tag := fmt.Sprintf(`"%d"`, head)
		if f.etag {
			w.Header().Set("ETag", tag)
			if r.Header.Get("If-None-Match") == tag {
				f.notMod++
				w.WriteHeader(http.StatusNotModified)
				return
			}
		}
		var b strings.Builder
		fmt.Fprintf(&b, "#EXTM3U\n#EXT-X-VERSION:3\n#EXT-X-TARGETDURATION:%g\n#EXT-X-MEDIA-SEQUENCE:%d\n%s", f.segDur.Seconds(), first, f.extraTags)
		q := ""
		if tok := r.URL.Query().Get("token"); tok != "" {
			q = "?token=" + tok
		}
		for s := first; s <= head; s++ {
			fmt.Fprintf(&b, "#EXTINF:%g,\n/seg/%d.ts%s\n", f.segDur.Seconds(), s, q)
		}
		if f.ended {
			b.WriteString("#EXT-X-ENDLIST\n")
		}
		_, _ = w.Write([]byte(b.String()))
	case seq >= 0:
		if tok := r.URL.Query().Get("token"); tok != "" && tok != strconv.Itoa(f.tokenGen) {
			http.Error(w, "expired", http.StatusForbidden)
			return
		}
		w.Header().Set("Content-Type", "video/mp2t")
		_, _ = w.Write(segment(seq, f.segPkts))
	default:
		http.NotFound(w, r)
	}
}

func (f *fakeLive) set(fn func(f *fakeLive)) {
	f.mu.Lock()
	fn(f)
	f.mu.Unlock()
}

func (f *fakeLive) requests() []*http.Request {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]*http.Request(nil), f.reqs...)
}

// segment builds the packets of segment seq: PID 0x100, the sequence number in bytes 8..15, counters continuous
// across segments as a real segmenter writes them, and an adaptation field on the first packet (where a PCR goes).
func segment(seq int64, n int) []byte {
	b := make([]byte, n*packetSize)
	for i := 0; i < n; i++ {
		p := b[i*packetSize : (i+1)*packetSize]
		p[0], p[1], p[2], p[3] = syncByte, 0x41, 0x00, 0x10|byte((seq*int64(n)+int64(i))&0x0f)
		if i == 0 {
			p[3] |= 0x20
			p[4], p[5] = 1, 0x00
		}
		binary.BigEndian.PutUint64(p[8:], uint64(seq))
		p[16] = byte(i)
	}
	return b
}

// collector records which segments came out, in order, and checks every chunk is whole packets.
type collector struct {
	mu     sync.Mutex
	seqs   []int64 // one entry per segment (consecutive packets of the same segment are merged)
	counts map[int64]int
	bytes  int
	raw    []byte
	bad    string
	first  time.Time
	times  []time.Time // when each chunk came
}

func (c *collector) emit(b []byte) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.first.IsZero() {
		c.first = time.Now()
	}
	c.times = append(c.times, time.Now())
	if len(b)%packetSize != 0 || len(b) > chunkSize {
		c.bad = fmt.Sprintf("chunk of %d bytes", len(b))
	}
	if c.counts == nil {
		c.counts = map[int64]int{}
	}
	for i := 0; i+packetSize <= len(b); i += packetSize {
		if b[i] != syncByte {
			c.bad = "packet without sync"
		}
		seq := int64(binary.BigEndian.Uint64(b[i+8:]))
		c.counts[seq]++
		if len(c.seqs) == 0 || c.seqs[len(c.seqs)-1] != seq {
			c.seqs = append(c.seqs, seq)
		}
	}
	c.bytes += len(b)
	c.raw = append(c.raw, b...)
}

func (c *collector) snapshot() ([]int64, map[int64]int, string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	m := map[int64]int{}
	for k, v := range c.counts {
		m[k] = v
	}
	return append([]int64(nil), c.seqs...), m, c.bad
}

// fast shortens the reader's timings for tests.
func fast(r *Reader) *Reader {
	r.t.minReload = 20 * time.Millisecond
	r.t.maxReload = 200 * time.Millisecond
	r.t.stallMin = 600 * time.Millisecond
	r.t.retryDelays = []time.Duration{10 * time.Millisecond, 20 * time.Millisecond}
	r.t.edgeMin = 0
	r.t.eventEvery = 0
	r.t.playlistTO = 2 * time.Second
	return r
}

func newTestReader(addr string, events *[]string, mu *sync.Mutex) *Reader {
	h := http.Header{}
	h.Set("Cookie", "sess="+canary)
	h.Set("X-Custom", "v-"+canary)
	return fast(New(Options{
		URL:       addr,
		UserAgent: "TestAgent/1.0",
		Header:    h,
		PickVariant: func(text string, base *url.URL) (string, error) {
			// The first rendition, resolved against the master, like media.chooseVariant does.
			for _, l := range strings.Split(text, "\n") {
				if l != "" && !strings.HasPrefix(l, "#") {
					ref, _ := url.Parse(l)
					return base.ResolveReference(ref).String(), nil
				}
			}
			return "", errors.New("none")
		},
		Event: func(msg string) {
			if events != nil {
				mu.Lock()
				*events = append(*events, msg)
				mu.Unlock()
			}
		},
	}))
}

// runFor runs the reader for d (or until it returns) and gives back its error.
func runFor(t *testing.T, r *Reader, c *collector, d time.Duration) error {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), d)
	defer cancel()
	return r.Run(ctx, c.emit)
}

// consecutive checks seqs has no repeats or gaps, except after positions listed in allowGap.
func consecutive(seqs []int64) (gaps int, repeats int) {
	seen := map[int64]bool{}
	for i, s := range seqs {
		if seen[s] {
			repeats++
		}
		seen[s] = true
		if i > 0 && s != seqs[i-1]+1 {
			gaps++
		}
	}
	return
}

func checkNoLeak(t *testing.T, before int) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for runtime.NumGoroutine() > before+2 && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if n := runtime.NumGoroutine(); n > before+2 {
		buf := make([]byte, 1<<16)
		t.Fatalf("goroutines: %d before, %d after\n%s", before, n, buf[:runtime.Stack(buf, true)])
	}
}

func TestReaderLiveWindowInOrderAndPaced(t *testing.T) {
	before := runtime.NumGoroutine()
	f := newFakeLive(t, 100*time.Millisecond, 6)
	f.set(func(f *fakeLive) { f.etag = true })
	r := newTestReader(f.srv.URL+"/live.m3u8", nil, nil)
	var c collector
	start := time.Now()
	err := runFor(t, r, &c, 2500*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	seqs, counts, bad := c.snapshot()
	if bad != "" {
		t.Fatal(bad)
	}
	if gaps, reps := consecutive(seqs); gaps != 0 || reps != 0 || len(seqs) < 15 {
		t.Fatalf("segments %v: %d gaps, %d repeats", seqs, gaps, reps)
	}
	for _, s := range seqs[:len(seqs)-1] { // the last one may be cut by the end of the test
		if counts[s] != f.segPkts {
			t.Fatalf("segment %d: %d packets", s, counts[s])
		}
	}
	// Starts at the live edge (3 segments back), not at the start of the window.
	if seqs[0] != 3 {
		t.Fatalf("first segment %d", seqs[0])
	}
	// Paced: about one segment per 100 ms, never a burst of the whole window at once.
	if c.first.Sub(start) > 500*time.Millisecond {
		t.Fatalf("first chunk after %v", c.first.Sub(start))
	}
	if n := len(seqs); n > 28 {
		t.Fatalf("%d segments in 2.5 s: not paced", n)
	}
	st := r.Stats()
	if st.Segments < 15 || st.Skipped != 0 || st.Reloads < 5 || st.TargetDuration != 0.1 {
		t.Fatalf("%+v", st)
	}
	for _, req := range f.requests() {
		if req.Header.Get("User-Agent") != "TestAgent/1.0" || req.Header.Get("Cookie") != "sess="+canary || req.Header.Get("X-Custom") == "" {
			t.Fatalf("request %s without the address headers: %v", req.URL.Path, req.Header)
		}
	}
	checkNoLeak(t, before)
}

func TestReaderVODReadsAllThenEnds(t *testing.T) {
	f := newFakeLive(t, 20*time.Millisecond, 8)
	f.set(func(f *fakeLive) { f.ended = true })
	r := newTestReader(f.srv.URL+"/live.m3u8", nil, nil)
	var c collector
	err := runFor(t, r, &c, 5*time.Second)
	if KindOf(err) != KindEnded {
		t.Fatal(err)
	}
	seqs, counts, _ := c.snapshot()
	if len(seqs) != 8 || seqs[0] != 0 || seqs[7] != 7 {
		t.Fatal(seqs)
	}
	for _, s := range seqs {
		if counts[s] != f.segPkts {
			t.Fatalf("segment %d: %d packets", s, counts[s])
		}
	}
}

func TestReaderStalledPlaylist(t *testing.T) {
	f := newFakeLive(t, 50*time.Millisecond, 5)
	f.set(func(f *fakeLive) { f.frozen, f.etag = 10, true })
	r := newTestReader(f.srv.URL+"/live.m3u8", nil, nil)
	var c collector
	start := time.Now()
	err := runFor(t, r, &c, 5*time.Second)
	if KindOf(err) != KindStalled {
		t.Fatal(err)
	}
	if el := time.Since(start); el < 600*time.Millisecond || el > 2*time.Second {
		t.Fatalf("stall reported after %v", el)
	}
	f.mu.Lock()
	notMod := f.notMod
	f.mu.Unlock()
	if notMod == 0 {
		t.Fatal("no conditional reload answered 304")
	}
	// All the segments the frozen playlist held were still sent before giving up.
	if seqs, _, _ := c.snapshot(); len(seqs) != 3 || seqs[0] != 8 || seqs[2] != 10 {
		t.Fatal(seqs)
	}
}

func TestReaderSkipsMissingSegment(t *testing.T) {
	f := newFakeLive(t, 60*time.Millisecond, 6)
	f.set(func(f *fakeLive) {
		f.hook = func(w http.ResponseWriter, r *http.Request, seq int64) bool {
			if seq == 8 {
				http.NotFound(w, r)
				return true
			}
			return false
		}
	})
	var events []string
	var mu sync.Mutex
	r := newTestReader(f.srv.URL+"/live.m3u8", &events, &mu)
	var c collector
	if err := runFor(t, r, &c, 1500*time.Millisecond); err != nil {
		t.Fatal(err)
	}
	seqs, _, _ := c.snapshot()
	for _, s := range seqs {
		if s == 8 {
			t.Fatal("missing segment sent")
		}
	}
	if gaps, reps := consecutive(seqs); gaps != 1 || reps != 0 {
		t.Fatalf("%v", seqs)
	}
	// The output stays continuous for the input analyzer, and the jump carries the discontinuity indicator.
	an := ts.NewAnalyzer(0)
	flagged := 0
	c.mu.Lock()
	for i := 0; i+packetSize <= len(c.raw); i += packetSize {
		p := c.raw[i : i+packetSize]
		an.Feed(p)
		if p[3]&0x20 != 0 && p[5]&0x80 != 0 {
			flagged++
			if int64(binary.BigEndian.Uint64(p[8:])) != 9 {
				t.Errorf("indicator on segment %d", binary.BigEndian.Uint64(p[8:]))
			}
		}
	}
	c.mu.Unlock()
	if an.Stats.CCErrors != 0 || flagged != 1 {
		t.Fatalf("%d counter errors, %d flagged packets", an.Stats.CCErrors, flagged)
	}
	if st := r.Stats(); st.Skipped != 1 || st.LastStatus == 0 {
		t.Fatalf("%+v", st)
	}
	f.mu.Lock()
	n := f.segReqs[8]
	f.mu.Unlock()
	if n != 1 {
		t.Fatalf("a 404 segment was requested %d times", n)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(events) == 0 || !strings.Contains(events[0], "skipped") {
		t.Fatal(events)
	}
}

func TestReaderGivesUpAfterManyMissingSegments(t *testing.T) {
	f := newFakeLive(t, 30*time.Millisecond, 8)
	f.set(func(f *fakeLive) {
		f.hook = func(w http.ResponseWriter, r *http.Request, seq int64) bool {
			if seq >= 0 {
				http.Error(w, "gone", http.StatusGone)
				return true
			}
			return false
		}
	})
	r := newTestReader(f.srv.URL+"/live.m3u8", nil, nil)
	var c collector
	err := runFor(t, r, &c, 5*time.Second)
	if KindOf(err) != KindGone || !strings.Contains(err.Error(), "5 segments") {
		t.Fatal(err)
	}
}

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
