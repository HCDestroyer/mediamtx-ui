package host

import (
	"context"
	"crypto/sha256"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"sync/atomic"
	"time"
)

// BenchResult is what a quick self-test measured. It stresses the machine for a few seconds, so it is run on demand.
type BenchResult struct {
	Cores   int `json:"cores"`
	Seconds int `json:"seconds"`
	// CPUMBps is SHA-256 throughput summed over all cores: a stand-in for how much stream processing fits.
	CPUMBps float64 `json:"cpuMBps"`
	// DiskWriteMBps and DiskReadMBps are sequential speeds in the checked directory (0 when it was not tested).
	DiskWriteMBps float64 `json:"diskWriteMBps"`
	DiskReadMBps  float64 `json:"diskReadMBps"`
	// LoopbackPPS and LoopbackMbps are UDP datagrams of 1316 bytes sent and received over the loopback.
	LoopbackPPS  float64 `json:"loopbackPps"`
	LoopbackMbps float64 `json:"loopbackMbps"`
	LoopbackLoss float64 `json:"loopbackLossPct"`
	// Channels8Mbps estimates how many 8 Mbit/s channels the weakest measured resource could carry, with 30 % spare.
	Channels8Mbps int      `json:"channels8Mbps"`
	Limit         string   `json:"limit"` // cpu, disk or network: what runs out first
	Notes         []string `json:"notes"`
}

var benchBusy atomic.Bool

// ErrBenchBusy is returned while another benchmark is running.
var ErrBenchBusy = fmt.Errorf("a benchmark is already running")

// Benchmark measures CPU, disk (in dir, "" skips it) and UDP loopback for about `seconds` seconds in total.
func Benchmark(ctx context.Context, dir string, seconds int) (BenchResult, error) {
	if !benchBusy.CompareAndSwap(false, true) {
		return BenchResult{}, ErrBenchBusy
	}
	defer benchBusy.Store(false)
	seconds = min(max(seconds, 3), 20)
	per := time.Duration(seconds) * time.Second / 3
	r := BenchResult{Cores: runtime.NumCPU(), Seconds: seconds}

	r.CPUMBps = benchCPU(ctx, per)
	if dir != "" {
		var err error
		r.DiskWriteMBps, r.DiskReadMBps, err = benchDisk(ctx, dir, per)
		if err != nil {
			r.Notes = append(r.Notes, "disk: "+err.Error())
		}
	}
	var err error
	r.LoopbackPPS, r.LoopbackMbps, r.LoopbackLoss, err = benchLoopback(ctx, per)
	if err != nil {
		r.Notes = append(r.Notes, "network: "+err.Error())
	}
	if ctx.Err() != nil {
		return r, ctx.Err()
	}

	// Rough capacity: a channel of 8 Mbit/s is 1 MB/s through the pipeline. The CPU figure is divided by 40 because
	// parsing, stabilising and copying a stream costs far more than hashing it.
	cpuCh := r.CPUMBps / 40
	netCh := r.LoopbackMbps / 8 / 2 // each channel is received and sent once
	limit, ch := "cpu", cpuCh
	if netCh > 0 && netCh < ch {
		limit, ch = "network", netCh
	}
	if r.DiskWriteMBps > 0 {
		if d := r.DiskWriteMBps; d < ch { // recording every channel: 1 MB/s each
			limit, ch = "disk", d
		}
	}
	r.Channels8Mbps = int(ch * 0.7)
	r.Limit = limit
	return r, nil
}

func benchCPU(ctx context.Context, d time.Duration) float64 {
	deadline := time.Now().Add(d)
	var total atomic.Uint64
	var wg sync.WaitGroup
	for i := 0; i < runtime.NumCPU(); i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			buf := make([]byte, 64<<10)
			var done uint64
			for time.Now().Before(deadline) && ctx.Err() == nil {
				for j := 0; j < 16; j++ {
					sha256.Sum256(buf)
					done += uint64(len(buf))
				}
			}
			total.Add(done)
		}()
	}
	wg.Wait()
	return float64(total.Load()) / (1 << 20) / d.Seconds()
}

func benchDisk(ctx context.Context, dir string, d time.Duration) (write, read float64, err error) {
	path := filepath.Join(dir, ".nodo-bench")
	defer os.Remove(path)
	f, err := os.Create(path)
	if err != nil {
		return 0, 0, err
	}
	block := make([]byte, 1<<20)
	for i := range block {
		block[i] = byte(i * 7)
	}
	const maxBlocks = 512 // never more than 512 MB
	start := time.Now()
	n := 0
	for n < maxBlocks && time.Since(start) < d/2 && ctx.Err() == nil {
		if _, err = f.Write(block); err != nil {
			f.Close()
			return 0, 0, err
		}
		n++
	}
	if err = f.Sync(); err != nil {
		f.Close()
		return 0, 0, err
	}
	write = float64(n) / time.Since(start).Seconds()
	f.Close()

	// Reading straight back mostly measures the page cache; it still shows the file system overhead.
	rf, err := os.Open(path)
	if err != nil {
		return write, 0, err
	}
	defer rf.Close()
	start = time.Now()
	read1 := 0
	for ctx.Err() == nil {
		m, e := rf.Read(block)
		read1 += m
		if e != nil {
			break
		}
	}
	read = float64(read1) / (1 << 20) / max(time.Since(start).Seconds(), 1e-6)
	return write, read, nil
}

func benchLoopback(ctx context.Context, d time.Duration) (pps, mbps, loss float64, err error) {
	rx, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		return 0, 0, 0, err
	}
	defer rx.Close()
	_ = rx.SetReadBuffer(8 << 20)
	tx, err := net.DialUDP("udp4", nil, rx.LocalAddr().(*net.UDPAddr))
	if err != nil {
		return 0, 0, 0, err
	}
	defer tx.Close()

	var got atomic.Uint64
	stop := make(chan struct{})
	go func() {
		buf := make([]byte, 2048)
		for {
			rx.SetReadDeadline(time.Now().Add(200 * time.Millisecond))
			if _, _, e := rx.ReadFromUDP(buf); e != nil {
				select {
				case <-stop:
					return
				default:
					continue
				}
			}
			got.Add(1)
		}
	}()
	payload := make([]byte, 1316)
	var sent uint64
	start := time.Now()
	for time.Since(start) < d && ctx.Err() == nil {
		for i := 0; i < 64; i++ {
			if _, e := tx.Write(payload); e == nil {
				sent++
			}
		}
		time.Sleep(50 * time.Microsecond) // paced: a burst of microseconds would only measure the socket buffer
	}
	time.Sleep(150 * time.Millisecond)
	close(stop)
	el := time.Since(start).Seconds()
	recv := got.Load()
	if sent > 0 {
		loss = 100 * float64(sent-min(sent, recv)) / float64(sent)
	}
	return float64(recv) / el, float64(recv) * 1316 * 8 / el / 1e6, loss, nil
}
