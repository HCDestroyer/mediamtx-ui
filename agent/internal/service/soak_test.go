package service

import (
	"context"
	"fmt"
	"math/rand/v2"
	"os"
	"runtime"
	"strconv"
	"sync"
	"testing"
	"time"

	"nodo/agent/internal/testutil"
)

// Several channels are changed at random while they play. Each always has a source that works, so none of their outputs
// may stop nor lose a packet. NODO_SOAK is how many seconds it lasts (6 without it) and NODO_SEED repeats a run.
func TestManyChannelsChangedAtRandomNeverStop(t *testing.T) {
	lasts, seed := 6, uint64(time.Now().UnixNano())
	if v, err := strconv.Atoi(os.Getenv("NODO_SOAK")); err == nil {
		lasts = v
	}
	if v, err := strconv.ParseUint(os.Getenv("NODO_SEED"), 10, 64); err == nil {
		seed = v
	}
	t.Logf("seed %d", seed)
	const channels, sources = 6, 3
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var live [sources][]byte
	for i := range live {
		live[i] = endless(testutil.MakeTS(t, 1331+100*i, []string{"spa", "eng"}, 2))
	}
	kbps := len(live[0]) / 16 * 8 / 2000 // at the pace of its own clock
	m, _ := newManager(t)
	before := runtime.NumGoroutine()
	var all sync.WaitGroup
	for ch := range channels {
		var ports [sources]int
		for i := range ports {
			ports[i] = freePort(t)
			s := startSender(t, live[i], ports[i], kbps)
			t.Cleanup(s.Stop)
		}
		dead, main, tap := freePort(t), freePort(t), freePort(t)
		svc := testService(ports[0], ports[1], main)
		svc.ID, svc.Name = fmt.Sprintf("canal%d", ch), fmt.Sprintf("Canal %d", ch)
		if _, err := m.Create(svc); err != nil {
			t.Fatal(err)
		}
		all.Add(1)
		go func() {
			defer all.Done()
			rnd := rand.New(rand.NewPCG(seed, uint64(ch)))
			col := startCollector(t, ctx, main)
			time.Sleep(3 * time.Second)
			_, errs, _ := col.snapshot()
			packets, moved := uint64(0), time.Now()
			last := ""
			until := time.Now().Add(time.Duration(lasts) * time.Second)
			next := time.Now()
			for time.Now().Before(until) {
				time.Sleep(10 * time.Millisecond)
				_, e, _ := col.snapshot()
				col.mu.Lock()
				n := col.packets
				col.mu.Unlock()
				if n != packets {
					packets, moved = n, time.Now()
				} else if g := time.Since(moved); g > 700*time.Millisecond {
					t.Errorf("channel %d stopped for %v after: %s", ch, g, last)
					for _, ev := range m.items[svc.ID].rt.Status().Events[:6] {
						t.Logf("%s %s", ev.At.Format("05.000"), ev.Message)
					}
					return
				}
				if e != errs {
					t.Errorf("channel %d: %d continuity errors after: %s", ch, e-errs, last)
					return
				}
				if time.Now().Before(next) {
					continue
				}
				next = time.Now().Add(time.Duration(50+rnd.IntN(1500)) * time.Millisecond)
				switch rnd.IntN(6) {
				case 0, 1, 2: // any list, with one that works at least, and sometimes one that does not
					svc.Inputs = nil
					for _, i := range rnd.Perm(sources)[:1+rnd.IntN(sources)] {
						svc.Inputs = append(svc.Inputs, udpIn(ports[i]))
					}
					if rnd.IntN(2) == 0 {
						at := rnd.IntN(len(svc.Inputs) + 1)
						svc.Inputs = append(svc.Inputs[:at:at], append([]Input{udpIn(dead)}, svc.Inputs[at:]...)...)
					}
				case 3:
					svc.BufferMs = []int{0, 500, 1000, 1500}[rnd.IntN(4)]
				case 4:
					svc.Backup.Mode = []string{ModeActive, ModeManual}[rnd.IntN(2)]
					svc.QualityFailover = !svc.QualityFailover
				case 5:
					svc.Outputs = []Output{udpOut(main)}
					if rnd.IntN(2) == 0 {
						svc.Outputs = []Output{udpOut(tap), udpOut(main)}
					}
				}
				last = fmt.Sprintf("%d inputs, buffer %d, mode %s, quality %v, %d outputs", len(svc.Inputs), svc.BufferMs, svc.Backup.Mode, svc.QualityFailover, len(svc.Outputs))
				asked := time.Now()
				if _, err := m.Update(svc); err != nil {
					t.Error(err)
					return
				}
				if d := time.Since(asked); d > time.Second {
					t.Errorf("channel %d took %v to answer", ch, d)
				}
			}
		}()
	}
	all.Wait()
	for ch := range channels {
		if err := m.Delete(fmt.Sprintf("canal%d", ch)); err != nil {
			t.Fatal(err)
		}
	}
	cancel()
	waitFor(t, "everything to be gone", 5*time.Second, func() bool { return runtime.NumGoroutine() <= before+channels*sources+4 })
}
