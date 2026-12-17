package stabilizer

import (
	"testing"
	"time"

	"nodo/agent/internal/ts"
)

func TestPresentFollowingEITGoesOutAsTheService(t *testing.T) {
	r := newRun(t, profile)
	r.s.SetProgram(program(256, video(256), audio(257, "spa")), false)
	start := time.Date(2026, 12, 17, 21, 0, 0, 0, time.UTC)
	var cc byte
	send := func(sec []byte) {
		for _, p := range ts.SectionPackets(ts.PIDEIT, sec, &cc) {
			r.feed(p)
		}
	}
	send(ts.BuildEITPF(9, 77, 5, 0, 0, ts.Event{ID: 1, Name: "Otro servicio", Start: start, Duration: time.Hour}))
	send(ts.BuildEITPF(1, 77, 5, 0, 0, ts.Event{ID: 2, Name: "Noticiero", Start: start, Duration: time.Hour}))
	send(ts.BuildEITPF(1, 77, 5, 0, 1, ts.Event{ID: 3, Name: "Partido", Start: start.Add(time.Hour), Duration: 2 * time.Hour}))
	r.advance(10 * time.Millisecond)
	all := r.sections(ts.PIDEIT)
	n0 := len(all)
	if n0 < 2 {
		t.Fatalf("%d sections", n0)
	}
	secs := all[n0-2:] // the present one may also have gone out alone before the following one came
	for i, sec := range secs {
		e, err := ts.ParseEIT(sec)
		if err != nil || e.Service != 100 || e.Number != byte(i) || len(e.Events) != 1 {
			t.Fatalf("%v %+v", err, e)
		}
		if tsid, onid := uint16(sec[8])<<8|uint16(sec[9]), uint16(sec[10])<<8|uint16(sec[11]); tsid != 100 || onid != 1 {
			t.Fatalf("stream ids %d %d", tsid, onid)
		}
	}
	if e, _ := ts.ParseEIT(secs[0]); e.Events[0].Name != "Noticiero" || !e.Events[0].Start.Equal(start) {
		t.Fatalf("%+v", e.Events[0])
	}
	// Repeated every 2 s, without breaking the counter; the same version sent again changes nothing.
	send(ts.BuildEITPF(1, 77, 5, 0, 0, ts.Event{ID: 2, Name: "Noticiero", Start: start, Duration: time.Hour}))
	r.advance(time.Second)
	if n := len(r.sections(ts.PIDEIT)); n != n0 {
		t.Fatalf("sent again before its time: %d", n)
	}
	r.advance(1100 * time.Millisecond)
	if n := len(r.sections(ts.PIDEIT)); n != n0+2 || r.ccBreaks(ts.PIDEIT) != 0 {
		t.Fatalf("%d sections, %d breaks", n, r.ccBreaks(ts.PIDEIT))
	}
	// A new version goes out at once.
	send(ts.BuildEITPF(1, 77, 5, 1, 0, ts.Event{ID: 3, Name: "Partido", Start: start.Add(time.Hour), Duration: 2 * time.Hour}))
	r.advance(10 * time.Millisecond)
	secs = r.sections(ts.PIDEIT)
	if e, _ := ts.ParseEIT(secs[len(secs)-2]); e.Events[0].Name != "Partido" {
		t.Fatalf("%+v", e.Events[0])
	}
}

func TestNoEITWithoutOneInTheSource(t *testing.T) {
	r := newRun(t, profile)
	r.s.SetProgram(program(256, video(256)), false)
	r.advance(3 * time.Second)
	if r.pids()[ts.PIDEIT] != 0 {
		t.Fatal("an EIT out of nothing")
	}
}
