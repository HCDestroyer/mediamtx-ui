//go:build !windows

package media

import (
	"context"
	"encoding/binary"
	"fmt"
	"math"
	"net"
	"strings"
	"syscall"
	"testing"
	"time"

	"nodo/agent/internal/ts"
)

// numbered returns n packets of a PCR stream whose payload carries the packet's sequence number.
func numbered(start, n, kbps int) []byte {
	b := pcrStream(start, n, kbps)
	for i := 0; i < n; i++ {
		p := b[i*ts.PacketSize : (i+1)*ts.PacketSize]
		binary.BigEndian.PutUint32(p[ts.PacketSize-4:], uint32(start+i))
	}
	return b
}

type arrival struct {
	at  time.Time
	seq []uint32
}

// runUDP sends `seconds` of a kbps stream, delivered in 100 ms bursts, through a udp output with the given
// options and returns what a receiver on loopback saw, plus the CPU time the process used.
func runUDP(t *testing.T, opts string, kbps, seconds int, tick time.Duration) ([]arrival, time.Duration) {
	t.Helper()
	rx, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer rx.Close()
	_ = rx.SetReadBuffer(8 << 20)
	port := rx.LocalAddr().(*net.UDPAddr).Port
	out, err := NewOutput(mustAddr(t, fmt.Sprintf("udp://127.0.0.1:%d%s", port, opts)), Config{})
	if err != nil {
		t.Fatal(err)
	}
	old := paceTick
	paceTick = tick
	defer func() { paceTick = old }()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	in := make(chan []byte, 64)
	go func() { _ = out.Run(ctx, in) }()
	var got []arrival
	done := make(chan struct{})
	go func() {
		defer close(done)
		buf := make([]byte, 2048)
		for {
			_ = rx.SetReadDeadline(time.Now().Add(1500 * time.Millisecond))
			n, _, err := rx.ReadFromUDP(buf)
			if err != nil {
				return
			}
			a := arrival{at: time.Now()}
			for off := 0; off+ts.PacketSize <= n; off += ts.PacketSize {
				a.seq = append(a.seq, binary.BigEndian.Uint32(buf[off+ts.PacketSize-4:]))
			}
			got = append(got, a)
		}
	}()
	var ru0, ru1 syscall.Rusage
	_ = syscall.Getrusage(syscall.RUSAGE_SELF, &ru0)
	perBurst := kbps * 1000 / 8 / ts.PacketSize / 10 // 100 ms worth
	next := 0
	start := time.Now()
	for i := 0; i < seconds*10; i++ {
		in <- numbered(next, perBurst, kbps)
		next += perBurst
		time.Sleep(time.Until(start.Add(time.Duration(i+1) * 100 * time.Millisecond)))
	}
	_ = syscall.Getrusage(syscall.RUSAGE_SELF, &ru1)
	cpu := time.Duration(ru1.Utime.Nano()+ru1.Stime.Nano()-ru0.Utime.Nano()-ru0.Stime.Nano()) * time.Nanosecond
	<-done
	return got, cpu
}

// spacing returns the coefficient of variation of the gaps between datagrams and the longest run of datagrams that
// left less than 150 µs apart (a burst), ignoring the first two seconds.
func spacing(got []arrival) (cv float64, burst int) {
	var gaps []float64
	run := 0
	for i := 1; i < len(got); i++ {
		if got[i].at.Sub(got[0].at) < 3*time.Second {
			continue
		}
		g := got[i].at.Sub(got[i-1].at)
		gaps = append(gaps, g.Seconds())
		if g < 150*time.Microsecond {
			run++
			burst = max(burst, run)
		} else {
			run = 0
		}
	}
	var mean float64
	for _, g := range gaps {
		mean += g
	}
	mean /= float64(len(gaps))
	var v float64
	for _, g := range gaps {
		v += (g - mean) * (g - mean)
	}
	return math.Sqrt(v/float64(len(gaps))) / mean, burst
}

func inOrder(t *testing.T, got []arrival, want int) {
	t.Helper()
	next := uint32(0)
	n := 0
	for _, a := range got {
		for _, s := range a.seq {
			if s != next {
				t.Fatalf("packet %d arrived where %d was expected", s, next)
			}
			next++
			n++
		}
	}
	if n < want*95/100 {
		t.Fatalf("only %d of %d packets arrived", n, want)
	}
}

func TestUDPPacingSpreadsBurstsOnLoopback(t *testing.T) {
	if testing.Short() {
		t.Skip("real-time test")
	}
	const kbps, secs = 8000, 6
	total := kbps * 1000 / 8 / ts.PacketSize * secs
	type result struct {
		name  string
		cv    float64
		burst int
		cpu   time.Duration
	}
	var rs []result
	for _, c := range []struct {
		name, opts string
		tick       time.Duration
	}{
		{"off (pace=0)", "#pace=0", 5 * time.Millisecond},
		{"on, 5 ms tick", "", 5 * time.Millisecond},
		{"on, 2 ms tick", "", 2 * time.Millisecond},
	} {
		got, cpu := runUDP(t, c.opts, kbps, secs, c.tick)
		inOrder(t, got, total)
		cv, burst := spacing(got)
		rs = append(rs, result{c.name, cv, burst, cpu})
		t.Logf("%-14s datagram gap CV %.2f, longest burst %3d datagrams, cpu %v", c.name, cv, burst, cpu.Round(time.Millisecond))
	}
	off, on := rs[0], rs[1]
	if on.cv >= off.cv {
		t.Fatalf("pacing did not even out the datagrams: CV %.2f with it, %.2f without", on.cv, off.cv)
	}
	// The longest burst is the noisiest figure on a shared runner (one descheduled receiver makes a burst), so the
	// best paced setting is compared, not each one.
	best := min(on.burst, rs[2].burst)
	if best >= off.burst {
		t.Fatalf("pacing did not shorten bursts: %d with it (best of two ticks), %d without", best, off.burst)
	}
}

func TestUDPOutputSetsTheTypeOfService(t *testing.T) {
	for _, c := range []struct {
		opts string
		want int
	}{{"#dscp=46", 46 << 2}, {"#tos=160", 160}, {"#dscp=0", 0}} {
		seen := make(chan *net.UDPConn, 1)
		udpSocketHook = func(c *net.UDPConn) { seen <- c }
		out, err := NewOutput(mustAddr(t, "udp://127.0.0.1:9"+c.opts), Config{})
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithCancel(context.Background())
		in := make(chan []byte)
		done := make(chan struct{})
		go func() { _ = out.Run(ctx, in); close(done) }()
		select {
		case conn := <-seen:
			got, err := getTOS(conn)
			if err != nil || got != c.want {
				t.Errorf("%s: TOS is %d (%v), want %d", c.opts, got, err, c.want)
			}
		case <-time.After(3 * time.Second):
			t.Errorf("%s: the output never opened its socket", c.opts)
		}
		cancel()
		<-done
		udpSocketHook = nil
	}
}

func TestUDPPaceOptionsAreValidated(t *testing.T) {
	for opt, want := range map[string]string{
		"#dscp=64": "dscp", "#dscp=-1": "dscp", "#tos=256": "tos", "#dscp=10&tos=20": "not both",
		"#pace=2": "pace", "#rate=-5": "rate", "#rate=abc": "rate",
	} {
		_, err := NewOutput(mustAddr(t, "udp://127.0.0.1:9"+opt), Config{})
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: want an error mentioning %q, got %v", opt, want, err)
		}
	}
	for _, ok := range []string{"#pace=1", "#pace=0", "#rate=8000", "#dscp=46&rate=4000&delay=300", "#no_sync&dscp=8"} {
		if _, err := NewOutput(mustAddr(t, "udp://127.0.0.1:9"+ok), Config{}); err != nil {
			t.Errorf("%s: %v", ok, err)
		}
	}
}

func TestUDPFixedRatePacingSpreadsBurstsOnLoopback(t *testing.T) {
	if testing.Short() {
		t.Skip("real-time test")
	}
	const kbps, secs = 6000, 5
	total := kbps * 1000 / 8 / ts.PacketSize * secs
	offGot, _ := runUDP(t, "#pace=0", kbps, secs, 5*time.Millisecond)
	onGot, _ := runUDP(t, "#rate=6000", kbps, secs, 5*time.Millisecond)
	inOrder(t, onGot, total)
	offCV, offBurst := spacing(offGot)
	onCV, onBurst := spacing(onGot)
	t.Logf("pace=0: CV %.2f burst %d; rate=6000: CV %.2f burst %d", offCV, offBurst, onCV, onBurst)
	if onCV >= offCV || onBurst >= offBurst {
		t.Fatalf("a fixed rate did not even out the datagrams")
	}
}
