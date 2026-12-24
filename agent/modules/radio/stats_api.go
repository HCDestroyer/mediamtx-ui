package radio

import (
	"fmt"
	"net/http"
	"sort"
	"time"

	"nodo/agent/internal/httpx"
	"nodo/agent/internal/module"
)

// The audience's reports: a range of days with its totals, by day, by hour and by hour of the day.

const (
	statsDaysMax  = 366
	statsHoursMax = 92 // days of a report that comes by hour too
)

// audience is what the slots of some time add up to.
type audience struct {
	// At is the time: "2026-01-02", "2026-01-02 15" or "15:05"; empty for the totals.
	At string `json:"at,omitempty"`
	// Average listeners while the server counted, and the most at once.
	Average  float64 `json:"average"`
	Peak     int     `json:"peak"`
	Sessions int     `json:"sessions"`
	// Hours listened, everyone's added up.
	Hours float64 `json:"hours"`
	// Measured is how long the server counted, in seconds, and Air how long the station was on the air.
	Measured float64 `json:"measured"`
	Air      float64 `json:"air"`
	// Unique is the different listeners of a day; it is absent in shorter times and in longer ones.
	Unique int `json:"unique,omitempty"`
}

func audienceOf(at string, s statSlot) audience {
	a := audience{At: at, Peak: s.Peak, Sessions: s.Sessions, Hours: s.Listened / 3600, Measured: s.Measured, Air: s.Air}
	if s.Measured > 0 {
		a.Average = s.Listened / s.Measured
	}
	return a
}

type share struct {
	Name  string  `json:"name"` // "" when it is unknown
	Hours float64 `json:"hours"`
}

type statsReport struct {
	From string `json:"from"`
	To   string `json:"to"`
	// Today is the server's date.
	Today string   `json:"today"`
	Total audience `json:"total"`
	// PeakAt is when the most listened at once, "2026-01-02 15:05"; empty with none.
	PeakAt string `json:"peakAt,omitempty"`
	// SessionMinutes is the average time of a listener.
	SessionMinutes float64    `json:"sessionMinutes"`
	Days           []audience `json:"days"`
	// Hours is every hour of the range, for up to statsHoursMax days; Slots every five minutes of a single day.
	Hours []audience `json:"hours,omitempty"`
	Slots []audience `json:"slots,omitempty"`
	// ByHour is the 24 hours of the day over the whole range.
	ByHour  []audience `json:"byHour"`
	Players []share    `json:"players"`
	Outputs []share    `json:"outputs"`
}

func (m *Module) statsRoutes(r module.Router, base string) {
	r.Mux.HandleFunc("GET "+base+"/stations/{id}/stats", r.Operator(m.getStats))
}

func (m *Module) getStats(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !m.hasStation(id) {
		fail(w, ErrNotFound)
		return
	}
	now := time.Now()
	day := func(key string) (time.Time, error) {
		v := r.URL.Query().Get(key)
		if v == "" {
			v = now.Format(dayLayout)
		}
		t, err := time.Parse(dayLayout, v) // in UTC every day has 24 hours to step by
		if err != nil {
			return t, fmt.Errorf("%w: %s is a date like 2026-01-02", ErrInvalid, key)
		}
		return t, nil
	}
	from, err := day("from")
	if err != nil {
		fail(w, err)
		return
	}
	to, err := day("to")
	if err != nil {
		fail(w, err)
		return
	}
	if to.Before(from) || to.Sub(from) >= statsDaysMax*24*time.Hour {
		fail(w, fmt.Errorf("%w: a report covers 1 to %d days", ErrInvalid, statsDaysMax))
		return
	}
	httpx.WriteJSON(w, http.StatusOK, m.statsReport(id, from, to, now))
}

func (m *Module) statsReport(id string, from, to, now time.Time) statsReport {
	rep := statsReport{From: from.Format(dayLayout), To: to.Format(dayLayout), Today: now.Format(dayLayout), Days: []audience{}}
	single := from.Equal(to)
	byHour := to.Sub(from) < statsHoursMax*24*time.Hour
	var total statSlot
	var clock [24]statSlot
	players, outputs := map[string]float64{}, map[string]float64{}
	for t := from; !t.After(to); t = t.AddDate(0, 0, 1) {
		day := t.Format(dayLayout)
		// One day at a time under the lock: a long report does not hold the count up.
		m.stats.mu.Lock()
		d := m.stats.days[id]
		if d == nil || d.day != day {
			var err error
			if d, err = m.stats.read(id, day); err != nil {
				m.log.Warn("cannot read the audience", "station", id, "err", err)
			}
		}
		if d == nil {
			m.stats.mu.Unlock()
			continue
		}
		slots, unique := append([]statSlot(nil), d.Slots...), d.Unique
		for k, v := range d.Players {
			players[k] += v
		}
		for k, v := range d.Outputs {
			outputs[k] += v
		}
		m.stats.mu.Unlock()

		var sum, hour statSlot
		for i, s := range slots {
			at := fmt.Sprintf("%02d:%02d", i*slotMinutes/60, i*slotMinutes%60)
			if s.Peak > total.Peak {
				total.Peak, rep.PeakAt = s.Peak, day+" "+at
			}
			sum.add(s)
			hour.add(s)
			if single && s.Measured > 0 {
				rep.Slots = append(rep.Slots, audienceOf(at, s))
			}
			if i%(60/slotMinutes) == 60/slotMinutes-1 {
				h := i * slotMinutes / 60
				clock[h].add(hour)
				if byHour && hour.Measured > 0 {
					rep.Hours = append(rep.Hours, audienceOf(fmt.Sprintf("%s %02d", day, h), hour))
				}
				hour = statSlot{}
			}
		}
		total.add(sum)
		a := audienceOf(day, sum)
		a.Unique = unique
		rep.Days = append(rep.Days, a)
	}
	rep.Total = audienceOf("", total)
	if single && len(rep.Days) == 1 {
		rep.Total.Unique = rep.Days[0].Unique
	}
	if total.Sessions > 0 {
		rep.SessionMinutes = total.Listened / float64(total.Sessions) / 60
	}
	for h, s := range clock {
		rep.ByHour = append(rep.ByHour, audienceOf(fmt.Sprintf("%02d", h), s))
	}
	rep.Players, rep.Outputs = shares(players), shares(outputs)
	return rep
}

// shares are the parts of an audience, the biggest first.
func shares(secs map[string]float64) []share {
	out := make([]share, 0, len(secs))
	for name, s := range secs {
		out = append(out, share{name, s / 3600})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Hours != out[j].Hours {
			return out[i].Hours > out[j].Hours
		}
		return out[i].Name < out[j].Name
	})
	return out
}
