package ts

import (
	"fmt"
	"testing"
	"time"
)

type schedEvent struct {
	id    uint16
	start time.Time
	dur   time.Duration
	name  string
}

// buildSchedule makes an EIT schedule section with several events.
func buildSchedule(table byte, service uint16, version, number byte, events ...schedEvent) []byte {
	toBCD := func(v int) byte { return byte(v/10<<4 | v%10) }
	sec := []byte{table, 0, 0, byte(service >> 8), byte(service), 0xC1 | version<<1, number, 0xF8, 0, 1, 0, 2, 0xF8, table}
	for _, e := range events {
		mjd := int(e.start.Unix()/86400) + 40587
		desc := append([]byte{0x4D, 0, 's', 'p', 'a', byte(len(e.name))}, e.name...)
		desc = append(desc, 0)
		desc[1] = byte(len(desc) - 2)
		s := e.start.UTC()
		sec = append(sec, byte(e.id>>8), byte(e.id), byte(mjd>>8), byte(mjd), toBCD(s.Hour()), toBCD(s.Minute()), toBCD(s.Second()),
			toBCD(int(e.dur.Hours())), toBCD(int(e.dur.Minutes())%60), 0, 0x80|byte(len(desc)>>8), byte(len(desc)))
		sec = append(sec, desc...)
	}
	return withCRC(sec)
}

func TestScheduleReaderKeepsTheDaysAhead(t *testing.T) {
	now := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)
	r := NewScheduleReader(7)
	r.now = func() time.Time { return now }
	var cc byte
	feed := func(sec []byte) bool {
		changed := false
		for _, p := range SectionPackets(PIDEIT, sec, &cc) {
			changed = r.Feed(p) || changed
		}
		return changed
	}
	at := func(h int) time.Time { return now.Add(time.Duration(h) * time.Hour) }
	names := func() string {
		s := ""
		for _, e := range r.Events() {
			s += fmt.Sprintf("%s@%s ", e.Name, e.Start.Format("02/15"))
		}
		return s
	}

	if feed(buildSchedule(0x50, 9, 0, 0, schedEvent{1, at(0), time.Hour, "Otro canal"})) {
		t.Fatal("another service's schedule changed this one")
	}
	if feed(buildEIT(7, 0, 0, at(0), time.Hour, []byte("Ahora"), nil)) {
		t.Fatal("the present/following table is not the schedule")
	}
	if !feed(buildSchedule(0x50, 7, 0, 0, schedEvent{1, at(-5), time.Hour, "Viejo"}, schedEvent{2, at(0), time.Hour, "Noticias"}, schedEvent{3, at(1), time.Hour, "Cocina"})) {
		t.Fatal("no change")
	}
	if !feed(buildSchedule(0x51, 7, 0, 8, schedEvent{4, at(30), 2 * time.Hour, "Pelicula"}, schedEvent{5, at(24 * 9), time.Hour, "Lejos"})) {
		t.Fatal("no change from the second table")
	}
	if feed(buildSchedule(0x50, 7, 0, 0, schedEvent{2, at(0), time.Hour, "Noticias"})) {
		t.Fatal("the same section and version again is no change")
	}
	if got := names(); got != "Noticias@18/10 Cocina@18/11 Pelicula@19/16 " {
		t.Fatalf("got %q", got)
	}

	// The broadcaster moves a programme: the new reading wins over the old one it overlaps.
	if !feed(buildSchedule(0x50, 7, 1, 8, schedEvent{6, at(1).Add(30 * time.Minute), time.Hour, "Cocina en vivo"})) {
		t.Fatal("no change")
	}
	if got := names(); got != "Noticias@18/10 Cocina en vivo@18/11 Pelicula@19/16 " {
		t.Fatalf("got %q", got)
	}
}

func TestScheduleReaderStaysSmall(t *testing.T) {
	now := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)
	r := NewScheduleReader(7)
	r.now = func() time.Time { return now }
	var cc byte
	for i := range 400 {
		var evs []schedEvent
		for j := range 10 {
			n := i*10 + j
			evs = append(evs, schedEvent{uint16(n), now.Add(time.Duration(n) * time.Minute), time.Minute, "p"})
		}
		for _, p := range SectionPackets(PIDEIT, buildSchedule(byte(0x50+i/256), 7, 0, byte(i%256), evs...), &cc) {
			r.Feed(p)
		}
	}
	if len(r.events) > scheduleMax {
		t.Fatalf("kept %d events", len(r.events))
	}
	if ev := r.Events(); len(ev) == 0 || !ev[0].Start.Equal(now) {
		t.Fatal("the nearest events should stay")
	}
}
