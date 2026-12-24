package radio

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// The audience over time. Every few seconds the listeners of each station (its outputs included) are counted into
// slots of five minutes of the server's clock, a file a day under radio-stats/<station>. No address is written: the
// different listeners of a day are told apart by a hash salted for that day, and only their number is kept once it ends.

const (
	statsDir   = "radio-stats"
	statsEvery = 10 * time.Second
	statsSave  = time.Minute
	// statsMinListen is how long someone listens before they count: players and directories open a stream only to
	// look at it.
	statsMinListen = 10 * time.Second
	statsKeep      = 3 * 366 // days
	slotMinutes    = 5
	slotsDay       = 24 * 60 / slotMinutes
)

// statSlot is five minutes of a station.
type statSlot struct {
	Measured float64 `json:"m,omitempty"` // seconds the server was counting
	Air      float64 `json:"a,omitempty"` // seconds on the air
	Listened float64 `json:"l,omitempty"` // seconds listened, everyone's added up
	Peak     int     `json:"p,omitempty"`
	Sessions int     `json:"s,omitempty"` // listeners who started
}

func (s *statSlot) add(o statSlot) {
	s.Measured += o.Measured
	s.Air += o.Air
	s.Listened += o.Listened
	s.Peak = max(s.Peak, o.Peak)
	s.Sessions += o.Sessions
}

// statDay is a day of a station.
type statDay struct {
	Slots []statSlot `json:"slots"` // slotsDay
	// Players and Outputs are the seconds listened with each player and on each mount point.
	Players map[string]float64 `json:"players,omitempty"`
	Outputs map[string]float64 `json:"outputs,omitempty"`
	Unique  int                `json:"unique,omitempty"`
	// Salt and Seen tell the day's listeners apart, only while it lasts.
	Salt []byte   `json:"salt,omitempty"`
	Seen []uint64 `json:"seen,omitempty"`

	day  string
	seen map[uint64]struct{}
}

func newStatDay(day string) *statDay {
	d := &statDay{day: day, Salt: make([]byte, 16)}
	_, _ = rand.Read(d.Salt)
	d.fill()
	return d
}

// fill makes what a day read from its file may lack.
func (d *statDay) fill() {
	if len(d.Slots) != slotsDay {
		d.Slots = append(d.Slots, make([]statSlot, slotsDay)...)[:slotsDay]
	}
	if d.Players == nil {
		d.Players = map[string]float64{}
	}
	if d.Outputs == nil {
		d.Outputs = map[string]float64{}
	}
	d.seen = make(map[uint64]struct{}, len(d.Seen))
	for _, h := range d.Seen {
		d.seen[h] = struct{}{}
	}
}

// meet counts a listener of the day once.
func (d *statDay) meet(addr, agent string) {
	sum := sha256.Sum256(append(append([]byte(nil), d.Salt...), addr+"\n"+agent...))
	h := binary.LittleEndian.Uint64(sum[:])
	if _, ok := d.seen[h]; !ok {
		d.seen[h] = struct{}{}
		d.Unique++
	}
}

// statsKeeper holds the day being counted of each station.
type statsKeeper struct {
	mu   sync.Mutex
	dir  string
	days map[string]*statDay
	last time.Time // the last count
}

func (k *statsKeeper) path(station, day string) string {
	return filepath.Join(k.dir, station, day+".json")
}

// read is a day from its file; nil when there is none.
func (k *statsKeeper) read(station, day string) (*statDay, error) {
	data, err := os.ReadFile(k.path(station, day))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	d := &statDay{day: day}
	if err := json.Unmarshal(data, d); err != nil {
		return nil, fmt.Errorf("%s: %w", day, err)
	}
	d.fill()
	return d, nil
}

// write saves a day; one that ended loses what told its listeners apart.
func (k *statsKeeper) write(station string, d *statDay, ended bool) error {
	out := *d
	out.Seen = nil
	if ended {
		out.Salt = nil
	} else {
		for h := range d.seen {
			out.Seen = append(out.Seen, h)
		}
	}
	data, err := json.Marshal(out)
	if err != nil {
		return err
	}
	p := k.path(station, d.day)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(p+".tmp", data, 0o600); err != nil {
		return err
	}
	return os.Rename(p+".tmp", p)
}

// playerNames are parts of a player's User-Agent, the most telling first: browsers name each other.
var playerNames = []struct{ part, name string }{
	{"nodo", "Nodo"}, {"tunein", "TuneIn"}, {"radio.garden", "Radio Garden"}, {"radiogarden", "Radio Garden"}, {"simpleradio", "Simple Radio"},
	{"alexa", "Alexa"}, {"echo/", "Alexa"}, {"sonos", "Sonos"}, {"roku", "Roku"}, {"vlc", "VLC"}, {"winamp", "Winamp"}, {"foobar", "foobar2000"},
	{"itunes", "iTunes"}, {"applecoremedia", "iPhone, iPad o Mac"}, {"nsplayer", "Windows Media Player"}, {"windows-media-player", "Windows Media Player"},
	{"lavf", "FFmpeg"}, {"mpv", "mpv"}, {"exoplayer", "App de Android"}, {"stagefright", "App de Android"}, {"okhttp", "App de Android"},
	{"dalvik", "App de Android"}, {"edg/", "Edge"}, {"opr/", "Opera"}, {"firefox", "Firefox"}, {"chrome", "Chrome"}, {"safari", "Safari"},
}

// playerName is the program behind a User-Agent, "" when it is not a known one.
func playerName(agent string) string {
	low := strings.ToLower(agent)
	for _, p := range playerNames {
		if strings.Contains(low, p.part) {
			return p.name
		}
	}
	return ""
}

// statMount is a mount point to count: the station's own or one of its outputs.
type statMount struct {
	station, id string
	mt          *mount
}

func (m *Module) statMounts() []statMount {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []statMount
	for _, s := range m.st.Stations {
		if mt := m.mounts[s.ID]; mt != nil {
			out = append(out, statMount{s.ID, s.ID, mt}) // first of its station
			for _, o := range s.Outputs {
				if omt := m.mounts[o.ID]; omt != nil && m.outputs[o.ID] == s.ID {
					out = append(out, statMount{s.ID, o.ID, omt})
				}
			}
		}
	}
	return out
}

func (m *Module) runStats(ctx context.Context) {
	defer close(m.statsDone)
	t := time.NewTicker(statsEvery)
	defer t.Stop()
	saved := time.Now()
	for {
		select {
		case <-ctx.Done():
			m.saveStats()
			return
		case now := <-t.C:
			m.countListeners(now)
			if now.Sub(saved) >= statsSave {
				saved = now
				m.saveStats()
			}
		}
	}
}

// countListeners adds the listeners of now to the stations' day, for the time since the last count.
func (m *Module) countListeners(now time.Time) {
	mounts := m.statMounts()
	k := &m.stats
	k.mu.Lock()
	defer k.mu.Unlock()
	dt := now.Sub(k.last)
	if dt <= 0 || dt > 6*statsEvery { // the first count, or the machine slept
		dt = statsEvery
	}
	k.last = now
	sec, day := dt.Seconds(), now.Format(dayLayout)
	slot := (now.Hour()*60 + now.Minute()) / slotMinutes
	people := map[string]int{}
	for _, sm := range mounts {
		sm.mt.mu.RLock()
		closed := sm.mt.closed
		sm.mt.mu.RUnlock()
		if closed { // deleted since the list was made: its audience is gone too
			continue
		}
		d := k.days[sm.station]
		if d == nil || d.day != day {
			d = m.turnDayLocked(sm.station, d, day)
		}
		s := &d.Slots[slot]
		sm.mt.mu.RLock()
		if sm.id == sm.station {
			s.Measured += sec
			if sm.mt.active != nil {
				s.Air += sec
			}
		}
		n, listened := 0, 0.0
		for l := range sm.mt.listeners {
			since, heard := now.Sub(l.since), sec
			if !l.counted {
				if since < statsMinListen {
					continue
				}
				// Only this goroutine touches these fields.
				l.counted, l.player = true, playerName(l.agent)
				heard = min(since, 2*statsEvery).Seconds() // what they had listened before they counted
				s.Sessions++
				d.meet(l.addr, l.agent)
			} else if l.day != day {
				d.meet(l.addr, l.agent) // still here after midnight
			}
			l.day = day
			n++
			listened += heard
			d.Players[l.player] += heard
		}
		sm.mt.mu.RUnlock()
		if n > 0 {
			s.Listened += listened
			d.Outputs[sm.id] += listened
			people[sm.station] += n
			s.Peak = max(s.Peak, people[sm.station])
		}
	}
}

// turnDayLocked closes the day a station was at and opens another, which may have begun before the agent started.
func (m *Module) turnDayLocked(station string, old *statDay, day string) *statDay {
	k := &m.stats
	if old != nil {
		if err := k.write(station, old, true); err != nil {
			m.log.Warn("cannot save the audience", "station", station, "err", err)
		}
	}
	d, err := k.read(station, day)
	if err != nil {
		m.log.Warn("cannot read the audience of today, starting it again", "station", station, "err", err)
	}
	if d == nil {
		d = newStatDay(day)
	}
	k.days[station] = d
	return d
}

func (m *Module) saveStats() {
	k := &m.stats
	k.mu.Lock()
	defer k.mu.Unlock()
	for station, d := range k.days {
		if err := k.write(station, d, false); err != nil {
			m.log.Warn("cannot save the audience", "station", station, "err", err)
		}
	}
}

// forgetStats deletes the audience of a station that no longer exists.
func (m *Module) forgetStats(station string) {
	k := &m.stats
	k.mu.Lock()
	defer k.mu.Unlock()
	delete(k.days, station)
	if err := os.RemoveAll(filepath.Join(k.dir, station)); err != nil {
		m.log.Warn("cannot delete the station's audience", "station", station, "err", err)
	}
}

// cleanStats deletes the days older than statsKeep, and what tells apart the listeners of a day that ended while the
// agent was stopped.
func (m *Module) cleanStats(now time.Time) {
	k := &m.stats
	oldest, today := now.AddDate(0, 0, -statsKeep).Format(dayLayout), now.Format(dayLayout)
	for _, s := range m.stationsSorted() {
		entries, _ := os.ReadDir(filepath.Join(k.dir, s.ID))
		for i, e := range entries {
			day, ok := strings.CutSuffix(e.Name(), ".json")
			switch {
			case !ok || !dayRe.MatchString(day) || day >= today:
			case day < oldest:
				_ = os.Remove(k.path(s.ID, day))
			case i >= len(entries)-3: // only the last ones may have been left open
				k.mu.Lock()
				if d, err := k.read(s.ID, day); err == nil && d != nil && len(d.Salt) > 0 && k.days[s.ID] != nil && k.days[s.ID].day != day {
					_ = k.write(s.ID, d, true)
				}
				k.mu.Unlock()
			}
		}
	}
}
