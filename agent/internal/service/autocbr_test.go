package service

import (
	"testing"
	"time"
)

// run feeds the controller one observation per second with the given kbps and returns every assignment.
func runAuto(a *autoCBR, t0 time.Time, from, to int, kbps func(sec int) float64, total *uint64) (out []int) {
	for s := from; s < to; s++ {
		*total += uint64(kbps(s) * 1000 / 8 / 188)
		if k, ok := a.observe(t0.Add(time.Duration(s)*time.Second), *total); ok {
			out = append(out, k)
		}
	}
	return
}

func TestAutoCBRWaitsThenAssignsAboveThePeak(t *testing.T) {
	var a autoCBR
	var total uint64
	t0 := time.Unix(1_700_000_000, 0)
	got := runAuto(&a, t0, 0, 9, func(int) float64 { return 4000 }, &total)
	if len(got) != 0 {
		t.Fatalf("assigned too early: %v", got)
	}
	got = runAuto(&a, t0, 9, 40, func(s int) float64 { return 4000 + float64(s%5)*100 }, &total) // peak 4400
	if len(got) == 0 || got[0] < 4400*1.1 || got[0] > 4400*1.25 {
		t.Fatalf("expected about 5060 kbps, got %v", got)
	}
}

func TestAutoCBRRaisesAtOnceButLowersSlowly(t *testing.T) {
	var a autoCBR
	var total uint64
	t0 := time.Unix(1_700_000_000, 0)
	runAuto(&a, t0, 0, 30, func(int) float64 { return 3000 }, &total)
	first := a.cur
	if first < 3300 {
		t.Fatalf("first assignment %d", first)
	}
	// the stream gets heavier: the rate must follow within seconds
	got := runAuto(&a, t0, 30, 40, func(int) float64 { return 5000 }, &total)
	if len(got) == 0 || a.cur < 5000 {
		t.Fatalf("did not follow a heavier stream: %v cur=%d", got, a.cur)
	}
	// and then lighter again: nothing changes for minutes
	hi := a.cur
	got = runAuto(&a, t0, 40, 200, func(int) float64 { return 2000 }, &total)
	if len(got) != 0 || a.cur != hi {
		t.Fatalf("lowered too soon: %v", got)
	}
	got = runAuto(&a, t0, 200, 420, func(int) float64 { return 2000 }, &total)
	if len(got) != 1 || a.cur > 2500 {
		t.Fatalf("expected one clear step down, got %v (cur %d)", got, a.cur)
	}
}

func TestAutoCBRIgnoresSilenceAndSmallWobble(t *testing.T) {
	var a autoCBR
	var total uint64
	t0 := time.Unix(1_700_000_000, 0)
	runAuto(&a, t0, 0, 30, func(int) float64 { return 3000 }, &total)
	cur := a.cur
	got := runAuto(&a, t0, 30, 120, func(s int) float64 {
		if s >= 50 && s < 60 {
			return 0 // an outage
		}
		return 3000 + float64(s%7)*20
	}, &total)
	if len(got) > 1 || a.cur < cur {
		t.Fatalf("an outage or a small wobble moved the rate: %v (was %d, now %d)", got, cur, a.cur)
	}
}
