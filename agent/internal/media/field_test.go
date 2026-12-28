//go:build field

package media

import (
	"context"
	"flag"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"strings"
	"sync"
	"testing"
	"time"

	"nodo/agent/internal/addr"
)

var (
	fieldAt  = flag.String("at", "", "address to receive at")
	fieldFor = flag.Duration("for", 0, "how long to receive; 0 is until it is interrupted")
)

// TestFieldReception receives what a real sender sends until it is interrupted, and says how it came.
func TestFieldReception(t *testing.T) {
	a, err := addr.Parse("srtla://" + *fieldAt + "#latency=2000&passphrase=0123456789ab&streamid=movil")
	if err != nil {
		t.Fatal(err)
	}
	in, err := NewInput(a, Config{})
	if err != nil {
		t.Fatal(err)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if *fieldFor > 0 {
		time.AfterFunc(*fieldFor, stop)
	}
	var mu sync.Mutex
	got := make([]byte, 0, 256<<20) // growing it would hold the input for a while
	cc, seen, errs := [8192]int8{}, [8192]bool{}, 0
	var last *LinkStats
	go func() {
		for ctx.Err() == nil {
			if st := in.(LinkReporter).LinkStats(); st != nil && len(st.Conns) > 0 {
				mu.Lock()
				if last != nil && st.Dropped > last.Dropped {
					t.Logf("%s: %d dropped", time.Now().Format("05.0"), st.Dropped-last.Dropped)
				}
				last = st
				mu.Unlock()
			}
			time.Sleep(time.Second)
		}
	}()
	for ctx.Err() == nil {
		_ = in.Run(ctx, func(b []byte) {
			mu.Lock()
			defer mu.Unlock()
			got = append(got, b...)
			for ; len(b) >= 188; b = b[188:] {
				pid := int(b[1]&0x1F)<<8 | int(b[2])
				c := int8(b[3] & 15)
				if pid != 0x1FFF && b[3]&0x10 != 0 {
					if seen[pid] && c != (cc[pid]+1)&15 {
						errs++
						if errs < 20 {
							t.Logf("%s: at %.1f MB, pid %d goes from %d to %d", time.Now().Format("05.0"), float64(len(got))/1e6, pid, cc[pid], c)
						}
					}
					cc[pid], seen[pid] = c, true
				}
			}
		})
	}
	mu.Lock()
	defer mu.Unlock()
	p := exec.Command("ffprobe", "-v", "quiet", "-count_frames", "-select_streams", "v", "-show_entries", "stream=codec_name,nb_read_frames", "-of", "csv=p=0", "-")
	p.Stdin = strings.NewReader(string(got))
	out, _ := p.CombinedOutput()
	t.Logf("%.1f MB, %d continuity errors, video %s", float64(len(got))/1e6, errs, strings.Fields(string(out)))
	if last != nil {
		t.Logf("dropped %d, retransmitted %d", last.Dropped, last.Retransmitted)
	}
}

// TestFieldSend sends the MPEG-TS of the standard input by every network of the computer, as a channel's output does. An
// address that is whole (srt://…) is used as it is.
func TestFieldSend(t *testing.T) {
	to := *fieldAt
	if !strings.Contains(to, "://") {
		to = "srtla://" + to + "#latency=2000&passphrase=0123456789ab&streamid=movil"
	}
	a, err := addr.Parse(to)
	if err != nil {
		t.Fatal(err)
	}
	out, err := NewOutput(a, Config{})
	if err != nil {
		t.Fatal(err)
	}
	in := make(chan []byte, 256)
	ended := time.Now()
	go func() {
		defer close(in)
		for {
			b := make([]byte, 7*188)
			if _, err := io.ReadFull(os.Stdin, b); err != nil {
				ended = time.Now()
				time.Sleep(3 * time.Second)
				return
			}
			in <- b
			if time.Since(ended) > 5*time.Second {
				ended = time.Now()
				if st := out.(LinkReporter).LinkStats(); st != nil && len(st.Conns) > 0 {
					for _, l := range st.Conns[0].Links {
						t.Logf("%s %.1f Mbit/s %.0f%%", l.Remote, l.Mbps, l.Share)
					}
				}
			}
		}
	}()
	if err := out.Run(t.Context(), in); err != nil {
		t.Fatal(err)
	}
}
