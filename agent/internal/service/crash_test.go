package service

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestAPanicInOneServiceRestartsOnlyThatServiceAndNeverKillsTheProcess(t *testing.T) {
	crashBackoff = 20 * time.Millisecond
	t.Cleanup(func() { crashBackoff = 2 * time.Second; testHook.Store(nil) })

	m, _ := newManager(t)
	good := testService(freePort(t), freePort(t), freePort(t))
	good.ID, good.Name = "bueno", "Bueno"
	bad := testService(freePort(t), freePort(t), freePort(t))
	bad.ID, bad.Name = "malo", "Malo"
	for _, s := range []Service{good, bad} {
		if _, err := m.Create(s); err != nil {
			t.Fatal(err)
		}
	}

	var armed atomic.Bool
	var crashes atomic.Int32
	hook := func(id string) {
		if id == "malo" && armed.CompareAndSwap(true, false) {
			crashes.Add(1)
			panic("simulated bug in the loop")
		}
	}
	testHook.Store(&hook)
	goodBefore, _ := m.Get("bueno")
	armed.Store(true)

	deadline := time.Now().Add(5 * time.Second)
	for crashes.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if crashes.Load() != 1 {
		t.Fatal("the fault was never injected")
	}
	// The faulty service comes back by itself...
	waitUntil(t, "restart", func() bool {
		v, err := m.Get("malo")
		m.mu.Lock()
		defer m.mu.Unlock()
		rt := m.items["malo"].rt
		return err == nil && v.Status.State == "running" && rt != nil && !rt.crashed.Load()
	})
	// ...and the other one never noticed.
	goodAfter, _ := m.Get("bueno")
	if goodAfter.Status.State != "running" || goodAfter.Status.UptimeSec < goodBefore.Status.UptimeSec {
		t.Fatalf("the healthy service was disturbed: %+v -> %+v", goodBefore.Status.State, goodAfter.Status)
	}
}

func TestAServiceThatKeepsCrashingIsRetriedMoreSlowly(t *testing.T) {
	crashBackoff = 15 * time.Millisecond
	t.Cleanup(func() { crashBackoff = 2 * time.Second; testHook.Store(nil) })
	m, _ := newManager(t)
	s := testService(freePort(t), freePort(t), freePort(t))
	if _, err := m.Create(s); err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var times []time.Time
	hook := func(string) {
		mu.Lock()
		defer mu.Unlock()
		if len(times) < 4 {
			times = append(times, time.Now())
			panic("always")
		}
	}
	testHook.Store(&hook)
	waitUntil(t, "four crashes", func() bool { mu.Lock(); defer mu.Unlock(); return len(times) >= 4 })
	mu.Lock()
	gaps := []time.Duration{times[1].Sub(times[0]), times[2].Sub(times[1]), times[3].Sub(times[2])}
	mu.Unlock()
	if !(gaps[1] > gaps[0] && gaps[2] > gaps[1]) {
		t.Fatalf("the wait must grow between attempts, got %v", gaps)
	}
}

func TestStoppingOnPurposeIsNotACrash(t *testing.T) {
	crashBackoff = 10 * time.Millisecond
	t.Cleanup(func() { crashBackoff = 2 * time.Second })
	m, _ := newManager(t)
	s := testService(freePort(t), freePort(t), freePort(t))
	if _, err := m.Create(s); err != nil {
		t.Fatal(err)
	}
	if _, err := m.SetEnabled(s.ID, false); err != nil {
		t.Fatal(err)
	}
	time.Sleep(150 * time.Millisecond)
	if v, _ := m.Get(s.ID); v.Status.State != "stopped" {
		t.Fatalf("a stopped service must stay stopped: %s", v.Status.State)
	}
	if err := m.Delete(s.ID); err != nil {
		t.Fatal(err)
	}
}

func waitUntil(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}
