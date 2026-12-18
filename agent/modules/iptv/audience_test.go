package iptv

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestAudienceReport(t *testing.T) {
	m, _ := newModule(t)
	now := time.Date(2026, 12, 18, 22, 0, 0, 0, time.Local)
	at := func(daysAgo, hour, minute int) time.Time {
		return time.Date(2026, 12, 18-daysAgo, hour, minute, 0, 0, time.Local)
	}
	add := func(t0 time.Time, v map[string]int) {
		total := 0
		for _, n := range v {
			total += n
		}
		v[audienceAll] = total
		if err := m.store.AddAudience(t0, v); err != nil {
			t.Fatal(err)
		}
	}
	// Two evenings of news, a morning of the local channel; a month ago, outside a week's report.
	for min := range 60 {
		add(at(0, 21, min), map[string]int{"noticias": 3, "canal-local": 1})
		add(at(1, 21, min), map[string]int{"noticias": 2})
	}
	for min := range 30 {
		add(at(1, 8, min), map[string]int{"canal-local": 2})
	}
	add(at(30, 21, 0), map[string]int{"noticias": 50})

	rep, err := m.audienceReport(7, now)
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Channels) != 2 || rep.Channels[0].Name != "Noticias 24" || rep.Channels[0].Hours != 5 || rep.Channels[1].Hours != 2 {
		t.Fatalf("%+v", rep.Channels)
	}
	if rep.Channels[0].Peak != 3 || rep.Peak != 4 || rep.Hours != 7 {
		t.Fatalf("peak %d all %d hours %v", rep.Channels[0].Peak, rep.Peak, rep.Hours)
	}
	if share := rep.Channels[0].Share; share < 0.71 || share > 0.72 {
		t.Fatalf("share %v", share)
	}
	// Counting began yesterday: the hours of the day average over those two days.
	if rep.Since != "2026-11-18" && rep.Since != "" {
		t.Fatalf("since %q", rep.Since)
	}
	if rep.ByHour[21] != 6.0/7 || rep.ByHour[8] != 1.0/7 || len(rep.Daily) != 7 || rep.Daily[6].Hours != 4 {
		t.Fatalf("by hour %v daily %+v", rep.ByHour, rep.Daily)
	}
	if strings.Join(rep.Unwatched, ",") != "" {
		t.Fatalf("unwatched %q", rep.Unwatched)
	}

	// A month: the old evening counts, and the report starts where counting began.
	rep, _ = m.audienceReport(90, now)
	if rep.Since != "2026-11-18" || rep.Channels[0].Peak != 50 || rep.Daily[0].Day != "2026-11-18" {
		t.Fatalf("since %q peak %d first day %+v", rep.Since, rep.Channels[0].Peak, rep.Daily[0])
	}

	// Old days go away.
	if err := m.store.PruneAudience(now.AddDate(0, 0, audienceKeep-20)); err != nil {
		t.Fatal(err)
	}
	if rep, _ = m.audienceReport(90, now); rep.Since != "2026-12-17" {
		t.Fatalf("after pruning, since %q", rep.Since)
	}

	w := httptest.NewRecorder()
	m.getAudience(w, httptest.NewRequest(http.MethodGet, "/api/v1/iptv/audience?dias=30", nil))
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"days":30`) {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
}

func TestViewersAreCountedFromTheScreens(t *testing.T) {
	m, _ := newModule(t)
	sub, err := m.store.CreateSubscriber(Subscriber{Username: "casa", Password: "clave-segura", Screens: 3}, true)
	if err != nil {
		t.Fatal(err)
	}
	m.screens.acquire(sub, 3, "noticias", "10.0.0.2", "a", "ts", func() {})
	m.screens.acquire(sub, 3, "noticias", "10.0.0.3", "b", "ts", func() {})
	m.screens.lease(sub, 3, 7, "canal-local", "10.0.0.4")
	v := m.countViewers()
	if v["noticias"] != 2 || v["canal-local"] != 1 || v[audienceAll] != 3 {
		t.Fatalf("%v", v)
	}
	live := m.liveAudience(time.Now())
	if live.Viewers != 3 || live.Subscribers != 1 || len(live.Channels) != 2 || live.Channels[0].Name != "Noticias 24" ||
		live.Channels[0].Viewers != 2 || live.Channels[0].Kinds["ts"] != 2 || live.Channels[1].Kinds[kindMulticast] != 1 {
		t.Fatalf("%+v", live)
	}
	w := httptest.NewRecorder()
	m.getLiveAudience(w, httptest.NewRequest(http.MethodGet, "/api/v1/iptv/audience/now", nil))
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"viewers":3`) {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
}
