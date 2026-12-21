package gateway

import (
	"io"
	"net/http"
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// Many viewers of one group share one join, all of them keep receiving, and the group (and its goroutines) go away
// once they leave.
func TestManyViewersShareOneJoinAndLeaveCleanly(t *testing.T) {
	old := linger
	linger = 50 * time.Millisecond
	defer func() { linger = old }()
	const viewers = 150
	m, f, srv := newGateway(t, Config{AllowIPs: []string{"127.0.0.0/8"}})
	before := runtime.NumGoroutine()

	client := &http.Client{Transport: &http.Transport{MaxIdleConnsPerHost: viewers}}
	var got atomic.Int64
	var started, done sync.WaitGroup
	stop := make(chan struct{})
	for i := 0; i < viewers; i++ {
		started.Add(1)
		done.Add(1)
		go func() {
			defer done.Done()
			resp, err := client.Get(srv.URL + "/udp/239.10.0.1:1234")
			started.Done()
			if err != nil {
				t.Errorf("viewer: %v", err)
				return
			}
			defer resp.Body.Close()
			buf := make([]byte, 188*8)
			for {
				select {
				case <-stop:
					return
				default:
				}
				n, err := resp.Body.Read(buf)
				got.Add(int64(n))
				if err != nil {
					return
				}
			}
		}()
	}
	started.Wait()
	time.Sleep(400 * time.Millisecond)
	close(stop)
	done.Wait()
	client.CloseIdleConnections()

	if n := f.joins.Load(); n != 1 {
		t.Fatalf("joins for %d viewers: %d", viewers, n)
	}
	if got.Load() < viewers*188*20 {
		t.Fatalf("viewers received only %d bytes", got.Load())
	}
	deadline := time.Now().Add(5 * time.Second)
	for (f.active.Load() != 0 || len(m.status()) != 0) && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if f.active.Load() != 0 || len(m.status()) != 0 {
		t.Fatal("the group stayed joined after every viewer left")
	}
	for i := 0; i < 50 && runtime.NumGoroutine() > before+10; i++ {
		time.Sleep(100 * time.Millisecond)
	}
	if after := runtime.NumGoroutine(); after > before+10 {
		t.Fatalf("goroutines leaked: %d before, %d after", before, after)
	}
}

// A viewer that stops reading must not stop the others.
func TestStalledViewerDoesNotBlockTheOthers(t *testing.T) {
	_, _, srv := newGateway(t, Config{AllowIPs: []string{"127.0.0.0/8"}})
	slow, err := http.Get(srv.URL + "/udp/239.10.0.1:1234")
	if err != nil {
		t.Fatal(err)
	}
	defer slow.Body.Close() // never read

	fast, err := http.Get(srv.URL + "/udp/239.10.0.1:1234")
	if err != nil {
		t.Fatal(err)
	}
	defer fast.Body.Close()
	deadline := time.Now().Add(3 * time.Second)
	total := 0
	buf := make([]byte, 64*1024)
	for total < 188*400 && time.Now().Before(deadline) {
		n, err := fast.Body.Read(buf)
		total += n
		if err != nil && err != io.EOF {
			t.Fatal(err)
		}
	}
	if total < 188*400 { // the fake source sends ~94 KB/s
		t.Fatalf("the reading viewer got only %d bytes in 3 s next to a stalled one", total)
	}
}
