package iptv

import (
	"math"
	"net/http"
	"sort"
	"strconv"
	"sync/atomic"
	"time"

	"nodo/agent/internal/httpx"
)

// The quality history keeps, for each TV and day, the worst network report it sent that day. The panel draws from it
// how many TVs looked bad each day and which zones have the most trouble. Two months are kept.

// netDaysTable is one row per device and day.
const netDaysTable = `CREATE TABLE net_days (
	device_id INTEGER NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
	day TEXT NOT NULL,
	quality INTEGER NOT NULL,
	net TEXT NOT NULL,
	PRIMARY KEY (device_id, day)
);
CREATE INDEX net_days_day ON net_days(day);`

// Report qualities, worse is higher, as the panel's netQuality reads them.
const (
	netGood = 0
	netFair = 1
	netBad  = 2
)

// netDaysKept is how long the history lasts.
const netDaysKept = 60

// netQuality sums a report up, with the same rules as the panel: bad when the picture stops more than 6 times an hour
// watched, the app reopened 3 channels, the link is under 6 Mbps, shakes over 80 ms or a channel takes over 6 s to
// open; fair for milder versions of the same.
func netQuality(n NetReport) int {
	hours := max(float64(n.WatchedMin)/60, 1)
	stalls := float64(n.Stalls) / hours
	switch {
	case stalls > 6 || n.Recoveries >= 3 || (n.DownMbps > 0 && n.DownMbps < 6) || n.JitterMs > 80 || n.OpenMs > 6000:
		return netBad
	case stalls > 1 || n.Recoveries > 0 || (n.DownMbps > 0 && n.DownMbps < 15) || n.JitterMs > 30 || n.OpenMs > 3000:
		return netFair
	}
	return netGood
}

var netDaysPruned atomic.Int64 // unix time of the last clean-up

// keepNetDay records a report in the day's history: it replaces the day's row only when it is as bad or worse.
func (s *Store) keepNetDay(id int64, rep NetReport, raw string) error {
	at := time.Unix(rep.At, 0)
	if _, err := s.db.Exec(`INSERT INTO net_days(device_id, day, quality, net) VALUES (?, ?, ?, ?)
		ON CONFLICT(device_id, day) DO UPDATE SET quality = excluded.quality, net = excluded.net WHERE excluded.quality >= net_days.quality`,
		id, at.Format(time.DateOnly), netQuality(rep), raw); err != nil {
		return err
	}
	if last := netDaysPruned.Load(); rep.At-last > 3600 && netDaysPruned.CompareAndSwap(last, rep.At) {
		_, _ = s.db.Exec(`DELETE FROM net_days WHERE day < ?`, at.AddDate(0, 0, -netDaysKept).Format(time.DateOnly))
	}
	return nil
}

// QualityDay counts the TVs that reported on a day, by their worst report.
type QualityDay struct {
	Day  string `json:"day"`
	Good int    `json:"good"`
	Fair int    `json:"fair"`
	Bad  int    `json:"bad"`
}

// QualityZone counts a zone's TVs by their worst day in the period.
type QualityZone struct {
	Zone string `json:"zone"` // "" for subscribers with no zone
	TVs  int    `json:"tvs"`
	Good int    `json:"good"`
	Fair int    `json:"fair"`
	Bad  int    `json:"bad"`
}

// QualityHistory is what the panel's quality tab draws.
type QualityHistory struct {
	Days  []QualityDay  `json:"days"`
	Zones []QualityZone `json:"zones"`
	Worse []ZoneTrend   `json:"worse"` // zones that got worse in the last two days
}

// QualityHistory reads the last n days up to today, every day present (zeros where no TV reported), and the zones
// over the same days, the most troubled first.
func (s *Store) QualityHistory(n int, today time.Time) (QualityHistory, error) {
	first := today.AddDate(0, 0, -(n - 1)).Format(time.DateOnly)
	rows, err := s.db.Query(`SELECT n.device_id, n.day, n.quality, COALESCE(s.zone, '')
		FROM net_days n JOIN devices d ON d.id = n.device_id LEFT JOIN subscribers s ON s.id = d.subscriber_id
		WHERE n.day >= ?`, first)
	if err != nil {
		return QualityHistory{}, err
	}
	defer rows.Close()
	days := map[string]*QualityDay{}
	out := QualityHistory{Days: make([]QualityDay, n), Zones: []QualityZone{}}
	for i := range out.Days {
		out.Days[i].Day = today.AddDate(0, 0, i-(n-1)).Format(time.DateOnly)
		days[out.Days[i].Day] = &out.Days[i]
	}
	type tv struct {
		zone  string
		worst int
	}
	tvs := map[int64]*tv{}
	add := func(good, fair, bad *int, q int) {
		switch q {
		case netBad:
			*bad++
		case netFair:
			*fair++
		default:
			*good++
		}
	}
	for rows.Next() {
		var id int64
		var day, zone string
		var q int
		if err := rows.Scan(&id, &day, &q, &zone); err != nil {
			return QualityHistory{}, err
		}
		if d := days[day]; d != nil {
			add(&d.Good, &d.Fair, &d.Bad, q)
		}
		if t := tvs[id]; t == nil {
			tvs[id] = &tv{zone, q}
		} else {
			t.worst = max(t.worst, q)
		}
	}
	if err := rows.Err(); err != nil {
		return QualityHistory{}, err
	}
	zones := map[string]*QualityZone{}
	for _, t := range tvs {
		z := zones[t.zone]
		if z == nil {
			z = &QualityZone{Zone: t.zone}
			zones[t.zone] = z
		}
		z.TVs++
		add(&z.Good, &z.Fair, &z.Bad, t.worst)
	}
	for _, z := range zones {
		out.Zones = append(out.Zones, *z)
	}
	share := func(z QualityZone) float64 { return float64(z.Bad*2+z.Fair) / float64(z.TVs) }
	sort.Slice(out.Zones, func(i, j int) bool {
		a, b := out.Zones[i], out.Zones[j]
		if share(a) != share(b) {
			return share(a) > share(b)
		}
		return a.Zone < b.Zone
	})
	return out, nil
}

// qualityHistory answers GET /api/v1/iptv/quality?days=N (7 to 60, 14 by default).
func (m *Module) qualityHistory(w http.ResponseWriter, r *http.Request) {
	n, _ := strconv.Atoi(r.URL.Query().Get("days"))
	if n == 0 {
		n = 14
	}
	n = min(max(n, 7), netDaysKept)
	now := time.Now()
	h, err := m.store.QualityHistory(n, now)
	if err == nil {
		h.Worse, err = m.store.WorseZones(now)
	}
	if err != nil {
		fail(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, h)
}

// ZoneTrend is a zone whose TVs look worse lately than they used to: the share of TV-days with a bad link in the last
// two days against the seven days before.
type ZoneTrend struct {
	Zone      string  `json:"zone"`
	BadTVs    int     `json:"badTvs"`    // TVs with a bad day lately
	TVs       int     `json:"tvs"`       // TVs that reported lately
	Recent    float64 `json:"recent"`    // share of bad TV-days lately, 0–1
	Before    float64 `json:"before"`    // the same in the seven days before
	BeforeTVs int     `json:"beforeTvs"` // TVs that reported then
}

// A zone is flagged when at least zoneMinBad TVs of at least zoneMinTVs had a bad day lately, and the share of bad
// TV-days went up by zoneJump and at least doubled: one house never flags a zone, a zone that is always bad neither.
const (
	zoneMinTVs = 3
	zoneMinBad = 2
	zoneJump   = 0.2
)

// WorseZones lists the zones that got worse, the biggest jump first. Subscribers with no zone are not a sector and
// are left out.
func (s *Store) WorseZones(today time.Time) ([]ZoneTrend, error) {
	recentFrom := today.AddDate(0, 0, -1).Format(time.DateOnly)
	beforeFrom := today.AddDate(0, 0, -8).Format(time.DateOnly)
	rows, err := s.db.Query(`SELECT n.device_id, n.day >= ?, n.quality, s.zone
		FROM net_days n JOIN devices d ON d.id = n.device_id JOIN subscribers s ON s.id = d.subscriber_id
		WHERE n.day >= ? AND s.zone != ''`, recentFrom, beforeFrom)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	type tally struct {
		days, bad   [2]int // [before, recent]
		tvs, badTVs [2]map[int64]bool
	}
	zones := map[string]*tally{}
	for rows.Next() {
		var id int64
		var recent bool
		var q int
		var zone string
		if err := rows.Scan(&id, &recent, &q, &zone); err != nil {
			return nil, err
		}
		t := zones[zone]
		if t == nil {
			t = &tally{tvs: [2]map[int64]bool{{}, {}}, badTVs: [2]map[int64]bool{{}, {}}}
			zones[zone] = t
		}
		i := 0
		if recent {
			i = 1
		}
		t.days[i]++
		t.tvs[i][id] = true
		if q == netBad {
			t.bad[i]++
			t.badTVs[i][id] = true
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := []ZoneTrend{}
	for zone, t := range zones {
		if t.days[1] == 0 || len(t.tvs[1]) < zoneMinTVs || len(t.badTVs[1]) < zoneMinBad {
			continue
		}
		z := ZoneTrend{Zone: zone, BadTVs: len(t.badTVs[1]), TVs: len(t.tvs[1]), BeforeTVs: len(t.tvs[0]),
			Recent: float64(t.bad[1]) / float64(t.days[1])}
		if t.days[0] > 0 {
			z.Before = float64(t.bad[0]) / float64(t.days[0])
		}
		if z.Recent >= z.Before+zoneJump && z.Recent >= 2*z.Before {
			z.Recent, z.Before = math.Round(z.Recent*100)/100, math.Round(z.Before*100)/100
			out = append(out, z)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i].Recent-out[i].Before, out[j].Recent-out[j].Before
		if a != b {
			return a > b
		}
		return out[i].Zone < out[j].Zone
	})
	return out, nil
}
