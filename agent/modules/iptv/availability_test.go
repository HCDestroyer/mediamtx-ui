package iptv

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestAvailabilityCountsMinutesAndCuts(t *testing.T) {
	m, f := newModule(t)
	set := func(s map[string]bool) {
		f.mu.Lock()
		f.signals = s
		f.mu.Unlock()
	}
	var tr signalTracker
	at := func(daysAgo, minute int) time.Time {
		return time.Date(2026, 12, 18-daysAgo, 20, minute, 0, 0, time.Local)
	}
	tick := func(t0 time.Time) {
		if err := m.store.AddSignalMinute(t0, tr.minute(m)); err != nil {
			t.Fatal(err)
		}
	}
	// Yesterday: the news lose their signal twice (3 minutes, then 2); the local channel is fine; the hidden one
	// never counts.
	pattern := []bool{true, false, false, false, true, true, false, false, true, true}
	for i, up := range pattern {
		set(map[string]bool{"noticias": up, "canal-local": true, "oculto": false})
		tick(at(1, i))
	}
	// Today the news channel is stopped on purpose for a while: it counts neither way; then it comes back without
	// signal, which is a new cut.
	set(map[string]bool{"canal-local": true})
	tick(at(0, 0))
	set(map[string]bool{"canal-local": true, "noticias": false})
	tick(at(0, 1))

	rep, err := m.availabilityReport(7, time.Date(2026, 12, 18, 22, 0, 0, 0, time.Local))
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Channels) != 2 {
		t.Fatalf("%+v", rep.Channels)
	}
	n := rep.Channels[0]
	if n.Channel != "noticias" || n.Down != 6 || n.Up != 5 || n.Cuts != 3 {
		t.Fatalf("news %+v", n)
	}
	if len(n.Days) != 7 || n.Days[5].Down != 5 || n.Days[5].Up != 5 || n.Days[6].Down != 1 {
		t.Fatalf("days %+v", n.Days)
	}
	if l := rep.Channels[1]; l.Channel != "canal-local" || l.Down != 0 || l.Available != 1 || l.Up != 12 {
		t.Fatalf("local %+v", l)
	}
	if rep.Available < 0.73 || rep.Available > 0.74 { // 17 of 23 minutes
		t.Fatalf("all %v", rep.Available)
	}

	w := httptest.NewRecorder()
	m.getAvailability(w, httptest.NewRequest(http.MethodGet, "/api/v1/iptv/availability?dias=30", nil))
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"days":30`) {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
}
