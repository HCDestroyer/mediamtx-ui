package iptv

import (
	"net/http"
	"sort"
	"strconv"
	"time"

	"nodo/agent/internal/httpx"
	"nodo/agent/internal/module"
)

// Availability: every minute Nodo notes, for each channel it runs, whether it had signal, and adds it up by day.
// A channel stopped on purpose counts neither way. The report says which channels lose their signal, how long and
// how often, so the operator sees which sources to fix.

const channelDaysTable = `CREATE TABLE channel_days (
	day TEXT NOT NULL,
	channel TEXT NOT NULL,
	up INTEGER NOT NULL DEFAULT 0,
	down INTEGER NOT NULL DEFAULT 0,
	cuts INTEGER NOT NULL DEFAULT 0,
	PRIMARY KEY (day, channel)
);`

// signalMinute is one channel's minute: with signal or not, and whether a cut began in it.
type signalMinute struct {
	up, cut bool
}

// AddSignalMinute adds one minute of each running channel at t.
func (s *Store) AddSignalMinute(t time.Time, chans map[string]signalMinute) error {
	if len(chans) == 0 {
		return nil
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	day := t.Format(time.DateOnly)
	for ch, m := range chans {
		up, down, cut := 0, 0, 0
		if m.up {
			up = 1
		} else {
			down = 1
		}
		if m.cut {
			cut = 1
		}
		if _, err := tx.Exec(`INSERT INTO channel_days (day, channel, up, down, cuts) VALUES (?, ?, ?, ?, ?)
			ON CONFLICT (day, channel) DO UPDATE SET up = up + excluded.up, down = down + excluded.down, cuts = cuts + excluded.cuts`,
			day, ch, up, down, cut); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// PruneSignal forgets the days before the ones kept (the same as the audience).
func (s *Store) PruneSignal(today time.Time) error {
	_, err := s.db.Exec(`DELETE FROM channel_days WHERE day < ?`, today.AddDate(0, 0, -audienceKeep).Format(time.DateOnly))
	return err
}

// ChannelAvailability is a channel in the report; Days has one entry per day of the report, oldest first.
type ChannelAvailability struct {
	Channel   string            `json:"channel"`
	Name      string            `json:"name"`
	Up        int               `json:"up"`   // minutes with signal
	Down      int               `json:"down"` // minutes without
	Cuts      int               `json:"cuts"`
	Available float64           `json:"available"` // 0–1 of the minutes it ran
	Days      []AvailabilityDay `json:"days"`
}

// AvailabilityDay is a channel's day: minutes it ran and minutes without signal.
type AvailabilityDay struct {
	Day  string `json:"day"`
	Up   int    `json:"up"`
	Down int    `json:"down"`
}

// AvailabilityReport is the signal of the channels in the last days: those that lost it first.
type AvailabilityReport struct {
	Days      int                   `json:"days"`
	From      string                `json:"from"`
	Available float64               `json:"available"` // of all the channels' minutes, 0–1
	Channels  []ChannelAvailability `json:"channels"`
}

func (m *Module) availabilityReport(days int, now time.Time) (AvailabilityReport, error) {
	days = min(max(days, 1), audienceMax)
	from := now.AddDate(0, 0, -(days - 1)).Format(time.DateOnly)
	rep := AvailabilityReport{Days: days, From: from, Channels: []ChannelAvailability{}}
	rows, err := m.store.db.Query(`SELECT day, channel, up, down, cuts FROM channel_days WHERE day >= ?`, from)
	if err != nil {
		return rep, err
	}
	defer rows.Close()
	names := map[string]string{}
	if m.streams != nil {
		for _, c := range m.streams.Channels() {
			if !c.Hidden {
				names[c.ID] = c.Name
			}
		}
	}
	dayIndex := map[string]int{}
	for d := 0; d < days; d++ {
		dayIndex[now.AddDate(0, 0, -(days-1-d)).Format(time.DateOnly)] = d
	}
	by := map[string]*ChannelAvailability{}
	up, down := 0, 0
	for rows.Next() {
		var day, ch string
		var u, dn, cuts int
		if err := rows.Scan(&day, &ch, &u, &dn, &cuts); err != nil {
			return rep, err
		}
		name, ok := names[ch]
		if !ok {
			continue // gone or hidden
		}
		c := by[ch]
		if c == nil {
			c = &ChannelAvailability{Channel: ch, Name: name, Days: make([]AvailabilityDay, days)}
			for d := range c.Days {
				c.Days[d].Day = now.AddDate(0, 0, -(days - 1 - d)).Format(time.DateOnly)
			}
			by[ch] = c
		}
		c.Up += u
		c.Down += dn
		c.Cuts += cuts
		if i, ok := dayIndex[day]; ok {
			c.Days[i].Up, c.Days[i].Down = u, dn
		}
		up += u
		down += dn
	}
	if err := rows.Err(); err != nil {
		return rep, err
	}
	if up+down > 0 {
		rep.Available = float64(up) / float64(up+down)
	}
	for _, c := range by {
		if c.Up+c.Down > 0 {
			c.Available = float64(c.Up) / float64(c.Up+c.Down)
		}
		rep.Channels = append(rep.Channels, *c)
	}
	sort.Slice(rep.Channels, func(i, j int) bool {
		a, b := rep.Channels[i], rep.Channels[j]
		if a.Down != b.Down {
			return a.Down > b.Down
		}
		return a.Name < b.Name
	})
	return rep, nil
}

// signalTracker turns the channels' signal each minute into minutes and cuts (a cut begins when a channel that had
// signal, or was just started, is found without it).
type signalTracker struct {
	down map[string]bool
}

func (t *signalTracker) minute(m *Module) map[string]signalMinute {
	src, ok := m.streams.(module.SignalSource)
	if !ok {
		return nil
	}
	if t.down == nil {
		t.down = map[string]bool{}
	}
	signals := src.Signals()
	out := map[string]signalMinute{}
	seen := map[string]bool{}
	for _, c := range m.streams.Channels() {
		up, running := signals[c.ID]
		if c.Hidden || !running {
			continue
		}
		seen[c.ID] = true
		out[c.ID] = signalMinute{up: up, cut: !up && !t.down[c.ID]}
		t.down[c.ID] = !up
	}
	for id := range t.down {
		if !seen[id] {
			delete(t.down, id) // stopped: a new cut starts afresh
		}
	}
	return out
}

// getAvailability answers GET /api/v1/iptv/availability?dias=7.
func (m *Module) getAvailability(w http.ResponseWriter, r *http.Request) {
	days, _ := strconv.Atoi(r.URL.Query().Get("dias"))
	if days == 0 {
		days = 7
	}
	rep, err := m.availabilityReport(days, time.Now())
	if err != nil {
		fail(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, rep)
}
