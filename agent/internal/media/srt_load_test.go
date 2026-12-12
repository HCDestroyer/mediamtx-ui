//go:build load

package media

import (
	"context"
	"fmt"
	"math/rand"
	"net"
	"os"
	"runtime/pprof"
	"strconv"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	srt "github.com/datarhei/gosrt"
	"nodo/agent/internal/ts"
)

// Load test for the SRT listener output: N channels, each one a listener sending a constant stream to one caller.
// Run with:  LOAD_N=40 LOAD_SEC=10 LOAD_KBPS=4000 go test -tags load -run TestSRTLoad -v ./internal/media
// LOAD_OPTS adds options to the output URL (for example "&no_sync"); LOAD_PROF writes a CPU profile.
func envInt(k string, d int) int {
	if v, err := strconv.Atoi(os.Getenv(k)); err == nil {
		return v
	}
	return d
}

func cpuTime() time.Duration {
	var r syscall.Rusage
	_ = syscall.Getrusage(syscall.RUSAGE_SELF, &r)
	return time.Duration(r.Utime.Nano() + r.Stime.Nano())
}

// lossyProxy relays UDP between a caller (dialing listenPort) and the real listener, dropping lossPct percent of what
// the listener sends back, like a link that loses packets.
func lossyProxy(ctx context.Context, listenPort, targetPort, lossPct int) {
	front, _ := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: listenPort})
	back, _ := net.DialUDP("udp4", nil, &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: targetPort})
	var client atomic.Pointer[net.UDPAddr]
	go func() {
		<-ctx.Done()
		front.Close()
		back.Close()
	}()
	go func() {
		buf := make([]byte, 2048)
		for {
			n, a, err := front.ReadFromUDP(buf)
			if err != nil {
				return
			}
			client.Store(a)
			back.Write(buf[:n])
		}
	}()
	go func() {
		buf := make([]byte, 2048)
		for {
			n, err := back.Read(buf)
			if err != nil {
				return
			}
			if a := client.Load(); a != nil && !(buf[0]&0x80 == 0 && rand.Intn(100) < lossPct) { // only data packets are lost
				front.WriteToUDP(buf[:n], a)
			}
		}
	}()
}

func TestSRTLoad(t *testing.T) {
	n, secs, kbps := envInt("LOAD_N", 40), envInt("LOAD_SEC", 10), envInt("LOAD_KBPS", 4000)
	base := 41000
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var received atomic.Int64
	proxy, loss := os.Getenv("LOAD_LOSS") != "", envInt("LOAD_LOSS", 0)
	for i := 0; i < n; i++ {
		port := base + i
		dial := port
		if proxy {
			dial = port + 1000
			lossyProxy(ctx, dial, port, loss)
		}
		out, err := NewOutput(mustAddr(t, fmt.Sprintf("srt://127.0.0.1:%d#mode=listener&latency=2000%s", port, os.Getenv("LOAD_OPTS"))), Config{})
		if err != nil {
			t.Fatal(err)
		}
		var ins []Input
		for k := 0; k < envInt("LOAD_PEERS", 1); k++ {
			in, err := NewInput(mustAddr(t, fmt.Sprintf("srt://127.0.0.1:%d#mode=caller&latency=2000", dial)), Config{})
			if err != nil {
				t.Fatal(err)
			}
			ins = append(ins, in)
		}
		ch := make(chan []byte, 64)
		go func() {
			for ctx.Err() == nil {
				_ = out.Run(ctx, ch)
				time.Sleep(50 * time.Millisecond)
			}
		}()
		for _, in := range ins {
			go func(in Input) {
				time.Sleep(300 * time.Millisecond)
				for ctx.Err() == nil {
					_ = in.Run(ctx, func(b []byte) { received.Add(int64(len(b))) })
					time.Sleep(50 * time.Millisecond)
				}
			}(in)
		}
		go func(i int) { // a constant bit rate source: one batch of 7 packets every interval
			batch := make([]byte, 7*ts.PacketSize)
			for j := 0; j < 7; j++ {
				batch[j*ts.PacketSize] = 0x47
				batch[j*ts.PacketSize+1] = 0x01
				batch[j*ts.PacketSize+3] = 0x10
			}
			every := time.Duration(float64(len(batch)*8) / float64(kbps*1000) * float64(time.Second))
			tk := time.NewTicker(every)
			defer tk.Stop()
			var cc byte
			for {
				select {
				case <-ctx.Done():
					return
				case <-tk.C:
					b := append([]byte(nil), batch...)
					for j := 0; j < 7; j++ {
						b[j*ts.PacketSize+3] = 0x10 | cc&15
						cc++
					}
					select {
					case ch <- b:
					default:
					}
				}
			}
		}(i)
	}
	time.Sleep(3 * time.Second) // connect
	if p := os.Getenv("LOAD_PROF"); p != "" {
		f, _ := os.Create(p)
		_ = pprof.StartCPUProfile(f)
		defer pprof.StopCPUProfile()
	}
	r0, c0 := received.Load(), cpuTime()
	bc0, bp0 := srt.BatchStats()
	start := time.Now()
	time.Sleep(time.Duration(secs) * time.Second)
	el, cpu := time.Since(start).Seconds(), (cpuTime() - c0).Seconds()
	bc1, bp1 := srt.BatchStats()
	if bc1 > bc0 {
		t.Logf("sender flushes: %.0f per second, %.2f datagrams each", float64(bc1-bc0)/el, float64(bp1-bp0)/float64(bc1-bc0))
	}
	mbps := float64(received.Load()-r0) * 8 / el / 1e6
	t.Logf("N=%d: received %.0f Mbit/s (wanted %.0f), process CPU %.2f cores (sender + receiver sides)", n, mbps, float64(n*kbps)/1000, cpu/el)
}
