// Command radio-load connects many listeners to a Nodo Radio station and says whether each one keeps up: the time
// to the first audio byte, the rate each listener gets against the station's, stalls, and failures. With -pid on
// Linux it also follows the agent's CPU and memory. It is a development tool, not part of any edition.
//
//	radio-load -url http://127.0.0.1:8000/live -n 10000 -ramp 20s -for 60s -kbps 128 -pid $(pidof nodo-agent)
package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"net"
	"net/url"
	"os"
	"os/signal"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

type listener struct {
	bytes     atomic.Int64
	last      atomic.Int64 // unix nanoseconds of the last read
	stalls    atomic.Int32
	connected atomic.Bool
	firstByte time.Duration
	prev      int64 // bytes at the previous report (reporter only)
}

type stats struct {
	mu       sync.Mutex
	failures map[string]int
	first    []time.Duration
}

func (s *stats) fail(why string) {
	s.mu.Lock()
	s.failures[why]++
	s.mu.Unlock()
}

func main() {
	target := flag.String("url", "http://127.0.0.1:8000/live", "the station's address")
	n := flag.Int("n", 1000, "listeners")
	ramp := flag.Duration("ramp", 10*time.Second, "time to connect them all")
	dur := flag.Duration("for", 60*time.Second, "how long to listen once all are connected")
	kbps := flag.Int("kbps", 128, "the station's bitrate, to judge each listener's rate")
	meta := flag.Bool("meta", false, "ask for ICY titles (Icy-MetaData: 1)")
	every := flag.Duration("every", 5*time.Second, "report interval")
	pid := flag.Int("pid", 0, "the agent's process id, to follow its CPU and memory (Linux)")
	phones := flag.Int("hls", 0, "players that listen by HLS besides the listeners")
	flag.Parse()

	u, err := url.Parse(*target)
	if err != nil || u.Host == "" {
		fmt.Fprintln(os.Stderr, "bad -url")
		os.Exit(2)
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	defer cancel()
	st := &stats{failures: map[string]int{}}
	ls := make([]*listener, *n)
	for i := range ls {
		ls[i] = &listener{}
	}
	var wg sync.WaitGroup
	start := time.Now()
	gap := *ramp / time.Duration(max(*n, 1))
	go func() {
		for i := range ls {
			wg.Add(1)
			go func(l *listener) {
				defer wg.Done()
				listen(ctx, u, *meta, l, st)
			}(ls[i])
			if gap > 0 {
				time.Sleep(gap)
			}
			if ctx.Err() != nil {
				return
			}
		}
	}()

	hs := &hlsStats{failures: map[string]int{}}
	for i := range *phones {
		wg.Add(1)
		go func() {
			defer wg.Done()
			select {
			case <-ctx.Done():
			case <-time.After(*ramp * time.Duration(i) / time.Duration(*phones)):
				watch(ctx, u, i, hs)
			}
		}()
	}

	proc := newProcWatch(*pid)
	end := start.Add(*ramp + *dur)
	t := time.NewTicker(*every)
	defer t.Stop()
	var worst float64 = 1
	prevAt := time.Now()
	for ctx.Err() == nil && time.Now().Before(end) {
		select {
		case <-ctx.Done():
		case <-t.C:
		}
		now := time.Now()
		window := now.Sub(prevAt).Seconds()
		prevAt = now
		var rates []float64
		connected, stalled := 0, 0
		var total int64
		for _, l := range ls {
			if !l.connected.Load() {
				continue
			}
			connected++
			b := l.bytes.Load()
			rates = append(rates, float64(b-l.prev)*8/1000/window)
			total += b - l.prev
			l.prev = b
			if time.Since(time.Unix(0, l.last.Load())) > 2*time.Second {
				stalled++
			}
		}
		sort.Float64s(rates)
		line := fmt.Sprintf("%5.0fs  connected %5d  stalled %4d  out %7.1f Mbit/s", now.Sub(start).Seconds(), connected, stalled,
			float64(total)*8/1e6/window)
		if len(rates) > 0 {
			p1, p50 := rates[len(rates)/100], rates[len(rates)/2]
			line += fmt.Sprintf("  per listener: min %5.1f  p1 %5.1f  p50 %5.1f kbit/s", rates[0], p1, p50)
			// Judged once the ramp is over: a listener just connected gets its burst, then the live rate.
			if now.After(start.Add(*ramp + 2**every)) {
				worst = min(worst, p1/float64(*kbps))
			}
		}
		line += proc.line()
		st.mu.Lock()
		if len(st.failures) > 0 {
			line += fmt.Sprintf("  failures %v", st.failures)
		}
		st.mu.Unlock()
		fmt.Println(line)
	}
	cancel()
	wg.Wait()

	st.mu.Lock()
	defer st.mu.Unlock()
	sort.Slice(st.first, func(i, j int) bool { return st.first[i] < st.first[j] })
	stalls := 0
	for _, l := range ls {
		stalls += int(l.stalls.Load())
	}
	fmt.Printf("\nlisteners %d, connected %d, failures %v, stalls over 2 s %d\n", *n, len(st.first), st.failures, stalls)
	if k := len(st.first); k > 0 {
		fmt.Printf("time to first audio byte: p50 %v  p99 %v  max %v\n", st.first[k/2].Round(100*time.Microsecond),
			st.first[k*99/100].Round(100*time.Microsecond), st.first[k-1].Round(100*time.Microsecond))
	}
	fmt.Printf("slowest 1%% of listeners got %.0f%% of the station's rate\n", worst*100)
	fmt.Print(proc.summary())
	phonesOK := true
	if *phones > 0 {
		var line string
		line, phonesOK = hs.report()
		fmt.Println(line)
	}
	if !phonesOK || len(st.failures) > 0 || len(st.first) < *n || worst < 0.9 || stalls > 0 {
		os.Exit(1)
	}
}

// listen is one player: a GET, the answer's header, then audio until the context ends.
func listen(ctx context.Context, u *url.URL, meta bool, l *listener, st *stats) {
	t0 := time.Now()
	d := net.Dialer{Timeout: 10 * time.Second}
	c, err := d.DialContext(ctx, "tcp", u.Host)
	if err != nil {
		st.fail(short(err))
		return
	}
	defer c.Close()
	go func() { <-ctx.Done(); c.Close() }()
	req := "GET " + u.RequestURI() + " HTTP/1.0\r\nHost: " + u.Host + "\r\nUser-Agent: radio-load\r\n"
	if meta {
		req += "Icy-MetaData: 1\r\n"
	}
	if _, err := c.Write([]byte(req + "\r\n")); err != nil {
		st.fail(short(err))
		return
	}
	_ = c.SetReadDeadline(time.Now().Add(10 * time.Second))
	br := bufio.NewReaderSize(c, 16<<10)
	status, err := br.ReadString('\n')
	if err != nil || !strings.Contains(status, " 200") {
		st.fail("answer " + strings.TrimSpace(status) + short(err))
		return
	}
	for {
		h, err := br.ReadString('\n')
		if err != nil {
			st.fail("header " + short(err))
			return
		}
		if strings.TrimSpace(h) == "" {
			break
		}
	}
	buf := make([]byte, 16<<10)
	first := true
	for {
		_ = c.SetReadDeadline(time.Now().Add(15 * time.Second))
		k, err := br.Read(buf)
		if k > 0 {
			now := time.Now()
			if first {
				first = false
				l.firstByte = now.Sub(t0)
				st.mu.Lock()
				st.first = append(st.first, l.firstByte)
				st.mu.Unlock()
				l.connected.Store(true)
			} else if gap := now.Sub(time.Unix(0, l.last.Load())); gap > 2*time.Second {
				l.stalls.Add(1)
			}
			l.last.Store(now.UnixNano())
			l.bytes.Add(int64(k))
		}
		if err != nil {
			if ctx.Err() == nil {
				st.fail("read " + short(err))
			}
			l.connected.Store(false)
			return
		}
	}
}

func short(err error) string {
	if err == nil {
		return ""
	}
	var ne net.Error
	if errors.As(err, &ne) && ne.Timeout() {
		return "timeout"
	}
	s := err.Error()
	if i := strings.LastIndex(s, ": "); i >= 0 {
		s = s[i+2:]
	}
	return s
}

// procWatch follows a process's CPU time and resident memory through /proc (Linux).
type procWatch struct {
	pid     int
	lastCPU float64
	lastAt  time.Time
	peakRSS int64
	cpus    []float64
}

func newProcWatch(pid int) *procWatch {
	p := &procWatch{pid: pid}
	if pid > 0 {
		p.lastCPU, _ = p.cpu()
		p.lastAt = time.Now()
	}
	return p
}

// cpu is the process's user+system time in seconds (clock ticks of 100 Hz, the Linux default).
func (p *procWatch) cpu() (float64, bool) {
	b, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", p.pid))
	if err != nil {
		return 0, false
	}
	s := string(b)
	f := strings.Fields(s[strings.LastIndexByte(s, ')')+2:])
	if len(f) < 13 {
		return 0, false
	}
	ut, _ := strconv.ParseFloat(f[11], 64)
	sy, _ := strconv.ParseFloat(f[12], 64)
	return (ut + sy) / 100, true
}

func (p *procWatch) rss() int64 {
	b, err := os.ReadFile(fmt.Sprintf("/proc/%d/status", p.pid))
	if err != nil {
		return 0
	}
	for _, line := range strings.Split(string(b), "\n") {
		if v, ok := strings.CutPrefix(line, "VmRSS:"); ok {
			kb, _ := strconv.ParseInt(strings.Fields(v)[0], 10, 64)
			return kb << 10
		}
	}
	return 0
}

func (p *procWatch) line() string {
	if p.pid == 0 {
		return ""
	}
	c, ok := p.cpu()
	if !ok {
		return "  (agent gone)"
	}
	now := time.Now()
	pct := (c - p.lastCPU) / now.Sub(p.lastAt).Seconds() * 100
	p.lastCPU, p.lastAt = c, now
	p.cpus = append(p.cpus, pct)
	r := p.rss()
	p.peakRSS = max(p.peakRSS, r)
	return fmt.Sprintf("  agent CPU %5.1f%%  RSS %4d MiB", pct, r>>20)
}

func (p *procWatch) summary() string {
	if p.pid == 0 || len(p.cpus) == 0 {
		return ""
	}
	sum, peak := 0.0, 0.0
	for _, c := range p.cpus {
		sum += c
		peak = max(peak, c)
	}
	return fmt.Sprintf("agent CPU: mean %.1f%%  peak %.1f%% (100%% = one core); peak RSS %d MiB\n", sum/float64(len(p.cpus)), peak, p.peakRSS>>20)
}
