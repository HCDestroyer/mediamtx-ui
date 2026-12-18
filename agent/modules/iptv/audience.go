package iptv

import (
	"context"
	"database/sql"
	"net/http"
	"sort"
	"strconv"
	"time"

	"nodo/agent/internal/httpx"
)

// Audience: every minute Nodo counts who watches each channel (the screens it already keeps for the plans' limits:
// TS, HLS and the multicast permits of its apps) and adds it up by hour. The report says which channels are watched,
// how much, the most viewers at once, and at what time of day; and which channels nobody watched.

const audienceTable = `CREATE TABLE audience (
	day TEXT NOT NULL,
	hour INTEGER NOT NULL,
	channel TEXT NOT NULL,
	minutes INTEGER NOT NULL,
	peak INTEGER NOT NULL,
	PRIMARY KEY (day, hour, channel)
);`

const (
	audienceEvery = time.Minute
	audienceKeep  = 120 // days
	audienceMax   = 90  // the longest report, in days
	audienceAll   = "*" // the row of all channels together: its peak is everyone watching at once
)

// AddAudience adds one minute of viewers by channel at t: minutes go up by the viewers, peak is the most at once.
func (s *Store) AddAudience(t time.Time, viewers map[string]int) error {
	if len(viewers) == 0 {
		return nil
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	day, hour := t.Format(time.DateOnly), t.Hour()
	for ch, n := range viewers {
		if n <= 0 {
			continue
		}
		if _, err := tx.Exec(`INSERT INTO audience (day, hour, channel, minutes, peak) VALUES (?, ?, ?, ?, ?)
			ON CONFLICT (day, hour, channel) DO UPDATE SET minutes = minutes + excluded.minutes, peak = MAX(peak, excluded.peak)`,
			day, hour, ch, n, n); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// PruneAudience forgets the days before the ones kept.
func (s *Store) PruneAudience(today time.Time) error {
	_, err := s.db.Exec(`DELETE FROM audience WHERE day < ?`, today.AddDate(0, 0, -audienceKeep).Format(time.DateOnly))
	return err
}

type audienceRow struct {
	day           string
	hour          int
	channel       string
	minutes, peak int
}

func (s *Store) audienceSince(from string) ([]audienceRow, string, error) {
	var first sql.NullString
	if err := s.db.QueryRow(`SELECT MIN(day) FROM audience`).Scan(&first); err != nil {
		return nil, "", err
	}
	rows, err := s.db.Query(`SELECT day, hour, channel, minutes, peak FROM audience WHERE day >= ?`, from)
	if err != nil {
		return nil, "", err
	}
	defer rows.Close()
	var out []audienceRow
	for rows.Next() {
		var r audienceRow
		if err := rows.Scan(&r.day, &r.hour, &r.channel, &r.minutes, &r.peak); err != nil {
			return nil, "", err
		}
		out = append(out, r)
	}
	return out, first.String, rows.Err()
}

// AudienceChannel is a channel in the report.
type AudienceChannel struct {
	Channel string  `json:"channel"`
	Name    string  `json:"name"`
	Hours   float64 `json:"hours"` // hours watched, all viewers together
	Share   float64 `json:"share"` // of all the hours watched, 0–1
	Peak    int     `json:"peak"`  // the most viewers at once
	PeakAt  int64   `json:"peakAt,omitempty"`
}

// AudienceReport is the audience of the last days.
type AudienceReport struct {
	Days      int               `json:"days"`
	From      string            `json:"from"`            // first day of the report
	Since     string            `json:"since,omitempty"` // first day Nodo counted, when it is later than From
	Hours     float64           `json:"hours"`           // all the hours watched
	Peak      int               `json:"peak"`            // the most viewers at once, all channels
	Channels  []AudienceChannel `json:"channels"`        // most watched first
	ByHour    [24]float64       `json:"byHour"`          // viewers on average at each hour of the day
	Daily     []AudienceDay     `json:"daily"`
	Unwatched []string          `json:"unwatched"` // channels nobody watched in those days (names)
}

// AudienceDay is the hours watched in a day.
type AudienceDay struct {
	Day   string  `json:"day"`
	Hours float64 `json:"hours"`
}

func (m *Module) audienceReport(days int, now time.Time) (AudienceReport, error) {
	days = min(max(days, 1), audienceMax)
	from := now.AddDate(0, 0, -(days - 1)).Format(time.DateOnly)
	rows, first, err := m.store.audienceSince(from)
	if err != nil {
		return AudienceReport{}, err
	}
	rep := AudienceReport{Days: days, From: from, Channels: []AudienceChannel{}, Daily: []AudienceDay{}, Unwatched: []string{}}
	if first > from {
		rep.Since = first
	}
	names := map[string]string{}
	var order []string
	if m.streams != nil {
		for _, c := range m.streams.Channels() {
			if !c.Hidden {
				names[c.ID] = c.Name
				order = append(order, c.ID)
			}
		}
	}
	by := map[string]*AudienceChannel{}
	daily := map[string]int{}
	var hourMin [24]int
	total := 0
	for _, r := range rows {
		if r.channel == audienceAll {
			rep.Peak = max(rep.Peak, r.peak)
			continue
		}
		c := by[r.channel]
		if c == nil {
			c = &AudienceChannel{Channel: r.channel, Name: names[r.channel]}
			if c.Name == "" {
				c.Name = r.channel
			}
			by[r.channel] = c
		}
		c.Hours += float64(r.minutes) / 60
		if r.peak > c.Peak {
			c.Peak = r.peak
			if t, err := time.ParseInLocation(time.DateOnly, r.day, now.Location()); err == nil {
				c.PeakAt = t.Add(time.Duration(r.hour) * time.Hour).Unix()
			}
		}
		total += r.minutes
		daily[r.day] += r.minutes
		hourMin[r.hour] += r.minutes
	}
	rep.Hours = float64(total) / 60
	for _, c := range by {
		if total > 0 {
			c.Share = c.Hours * 60 / float64(total)
		}
		rep.Channels = append(rep.Channels, *c)
	}
	sort.Slice(rep.Channels, func(i, j int) bool {
		if rep.Channels[i].Hours != rep.Channels[j].Hours {
			return rep.Channels[i].Hours > rep.Channels[j].Hours
		}
		return rep.Channels[i].Name < rep.Channels[j].Name
	})
	// Average viewers at each hour, over the days counted (not the days before Nodo started counting).
	counted := days
	if rep.Since != "" {
		if t, err := time.ParseInLocation(time.DateOnly, rep.Since, now.Location()); err == nil {
			counted = max(1, int(now.Sub(t).Hours()/24)+1)
		}
	}
	for h, n := range hourMin {
		rep.ByHour[h] = float64(n) / 60 / float64(counted)
	}
	for d := 0; d < days; d++ {
		day := now.AddDate(0, 0, -(days - 1 - d)).Format(time.DateOnly)
		if rep.Since != "" && day < rep.Since {
			continue
		}
		rep.Daily = append(rep.Daily, AudienceDay{Day: day, Hours: float64(daily[day]) / 60})
	}
	for _, id := range order {
		if by[id] == nil {
			rep.Unwatched = append(rep.Unwatched, names[id])
		}
	}
	return rep, nil
}

// countViewers is who watches each channel now.
func (m *Module) countViewers() map[string]int {
	out := map[string]int{}
	for _, s := range m.screens.list() {
		if s.Channel != "" {
			out[s.Channel]++
			out[audienceAll]++
		}
	}
	return out
}

// runAudience counts the viewers and the channels' signal every minute, and forgets old days once a day.
func (m *Module) runAudience(ctx context.Context) {
	t := time.NewTicker(audienceEvery)
	defer t.Stop()
	pruned := ""
	var signal signalTracker
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-t.C:
			if err := m.store.AddAudience(now, m.countViewers()); err != nil {
				m.log.Debug("audience not counted", "err", err)
			}
			if err := m.store.AddSignalMinute(now, signal.minute(m)); err != nil {
				m.log.Debug("channel signal not counted", "err", err)
			}
			if day := now.Format(time.DateOnly); day != pruned {
				pruned = day
				_ = m.store.PruneAudience(now)
				_ = m.store.PruneSignal(now)
			}
		}
	}
}

// LiveChannel is a channel being watched now: how many, and how (ts, hls, multicast) for each.
type LiveChannel struct {
	Channel string         `json:"channel"`
	Name    string         `json:"name"`
	Viewers int            `json:"viewers"`
	Kinds   map[string]int `json:"kinds"`
}

// LiveAudience is who watches now: everyone, how many homes, and by channel, most watched first.
type LiveAudience struct {
	Viewers     int           `json:"viewers"`
	Subscribers int           `json:"subscribers"`
	Channels    []LiveChannel `json:"channels"`
	At          int64         `json:"at"`
}

func (m *Module) liveAudience(now time.Time) LiveAudience {
	names := map[string]string{}
	if m.streams != nil {
		for _, c := range m.streams.Channels() {
			names[c.ID] = c.Name
		}
	}
	by := map[string]*LiveChannel{}
	subs := map[int64]bool{}
	out := LiveAudience{Channels: []LiveChannel{}, At: now.Unix()}
	for _, s := range m.screens.list() {
		if s.Channel == "" {
			continue
		}
		c := by[s.Channel]
		if c == nil {
			c = &LiveChannel{Channel: s.Channel, Name: names[s.Channel], Kinds: map[string]int{}}
			if c.Name == "" {
				c.Name = s.Channel
			}
			by[s.Channel] = c
		}
		c.Viewers++
		c.Kinds[s.Kind]++
		subs[s.Subscriber] = true
		out.Viewers++
	}
	out.Subscribers = len(subs)
	for _, c := range by {
		out.Channels = append(out.Channels, *c)
	}
	sort.Slice(out.Channels, func(i, j int) bool {
		if out.Channels[i].Viewers != out.Channels[j].Viewers {
			return out.Channels[i].Viewers > out.Channels[j].Viewers
		}
		return out.Channels[i].Name < out.Channels[j].Name
	})
	return out
}

// getLiveAudience answers GET /api/v1/iptv/audience/now.
func (m *Module) getLiveAudience(w http.ResponseWriter, r *http.Request) {
	httpx.WriteJSON(w, http.StatusOK, m.liveAudience(time.Now()))
}

// getAudience answers GET /api/v1/iptv/audience?dias=7.
func (m *Module) getAudience(w http.ResponseWriter, r *http.Request) {
	days, _ := strconv.Atoi(r.URL.Query().Get("dias"))
	if days == 0 {
		days = 7
	}
	rep, err := m.audienceReport(days, time.Now())
	if err != nil {
		fail(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, rep)
}
