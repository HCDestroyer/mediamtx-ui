package playout

import (
	"bufio"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
)

// Timed events: at a time of the day (on some days of the week) the automation plays a file, loads a playlist,
// says the time, starts, stops or changes its mode. A file either waits for the song on the air to end or cuts it
// with a short fade. Kept in events.json next to the settings.

// Event actions.
const (
	ActPlay     = "play"     // a file (an advert, an hourly ID)
	ActPlaylist = "playlist" // an M3U or PLS list, in its order
	ActTime     = "time"     // the time, from a folder of files named HHMM or HH (1500.mp3, 15.mp3)
	ActStart    = "start"
	ActStop     = "stop"
	ActMode     = "mode"
)

// Event is one timed event.
type Event struct {
	ID   string `json:"id"`
	Name string `json:"name,omitempty"`
	Time string `json:"time"`           // HH:MM
	Days []int  `json:"days,omitempty"` // 0 is Sunday; none is every day
	// Action is one of the Act constants; Path its file, list or folder; Mode the mode for ActMode.
	Action string `json:"action"`
	Path   string `json:"path,omitempty"`
	Mode   string `json:"mode,omitempty"`
	// Cut plays it now, fading the song on the air; otherwise it comes after that song.
	Cut      bool `json:"cut,omitempty"`
	Disabled bool `json:"disabled,omitempty"`
}

// NextEvent is the next event due.
type NextEvent struct {
	ID   string    `json:"id"`
	Name string    `json:"name"`
	At   time.Time `json:"at"`
}

// EventsView is the events as the page shows them.
type EventsView struct {
	Events []Event     `json:"events"`
	Next   *NextEvent  `json:"next,omitempty"`
	Last   *EventFired `json:"last,omitempty"`
}

// EventFired is the last event that ran, and how.
type EventFired struct {
	ID    string    `json:"id"`
	Name  string    `json:"name"`
	At    time.Time `json:"at"`
	Error string    `json:"error,omitempty"`
}

var timeRe = regexp.MustCompile(`^([01]\d|2[0-3]):[0-5]\d$`)

func (p *Player) eventsPath() string { return filepath.Join(filepath.Dir(p.statePath), "events.json") }

func (p *Player) loadEvents() {
	if raw, err := os.ReadFile(p.eventsPath()); err == nil {
		_ = json.Unmarshal(raw, &p.events)
	}
}

// Events lists the events and says which comes next.
func (p *Player) Events() EventsView {
	p.mu.Lock()
	defer p.mu.Unlock()
	v := EventsView{Events: append([]Event{}, p.events...), Last: p.lastEvent}
	if v.Last != nil {
		l := *v.Last
		v.Last = &l
	}
	v.Next = nextEvent(p.events, time.Now())
	return v
}

// SetEvents checks and saves the events.
func (p *Player) SetEvents(events []Event) error {
	for i := range events {
		e := &events[i]
		e.Name, e.Path = strings.TrimSpace(e.Name), strings.TrimSpace(e.Path)
		if !timeRe.MatchString(e.Time) {
			return errors.New("the time is HH:MM, from 00:00 to 23:59")
		}
		for _, d := range e.Days {
			if d < 0 || d > 6 {
				return errors.New("the days go from 0 (Sunday) to 6")
			}
		}
		slices.Sort(e.Days)
		e.Days = slices.Compact(e.Days)
		switch e.Action {
		case ActPlay, ActPlaylist:
			if st, err := os.Stat(e.Path); err != nil || st.IsDir() {
				return errors.New("no file at " + e.Path)
			}
		case ActTime:
			if st, err := os.Stat(e.Path); err != nil || !st.IsDir() {
				return errors.New("no folder at " + e.Path)
			}
		case ActMode:
			if e.Mode != ModeAuto && e.Mode != ModeAssisted {
				return errors.New("the mode is auto or assisted")
			}
		case ActStart, ActStop:
		default:
			return errors.New("unknown action " + e.Action)
		}
		if e.ID == "" {
			b := make([]byte, 6)
			_, _ = rand.Read(b)
			e.ID = "e" + hex.EncodeToString(b)
		}
	}
	raw, err := json.MarshalIndent(events, "", "  ")
	if err != nil {
		return err
	}
	tmp := p.eventsPath() + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, p.eventsPath()); err != nil {
		return err
	}
	p.mu.Lock()
	p.events = events
	p.mu.Unlock()
	// Measure the events' own files now, so they go on the air at the station's loudness.
	for _, e := range events {
		if e.Action == ActPlay {
			if t, err := p.resolve(e.Path); err == nil {
				p.mu.Lock()
				p.measureLocked(t)
				p.mu.Unlock()
			}
		}
	}
	return nil
}

// due says whether an event runs at the minute of now.
func (e Event) due(now time.Time) bool {
	return !e.Disabled && now.Format("15:04") == e.Time && (len(e.Days) == 0 || slices.Contains(e.Days, int(now.Weekday())))
}

// nextEvent is the first event due after now, within a week.
func nextEvent(events []Event, now time.Time) *NextEvent {
	start := now.Truncate(time.Minute).Add(time.Minute)
	for m := 0; m < 7*24*60; m++ {
		t := start.Add(time.Duration(m) * time.Minute)
		for _, e := range events {
			if e.due(t) {
				name := e.Name
				if name == "" {
					name = e.Action
				}
				return &NextEvent{ID: e.ID, Name: name, At: t}
			}
		}
	}
	return nil
}

// eventLoop runs the events at their minute. A minute the booth was closed is not made up for.
func (p *Player) eventLoop() {
	defer p.wg.Done()
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for {
		select {
		case <-p.ctx.Done():
			return
		case now := <-tick.C:
			p.tickEvents(now)
		}
	}
}

// tickEvents runs what is due at now and has not run this minute.
func (p *Player) tickEvents(now time.Time) {
	minute := now.Format("2006-01-02 15:04")
	p.mu.Lock()
	var due []Event
	for _, e := range p.events {
		if e.due(now) && p.fired[e.ID] != minute {
			p.fired[e.ID] = minute
			due = append(due, e)
		}
	}
	p.mu.Unlock()
	for _, e := range due {
		err := p.runEvent(e, now)
		f := &EventFired{ID: e.ID, Name: e.Name, At: now}
		if err != nil {
			f.Error = err.Error()
		}
		p.mu.Lock()
		p.lastEvent = f
		p.mu.Unlock()
	}
}

// runEvent does what an event says.
func (p *Player) runEvent(e Event, now time.Time) error {
	switch e.Action {
	case ActStart:
		p.Play()
		return nil
	case ActStop:
		p.Stop()
		return nil
	case ActMode:
		return p.SetMode(e.Mode)
	}
	var paths []string
	switch e.Action {
	case ActPlay:
		paths = []string{e.Path}
	case ActPlaylist:
		list, err := readPlaylist(e.Path)
		if err != nil {
			return err
		}
		paths = list
	case ActTime:
		f := timeFile(e.Path, now)
		if f == "" {
			return errors.New("no file for " + now.Format("15:04") + " in " + e.Path)
		}
		paths = []string{f}
	}
	var tracks []Track
	for _, path := range paths {
		if t, err := p.resolve(path); err == nil {
			tracks = append(tracks, t)
		}
	}
	if len(tracks) == 0 {
		return ErrNoTrack
	}
	name := e.Name
	if name == "" {
		name = e.Action
	}
	p.insertEvent(tracks, name, e.Cut)
	return nil
}

// insertEvent puts an event's tracks at the head of the queue, in order, and cuts the song on the air if asked.
func (p *Player) insertEvent(tracks []Track, name string, cut bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.next != nil && !p.next.sounding {
		p.dropNextLocked()
	}
	items := make([]Item, 0, len(tracks))
	for _, t := range tracks {
		it := p.item(t, false)
		it.Event = name
		items = append(items, it)
		p.measureLocked(t)
	}
	p.queue = append(items, p.queue...)
	p.playing = true
	if cut && p.cur != nil && (p.next == nil || !p.next.sounding) {
		p.cur.mix = p.cur.pos
		p.cur.fadeOut(skipFade)
	}
	p.changed()
}

// readPlaylist reads the files of an M3U or PLS list; relative paths are from the list's folder.
func readPlaylist(path string) ([]string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	dir := filepath.Dir(path)
	pls := strings.EqualFold(filepath.Ext(path), ".pls")
	var out []string
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(strings.TrimPrefix(sc.Text(), "\ufeff"))
		if pls {
			k, v, ok := strings.Cut(line, "=")
			if !ok || !strings.HasPrefix(strings.ToLower(k), "file") {
				continue
			}
			line = strings.TrimSpace(v)
		} else if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if strings.Contains(line, "://") {
			continue // streams are not files
		}
		line = filepath.FromSlash(strings.ReplaceAll(line, `\`, "/"))
		if !filepath.IsAbs(line) {
			line = filepath.Join(dir, line)
		}
		out = append(out, line)
	}
	if len(out) == 0 {
		return nil, errors.New("the list has no files")
	}
	return out, sc.Err()
}

// timeFile is the folder's file for the time: HHMM first (1530.mp3, or 15_30, 15-30, 15h30), else the hour (15.mp3).
func timeFile(dir string, now time.Time) string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return ""
	}
	hh, mm := now.Format("15"), now.Format("04")
	exact := map[string]bool{hh + mm: true, hh + "_" + mm: true, hh + "-" + mm: true, hh + "h" + mm: true}
	hour := ""
	for _, e := range entries {
		name := strings.ToLower(e.Name())
		base := strings.TrimSuffix(name, filepath.Ext(name))
		if e.IsDir() || !audioExt[filepath.Ext(name)] {
			continue
		}
		if exact[base] {
			return filepath.Join(dir, e.Name())
		}
		if base == hh || base == hh+"h" {
			hour = filepath.Join(dir, e.Name())
		}
	}
	return hour
}
