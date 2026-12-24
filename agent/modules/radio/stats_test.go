package radio

import (
	"bytes"
	"math"
	"os"
	"strings"
	"testing"
	"time"
)

// tune puts listeners on a mount point as if they had started at since, and returns how to take them off.
func (s *suite) tune(id string, since time.Time, agent string, addrs ...string) func() {
	s.t.Helper()
	_, mt, ok := s.m.lookup(id)
	if !ok {
		s.t.Fatalf("no mount %s", id)
	}
	var ls []*listener
	mt.mu.Lock()
	for _, a := range addrs {
		l := &listener{addr: a, agent: agent, since: since, done: make(chan struct{})}
		mt.listeners[l] = struct{}{}
		ls = append(ls, l)
	}
	mt.mu.Unlock()
	return func() {
		for _, l := range ls {
			mt.leave(l)
		}
	}
}

func near(a, b float64) bool { return math.Abs(a-b) < 1e-6 }

func at(clock string) time.Time {
	t, err := time.ParseInLocation(time.DateTime, clock, time.Local)
	if err != nil {
		panic(err)
	}
	return t
}

// count runs the count every ten seconds from a time, for a while.
func (s *suite) count(from time.Time, d time.Duration) time.Time {
	end := from.Add(d)
	for t := from; t.Before(end); t = t.Add(statsEvery) {
		s.m.countListeners(t)
	}
	return end
}

func (s *suite) report(query string) statsReport {
	s.t.Helper()
	var r statsReport
	if code := s.call("GET", "/api/v1/radio/stations/live/stats"+query, nil, &r); code != 200 {
		s.t.Fatalf("report %s: %d", query, code)
	}
	return r
}

func TestAudienceOfADay(t *testing.T) {
	s := newSuite(t)
	s.station("live")
	// Ten minutes: two listeners the first five, then only one of them, and someone who only looked.
	start := at("2026-03-05 15:00:00")
	s.tune("live", start.Add(-statsEvery), "VLC/3.0.20 LibVLC/3.0.20", "10.0.0.1")
	leave := s.tune("live", start.Add(-statsEvery), "TuneIn-Android-34", "10.0.0.2")
	next := s.count(start, 5*time.Minute)
	leave()
	look := s.tune("live", next, "curl/8", "10.0.0.3")
	s.m.countListeners(next)
	look()
	s.count(next.Add(statsEvery), 5*time.Minute-statsEvery)

	r := s.report("?from=2026-03-05&to=2026-03-05")
	if r.Total.Peak != 2 || r.PeakAt != "2026-03-05 15:00" || r.Total.Sessions != 2 || r.Total.Unique != 2 ||
		!near(r.Total.Average, 1.5) || !near(r.Total.Hours, 0.25) || !near(r.Total.Measured, 600) || !near(r.SessionMinutes, 7.5) {
		t.Fatalf("total %+v peak at %s, %v min", r.Total, r.PeakAt, r.SessionMinutes)
	}
	if len(r.Slots) != 2 || r.Slots[0].At != "15:00" || !near(r.Slots[0].Average, 2) || r.Slots[1].At != "15:05" || !near(r.Slots[1].Average, 1) {
		t.Fatalf("slots %+v", r.Slots)
	}
	if len(r.Hours) != 1 || r.Hours[0].At != "2026-03-05 15" || len(r.ByHour) != 24 || !near(r.ByHour[15].Average, 1.5) {
		t.Fatalf("hours %+v", r.Hours)
	}
	if len(r.Players) != 2 || r.Players[0].Name != "VLC" || r.Players[1].Name != "TuneIn" || len(r.Outputs) != 1 || r.Outputs[0].Name != "live" {
		t.Fatalf("players %+v outputs %+v", r.Players, r.Outputs)
	}
	if r.Total.Air != 0 {
		t.Fatalf("on the air %v s with no booth", r.Total.Air)
	}
}

// TestAudienceSurvivesARestartAndMidnight: the count goes on after a restart without counting the same listener of
// the day twice, a day that ends keeps no trace of who listened, and no file has an address.
func TestAudienceSurvivesARestartAndMidnight(t *testing.T) {
	s := newSuite(t)
	s.station("live")
	start := at("2026-03-05 23:50:00")
	s.tune("live", start.Add(-statsEvery), "VLC", "10.0.0.1")
	mid := s.count(start, 5*time.Minute)
	s.m.saveStats()
	s.m.stats.mu.Lock()
	s.m.stats.days, s.m.stats.last = map[string]*statDay{}, time.Time{} // the agent starts again
	s.m.stats.mu.Unlock()
	file := s.m.stats.path("live", "2026-03-05")
	data, err := os.ReadFile(file)
	if err != nil || !bytes.Contains(data, []byte(`"seen"`)) || bytes.Contains(data, []byte("10.0.0.1")) {
		t.Fatalf("the day while it lasts: %v %s", err, data)
	}
	_, mt, _ := s.m.lookup("live")
	mt.mu.Lock()
	mt.listeners = map[*listener]struct{}{}
	mt.mu.Unlock()
	s.tune("live", mid.Add(-statsEvery), "VLC", "10.0.0.1", "10.0.0.2")
	s.count(mid, 15*time.Minute)

	r := s.report("?from=2026-03-05&to=2026-03-06")
	if len(r.Days) != 2 || r.Days[0].Unique != 2 || r.Days[0].Sessions != 3 || !near(r.Days[0].Measured, 600) || !near(r.Days[0].Average, 1.5) {
		t.Fatalf("first day %+v", r.Days)
	}
	if r.Days[1].Unique != 2 || r.Days[1].Sessions != 0 || !near(r.Days[1].Average, 2) || len(r.Slots) != 0 || r.Total.Unique != 0 {
		t.Fatalf("second day %+v", r.Days[1])
	}
	if data, _ = os.ReadFile(file); bytes.Contains(data, []byte(`"seen"`)) || bytes.Contains(data, []byte(`"salt"`)) {
		t.Fatalf("the day that ended still tells its listeners apart: %s", data)
	}
	// A day left open by an agent that was stopped at midnight is closed later.
	old := newStatDay("2026-03-04")
	old.meet("10.0.0.1", "VLC")
	_ = s.m.stats.write("live", old, false)
	s.m.cleanStats(at("2026-03-06 01:00:00"))
	if data, _ = os.ReadFile(s.m.stats.path("live", "2026-03-04")); len(data) == 0 || bytes.Contains(data, []byte(`"salt"`)) {
		t.Fatalf("still open: %s", data)
	}
	s.m.cleanStats(at("2026-03-06 01:00:00").AddDate(5, 0, 0))
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Fatalf("five years later: %v", err)
	}
}

func TestAudienceOnTheAirAndOutputs(t *testing.T) {
	s := newSuite(t)
	st := s.station("live")
	addr, _ := s.addrs()
	src := startSource(t, addr, "live", st.Inputs[0].Password, 1)
	defer src.close()
	waitFor(t, "on the air", func() bool { return s.live("live").OnAir })
	st.Outputs = []Output{{ID: "live-low", Codec: "aac", Kbps: 48}}
	if code := s.call("PUT", "/api/v1/radio/stations/live", st, nil); code != 200 {
		t.Fatalf("add an output: %d", code)
	}
	start := at("2026-03-05 08:00:00")
	s.tune("live", start.Add(-statsEvery), "", "10.0.0.1")
	s.tune("live-low", start.Add(-statsEvery), "", "10.0.0.2", "10.0.0.3")
	s.count(start, time.Minute)
	r := s.report("?from=2026-03-05&to=2026-03-05")
	if r.Total.Peak != 3 || !near(r.Total.Average, 3) || !near(r.Total.Air, 60) || !near(r.Total.Measured, 60) {
		t.Fatalf("total %+v", r.Total)
	}
	if len(r.Outputs) != 2 || r.Outputs[0].Name != "live-low" || !near(r.Outputs[0].Hours, 2*r.Outputs[1].Hours) || r.Players[0].Name != "" {
		t.Fatalf("outputs %+v players %+v", r.Outputs, r.Players)
	}
	// The audience goes with the station.
	s.m.saveStats()
	if code := s.call("DELETE", "/api/v1/radio/stations/live", nil, nil); code != 204 {
		t.Fatalf("delete: %d", code)
	}
	if _, err := os.Stat(s.m.stats.path("live", "2026-03-05")); !os.IsNotExist(err) {
		t.Fatalf("audience of a deleted station: %v", err)
	}
}

func TestAudienceRanges(t *testing.T) {
	s := newSuite(t)
	s.station("live")
	for _, bad := range []string{"?from=ayer", "?from=2026-03-05&to=2026-03-04", "?from=2025-01-01&to=2026-03-04", "?from=..%2F..%2Fradio"} {
		if code := s.call("GET", "/api/v1/radio/stations/live/stats"+bad, nil, nil); code != 400 {
			t.Errorf("%s: %d", bad, code)
		}
	}
	if code := s.call("GET", "/api/v1/radio/stations/nope/stats", nil, nil); code != 404 {
		t.Errorf("unknown station: %d", code)
	}
	r := s.report("?from=2026-01-01&to=2026-12-31")
	if len(r.Days) != 0 || len(r.ByHour) != 24 || r.Total.Average != 0 || r.Today == "" {
		t.Errorf("a year of nothing: %+v", r)
	}
}

func TestPlayerNames(t *testing.T) {
	for agent, want := range map[string]string{
		"VLC/3.0.20 LibVLC/3.0.20": "VLC",
		"Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/130.0 Safari/537.36":           "Chrome",
		"Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/130.0 Safari/537.36 Edg/130.0": "Edge",
		"Mozilla/5.0 (Macintosh) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18 Safari/605.1.15":                           "Safari",
		"AppleCoreMedia/1.0.0.21G93 (iPhone; U; CPU OS 17_6_1 like Mac OS X; es_mx)":                                            "iPhone, iPad o Mac",
		"TuneIn-Android-34": "TuneIn", "": "", strings.Repeat("x", 50): "",
	} {
		if got := playerName(agent); got != want {
			t.Errorf("%s: %q, want %q", agent, got, want)
		}
	}
}
