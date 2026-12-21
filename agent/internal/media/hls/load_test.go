package hls

import (
	"runtime"
	"sync"
	"testing"
	"time"
)

// Many readers of the same playlist at once (several services fed from one origin) each get their segments in order,
// without gaps or repeats, and none leaves goroutines behind.
func TestManyReadersOfOneOriginStayInOrderAndLeaveNothing(t *testing.T) {
	before := runtime.NumGoroutine()
	f := newFakeLive(t, 100*time.Millisecond, 6)
	const readers = 40
	var wg sync.WaitGroup
	results := make([]*collector, readers)
	errs := make([]error, readers)
	for i := 0; i < readers; i++ {
		wg.Add(1)
		results[i] = &collector{}
		go func(i int) {
			defer wg.Done()
			r := newTestReader(f.srv.URL+"/live.m3u8", nil, nil)
			errs[i] = runFor(t, r, results[i], 2*time.Second)
		}(i)
	}
	wg.Wait()
	for i, c := range results {
		if errs[i] != nil {
			t.Fatalf("reader %d: %v", i, errs[i])
		}
		seqs, _, bad := c.snapshot()
		if bad != "" {
			t.Fatalf("reader %d: %s", i, bad)
		}
		if gaps, reps := consecutive(seqs); gaps != 0 || reps != 0 || len(seqs) < 10 {
			t.Fatalf("reader %d: segments %v: %d gaps, %d repeats", i, seqs, gaps, reps)
		}
	}
	checkNoLeak(t, before)
}
