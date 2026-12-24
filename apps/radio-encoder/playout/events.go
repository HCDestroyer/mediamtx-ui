package playout

import (
	"bufio"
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
	ActRelay    = "relay"    // another station's stream, for some minutes
	ActTime     = "time"     // the time, with the booth's voice or a folder's files named HHMM or HH (1500.mp3, 15.mp3)
	ActStart    = "start"
	ActStop     = "stop"
	ActMode     = "mode"
)

// Event is one timed event.
type Event struct {
	ID   string `json:"id"`
	Name string `json:"name,omitempty"`
	Time string `json:"time"` // HH:MM
	// Every repeats it through the day, every so many minutes from Time backwards and forwards; 0 is once a day.
	Every int   `json:"every,omitempty"`
	Days  []int `json:"days,omitempty"` // 0 is Sunday; none is every day
	// Action is one of the Act constants; Path its file, list or folder; Mode the mode for ActMode.
	Action string `json:"action"`
	// For ActTime, no path is the booth's own voice.
	Path string `json:"path,omitempty"`
	List string `json:"list,omitempty"` // a saved list's id, instead of a list file in Path
	Mode string `json:"mode,omitempty"`
	// URL and Minutes are the station of ActRelay.
	URL     string `json:"url,omitempty"`
	Minutes int    `json:"minutes,omitempty"`
	// Cut plays it now, fading the song on the air; otherwise it comes after that song.
	Cut bool `json:"cut,omitempty"`
	// Over says the time over the song on the air, at once.
	Over     bool `json:"over,omitempty"`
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
	loadJSON(p.eventsPath(), &p.events)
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
	v.Next = nextEvent(append(p.ads.events(), p.events...), time.Now())
	return v
}

// SetEvents checks and saves the events.
func (p *Player) SetEvents(events []Event) error {
	p.mu.Lock()
	known := map[string]bool{}
	for _, e := range p.events {
		known[e.Path] = true
	}
	p.mu.Unlock()
	for i := range events {
		e := &events[i]
		e.Name, e.Path = strings.TrimSpace(e.Name), cleanPath(e.Path)
		if !timeRe.MatchString(e.Time) {
			return errors.New("the time is HH:MM, from 00:00 to 23:59")
		}
		if err := checkDays(&e.Days); err != nil {
			return err
		}
		if e.Every != 0 && !slices.Contains(everies, e.Every) {
			return errors.New("it repeats every 15, 30 or 60 minutes")
		}
		if e.Action != ActPlaylist {
			e.List = ""
		}
		if e.Action != ActTime {
			e.Over = false
		}
		if e.Action != ActRelay {
			e.URL, e.Minutes = "", 0
		}
		switch e.Action {
		case ActPlay, ActPlaylist:
			if e.List != "" {
				if _, err := p.list(e.List); err != nil {
					return err
				}
				e.Path = ""
			} else if err := checkFile(e.Path, known); err != nil {
				return err
			} else if e.Action == ActPlaylist && !listExt[strings.ToLower(filepath.Ext(e.Path))] {
				return errors.New("the list is an M3U, M3U8 or PLS file")
			}
		case ActTime:
			if e.Path == "" {
				break
			}
			if st, err := os.Stat(e.Path); err == nil && !st.IsDir() || err != nil && !known[e.Path] {
				return errors.New("no folder at " + e.Path)
			}
		case ActMode:
			if e.Mode != ModeAuto && e.Mode != ModeAssisted {
				return errors.New("the mode is auto or assisted")
			}
		case ActRelay:
			if _, err := RelayPath(e.URL, e.Minutes); err != nil {
				return err
			}
			e.URL, e.Path = strings.TrimSpace(e.URL), ""
		case ActStart, ActStop:
		default:
			return errors.New("unknown action " + e.Action)
		}
		if e.ID == "" {
			e.ID = newID("e")
		}
	}
	if err := saveJSON(p.eventsPath(), events); err != nil {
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
	return !e.Disabled && e.at(now) && (len(e.Days) == 0 || slices.Contains(e.Days, int(now.Weekday())))
}

// everies are the minutes after which an event may repeat.
var everies = []int{15, 30, 60}

// at says whether now's minute is one of the event's.
func (e Event) at(now time.Time) bool {
	if e.Every <= 0 {
		return now.Format("15:04") == e.Time
	}
	t, err := time.Parse("15:04", e.Time)
	return err == nil && (now.Minute()-t.Minute())%e.Every == 0
}

// nextEvent is the first event due after now, within a week.
func nextEvent(events []Event, now time.Time) *NextEvent {
	var next *NextEvent
	for _, e := range events {
		at, err := time.Parse("15:04", e.Time)
		if err != nil || e.Disabled {
			continue
		}
		step, first, n := 24*60, at.Hour()*60+at.Minute(), 8
		if e.Every > 0 {
			step, first, n = e.Every, at.Minute()%e.Every, 8*24*60/e.Every
		}
		for i := range n {
			t := time.Date(now.Year(), now.Month(), now.Day(), 0, first+i*step, 0, 0, now.Location())
			if !t.After(now) || !e.due(t) {
				continue
			}
			if next == nil || t.Before(next.At) {
				name := e.Name
				if name == "" {
					name = e.Action
				}
				next = &NextEvent{ID: e.ID, Name: name, At: t}
			}
			break
		}
	}
	return next
}

// eventLoop runs the events at their minute. A minute the booth was closed is not made up for.
func (p *Player) eventLoop() {
	defer p.wg.Done()
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	last := time.Now()
	for {
		select {
		case <-p.ctx.Done():
			return
		case <-tick.C:
			now := time.Now().Round(0) // by the clock on the wall, which may be set
			p.checkLive()
			if gap := now.Sub(last.Round(0)); gap > 0 && gap < 5*time.Minute { // the minutes a slow event took
				for at := last.Add(time.Minute); at.Before(now); at = at.Add(time.Minute) {
					p.tickEvents(at)
				}
			}
			p.tickEvents(now)
			last = now
		}
	}
}

// tickEvents runs what is due at now and has not run this minute.
func (p *Player) tickEvents(now time.Time) {
	minute := now.Format("2006-01-02 15:04")
	p.mu.Lock()
	var due []Event
	for _, e := range append(append([]Event{}, p.events...), p.ads.events()...) {
		if e.due(now) && p.fired[e.ID] != minute {
			p.fired[e.ID] = minute
			due = append(due, e)
		}
	}
	p.mu.Unlock()
	for _, e := range due {
		done := make(chan struct{})
		go func() {
			defer close(done)
			err := p.runEvent(e, now)
			f := &EventFired{ID: e.ID, Name: e.Name, At: now}
			if err != nil {
				f.Error = err.Error()
			}
			p.mu.Lock()
			p.lastEvent = f
			p.mu.Unlock()
		}()
		select { // in their order, but one whose disk does not answer holds nobody
		case <-done:
		case <-time.After(eventWait):
		}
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
	case ActBreak:
		return p.playBreak(e.Path, now)
	}
	var paths []string
	switch e.Action {
	case ActPlay:
		paths = []string{e.Path}
	case ActPlaylist:
		if e.List != "" {
			l, err := p.list(e.List)
			if err != nil {
				return err
			}
			paths = l.Paths
			break
		}
		list, err := readPlaylist(e.Path)
		if err != nil {
			return err
		}
		paths = list
	case ActRelay:
		at, err := RelayPath(e.URL, e.Minutes)
		if err != nil {
			return err
		}
		paths = []string{at}
	case ActTime:
		if e.Path == "" {
			paths = []string{TimePath}
			break
		}
		f := timeFile(e.Path, now)
		if f == "" {
			return errors.New("no file for " + now.Format("15:04") + " in " + e.Path)
		}
		paths = []string{f}
	}
	var items []Item
	for _, t := range p.resolveAll(paths, resolveWait) {
		if t != nil {
			items = append(items, Item{Track: *t, Quiet: e.Action != ActPlaylist})
		}
	}
	if len(items) == 0 {
		return ErrNoTrack
	}
	if e.Action == ActTime && e.Over {
		p.over(items[0].Track)
		return nil
	}
	name := e.Name
	if name == "" {
		name = e.Action
	}
	p.insertEvent(items, name, e.Cut, now)
	return nil
}

// readPlaylist reads the files of an M3U or PLS list; relative paths are from the list's folder.
func readPlaylist(path string) ([]string, error) {
	if !listExt[strings.ToLower(filepath.Ext(path))] {
		return nil, errors.New("the list is an M3U, M3U8 or PLS file")
	}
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
		if !isAudio(filepath.Ext(line)) {
			continue
		}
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
