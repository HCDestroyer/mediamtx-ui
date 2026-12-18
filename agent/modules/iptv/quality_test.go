package iptv

import (
	"fmt"
	"testing"
	"time"
)

func TestNetQualityMatchesPanel(t *testing.T) {
	good := NetReport{DownMbps: 50, RTTMs: 8, JitterMs: 5}
	for _, c := range []struct {
		rep  NetReport
		want int
	}{
		{good, netGood},
		{NetReport{DownMbps: 50, JitterMs: 40}, netFair},
		{NetReport{DownMbps: 4}, netBad},
		{NetReport{DownMbps: 50, Stalls: 30, WatchedMin: 60}, netBad},
		{NetReport{DownMbps: 50, Recoveries: 1}, netFair},
	} {
		if got := netQuality(c.rep); got != c.want {
			t.Errorf("%+v: got %d, want %d", c.rep, got, c.want)
		}
	}
}

func TestQualityHistory(t *testing.T) {
	m, _ := newModule(t)
	north, err := m.store.CreateSubscriber(Subscriber{Username: "norte-1", Password: "clave-segura", Zone: "Norte"}, true)
	if err != nil {
		t.Fatal(err)
	}
	south, _ := m.store.CreateSubscriber(Subscriber{Username: "sur-1", Password: "clave-segura", Zone: "Sur"}, true)
	tv := func(mac string, sub Subscriber) int64 {
		d, _, err := m.store.Register(Registration{MAC: mac}, "10.0.0.5")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := m.store.EnableFor(d.ID, sub); err != nil {
			t.Fatal(err)
		}
		return d.ID
	}
	a, b := tv("AA:BB:CC:00:00:01", north), tv("AA:BB:CC:00:00:02", south)
	today := time.Date(2026, 12, 18, 12, 0, 0, 0, time.Local)
	report := func(id int64, day int, rep NetReport) {
		rep.At = today.AddDate(0, 0, -day).Unix()
		if err := m.store.SetDeviceNet(id, rep); err != nil {
			t.Fatal(err)
		}
	}
	bad := NetReport{DownMbps: 50, JitterMs: 120}
	good := NetReport{DownMbps: 50, JitterMs: 5}
	report(a, 0, bad)
	report(a, 0, good) // a better report later the same day does not hide the bad one
	report(a, 1, good)
	report(b, 0, good)
	report(b, 20, bad) // outside the window

	h, err := m.store.QualityHistory(7, today)
	if err != nil {
		t.Fatal(err)
	}
	if len(h.Days) != 7 || h.Days[6].Day != "2026-12-18" || h.Days[0].Day != "2026-12-12" {
		t.Fatalf("days: %+v", h.Days)
	}
	if d := h.Days[6]; d.Bad != 1 || d.Good != 1 || d.Fair != 0 {
		t.Fatalf("today: %+v", d)
	}
	if d := h.Days[5]; d.Good != 1 || d.Bad != 0 {
		t.Fatalf("yesterday: %+v", d)
	}
	if len(h.Zones) != 2 || h.Zones[0].Zone != "Norte" || h.Zones[0].Bad != 1 || h.Zones[1].Zone != "Sur" || h.Zones[1].Good != 1 {
		t.Fatalf("zones, the troubled first: %+v", h.Zones)
	}
}

func TestWorseZones(t *testing.T) {
	m, _ := newModule(t)
	today := time.Date(2026, 12, 18, 12, 0, 0, 0, time.Local)
	mac := 0
	zone := func(name string, n int) []int64 {
		sub, err := m.store.CreateSubscriber(Subscriber{Username: "z-" + name, Password: "clave-segura", Zone: name, Screens: 10}, true)
		if err != nil {
			t.Fatal(err)
		}
		var ids []int64
		for range n {
			mac++
			d, _, err := m.store.Register(Registration{InstallID: fmt.Sprintf("tv-%s-%04d", name, mac)}, "10.0.0.5")
			if err != nil {
				t.Fatal(err)
			}
			if _, err := m.store.EnableFor(d.ID, sub); err != nil {
				t.Fatal(err)
			}
			ids = append(ids, d.ID)
		}
		return ids
	}
	bad := NetReport{DownMbps: 50, JitterMs: 120}
	good := NetReport{DownMbps: 50, JitterMs: 5}
	report := func(ids []int64, from, to int, rep func(i int) NetReport) {
		for day := from; day <= to; day++ {
			for i, id := range ids {
				r := rep(i)
				r.At = today.AddDate(0, 0, -day).Unix()
				if err := m.store.SetDeviceNet(id, r); err != nil {
					t.Fatal(err)
				}
			}
		}
	}
	north := zone("Norte", 4) // fine all week, three TVs bad in the last two days: flagged
	report(north, 2, 8, func(int) NetReport { return good })
	report(north, 0, 1, func(i int) NetReport { return map[bool]NetReport{true: bad, false: good}[i < 3] })
	south := zone("Sur", 3) // always bad: not news
	report(south, 0, 8, func(int) NetReport { return bad })
	east := zone("Este", 3) // one house went bad: not a zone problem
	report(east, 2, 8, func(int) NetReport { return good })
	report(east, 0, 1, func(i int) NetReport { return map[bool]NetReport{true: bad, false: good}[i == 0] })

	worse, err := m.store.WorseZones(today)
	if err != nil {
		t.Fatal(err)
	}
	if len(worse) != 1 || worse[0].Zone != "Norte" || worse[0].BadTVs != 3 || worse[0].TVs != 4 || worse[0].Before != 0 || worse[0].Recent != 0.75 {
		t.Fatalf("only Norte got worse: %+v", worse)
	}
}
