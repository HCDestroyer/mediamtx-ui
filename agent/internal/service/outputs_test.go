package service

import (
	"bytes"
	"context"
	"fmt"
	"runtime"
	"strings"
	"testing"
	"time"

	"nodo/agent/internal/addr"
	"nodo/agent/internal/media"
	"nodo/agent/internal/testutil"
	"nodo/agent/internal/ts"
)

func udpOut(port int) Output { return Output{URL: fmt.Sprintf("udp://127.0.0.1:%d", port)} }

// endless is a stream that can be played over and over without a jump in its continuity counters.
func endless(data []byte) []byte {
	out := bytes.Repeat(data, 16)
	next := map[uint16]byte{}
	for off := 0; off+ts.PacketSize <= len(out); off += ts.PacketSize {
		p := out[off : off+ts.PacketSize]
		pid := ts.PID(p)
		if p[3]&0x10 == 0 { // without payload it does not count
			p[3] = p[3]&0xf0 | (next[pid]+15)&0x0f
			continue
		}
		p[3] = p[3]&0xf0 | next[pid]
		next[pid] = (next[pid] + 1) & 0x0f
	}
	return out
}

// onAir is a channel with a signal, sent to the given outputs.
func onAir(t *testing.T, passthrough bool, outs ...Output) (*Manager, Service) {
	t.Helper()
	in := freePort(t)
	s := startSender(t, endless(testutil.MakeTS(t, 1331, []string{"eng", "spa"}, 2)), in, 1500)
	t.Cleanup(s.Stop)
	m, _ := newManager(t)
	svc := testService(in, freePort(t), 1)
	svc.Outputs, svc.Passthrough = outs, passthrough
	if _, err := m.Create(svc); err != nil {
		t.Fatal(err)
	}
	return m, svc
}

func (c *collector) flows(t *testing.T, what string) {
	t.Helper()
	_, _, before := c.snapshot()
	waitFor(t, what, 5*time.Second, func() bool { _, _, n := c.snapshot(); return n > before+200 })
}

// Changing an output is felt by that one alone: the others, the inputs and who watches by HTTP go on.
func TestChangingAnOutputDoesNotCutTheOthers(t *testing.T) {
	for _, pass := range []bool{false, true} {
		t.Run(fmt.Sprintf("passthrough=%v", pass), func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			a, b, c := freePort(t), freePort(t), freePort(t)
			program := uint16(100)
			if pass {
				program = 0
			}
			ca, cb, cc := startCollectorFor(t, ctx, a, program), startCollectorFor(t, ctx, b, program), startCollectorFor(t, ctx, c, program)
			m, svc := onAir(t, pass, udpOut(a), udpOut(b))
			first := m.items[svc.ID].rt
			viewer, ok := first.hub.Subscribe()
			if !ok {
				t.Fatal("no viewers taken")
			}
			defer viewer.Close()
			go func() {
				for range viewer.Data {
				}
			}()
			ca.flows(t, "the first output")
			cb.flows(t, "the second output")
			_, before, _ := ca.snapshot()

			set := func(outs ...Output) View {
				t.Helper()
				svc.Outputs = outs
				v, err := m.Update(svc)
				if err != nil {
					t.Fatal(err)
				}
				if m.items[svc.ID].rt != first {
					t.Fatal("the channel started again")
				}
				if len(v.Status.Outputs) != len(outs) {
					t.Fatalf("status of %d outputs, want %d", len(v.Status.Outputs), len(outs))
				}
				return v
			}
			set(udpOut(a), udpOut(c)) // the second goes to another place
			cc.flows(t, "the new place")
			_, _, stopped := cb.snapshot()
			ca.flows(t, "the first one, after the change")
			if _, _, n := cb.snapshot(); n > stopped+50 {
				t.Errorf("the old place still gets the stream: %d packets more", n-stopped)
			}
			set(udpOut(c), udpOut(a), udpOut(b)) // one more, and in another order
			cb.flows(t, "the added one")
			svc.Name = "Otro nombre" // in the same change
			v := set(udpOut(a))
			if v.Service.Name != "Otro nombre" || !strings.HasSuffix(v.Status.Outputs[0].URL, fmt.Sprint(a)) {
				t.Errorf("after taking two out: %+v", v.Status.Outputs)
			}
			ca.flows(t, "the first one, at the end")
			if _, errs, _ := ca.snapshot(); errs != before {
				t.Errorf("the output that nobody touched lost packets: %d continuity errors", errs-before)
			}
			if st := first.Status(); st.Outputs[0].Dropped != 0 || st.Viewers != 1 {
				t.Errorf("dropped %d, viewers %d", st.Outputs[0].Dropped, st.Viewers)
			}
			svc.Outputs = nil // none is valid too
			if set(); m.items[svc.ID].rt != first {
				t.Error("without outputs it started again")
			}
		})
	}
}

// The new one needs the port the old one has.
func TestAnOutputChangesOnTheSamePort(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	a, p := freePort(t), freePort(t)
	ca := startCollector(t, ctx, a)
	listen := func(pass string) Output {
		return Output{URL: fmt.Sprintf("srt://127.0.0.1:%d#mode=listener&latency=120&passphrase=%s", p, pass)}
	}
	m, svc := onAir(t, false, udpOut(a), listen("0123456789ab"))
	receive := func(pass string) {
		t.Helper()
		ad, _ := addr.Parse(fmt.Sprintf("srt://127.0.0.1:%d#mode=caller&latency=120&passphrase=%s", p, pass))
		in, err := media.NewInput(ad, media.Config{})
		if err != nil {
			t.Fatal(err)
		}
		got := make(chan struct{}, 1)
		c, stop := context.WithCancel(ctx)
		defer stop()
		go func() {
			for c.Err() == nil {
				_ = in.Run(c, func([]byte) {
					select {
					case got <- struct{}{}:
					default:
					}
				})
				time.Sleep(50 * time.Millisecond)
			}
		}()
		select {
		case <-got:
		case <-time.After(8 * time.Second):
			t.Fatalf("nothing by SRT: %+v", m.items[svc.ID].rt.Status().Outputs)
		}
	}
	ca.flows(t, "the first output")
	receive("0123456789ab")
	first := m.items[svc.ID].rt
	svc.Outputs = []Output{udpOut(a), listen("ba9876543210")}
	if _, err := m.Update(svc); err != nil {
		t.Fatal(err)
	}
	receive("ba9876543210")
	if e := first.Status().Outputs[1].LastError; e != "" || m.items[svc.ID].rt != first {
		t.Errorf("the port was still taken: %q", e)
	}
	if _, errs, _ := ca.snapshot(); errs != 0 {
		t.Errorf("%d continuity errors in the other output", errs)
	}
}

func TestAnOutputThatFailsStaysAlone(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	a := freePort(t)
	ca := startCollector(t, ctx, a)
	m, svc := onAir(t, false, udpOut(a))
	first := m.items[svc.ID].rt
	ca.flows(t, "the first output")
	svc.Outputs = []Output{udpOut(a), {URL: "http://192.0.2.1:8099/x.ts"}} // not an address of this computer
	if _, err := m.Update(svc); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the error of the new one", 4*time.Second, func() bool { return first.Status().Outputs[1].LastError != "" })
	ca.flows(t, "the good one")
	bad := svc
	bad.Outputs = []Output{udpOut(a), {URL: "nothing://x"}}
	if err := first.Reconfigure(bad); err == nil {
		t.Error("an output that does not exist was taken")
	}
	if st := first.Status(); len(st.Outputs) != 2 || st.Outputs[0].Dropped != 0 {
		t.Errorf("a refused change changed something: %+v", st.Outputs)
	}
	if _, errs, _ := ca.snapshot(); errs != 0 {
		t.Errorf("%d continuity errors", errs)
	}
}

func TestManyOutputChangesLeaveNothingBehind(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	a, b, p := freePort(t), freePort(t), freePort(t)
	ca := startCollector(t, ctx, a)
	m, svc := onAir(t, false, udpOut(a))
	first := m.items[svc.ID].rt
	ca.flows(t, "the first output")
	before := runtime.NumGoroutine()
	for i := range 60 {
		svc.Outputs = []Output{udpOut(a), udpOut(b), {URL: fmt.Sprintf("srt://127.0.0.1:%d#mode=listener&latency=%d", p, 100+i)}}
		if _, err := m.Update(svc); err != nil {
			t.Fatal(err)
		}
		svc.Outputs = []Output{udpOut(a)}
		if _, err := m.Update(svc); err != nil {
			t.Fatal(err)
		}
	}
	waitFor(t, "every old output to be gone", 6*time.Second, func() bool { return runtime.NumGoroutine() <= before+2 })
	if _, errs, _ := ca.snapshot(); errs != 0 || m.items[svc.ID].rt != first {
		t.Errorf("%d continuity errors", errs)
	}
}
