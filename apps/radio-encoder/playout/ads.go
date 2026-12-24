package playout

import (
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// Advertising: the spots of each advertiser, with the dates they run, and the breaks («tandas») that play them at
// some times of the day. A break plays its spots in order, all of them or so many each time, going on where the
// last one stopped. Each spot that plays leaves a line in the broadcast log with its advertiser: the proof the
// report is made from. Kept in ads.json next to the settings.

// ActBreak is the event a break makes at each of its times.
const ActBreak = "break"

// Spot is an advert.
type Spot struct {
	ID         string `json:"id"`
	Advertiser string `json:"advertiser"`
	Name       string `json:"name"`
	Path       string `json:"path"`
	From       string `json:"from,omitempty"` // YYYY-MM-DD, the first day it runs; empty is any
	To         string `json:"to,omitempty"`   // and the last one
	Disabled   bool   `json:"disabled,omitempty"`
}

// Break is an advertising break.
type Break struct {
	ID    string   `json:"id"`
	Name  string   `json:"name"`
	Times []string `json:"times"` // HH:MM
	Days  []int    `json:"days,omitempty"`
	Spots []string `json:"spots"` // ids, in order
	// Max is how many spots play each time, taking turns; 0 is all of them.
	Max int `json:"max,omitempty"`
	// Open and Close are the station's jingles around the spots.
	Open     string `json:"open,omitempty"`
	Close    string `json:"close,omitempty"`
	Cut      bool   `json:"cut,omitempty"`
	Disabled bool   `json:"disabled,omitempty"`
}

// Ads is the station's advertising.
type Ads struct {
	Spots  []Spot  `json:"spots"`
	Breaks []Break `json:"breaks"`
}

// AdsView is the advertising as the page shows it.
type AdsView struct {
	Ads
	// Running are the spots whose dates and switch let them play today.
	Running []string   `json:"running"`
	Next    *NextEvent `json:"next,omitempty"`
}

// AdRef says which spot a queued track is.
type AdRef struct {
	Advertiser string `json:"advertiser"`
	Name       string `json:"name"`
	Break      string `json:"break,omitempty"`
}

const maxAds = 2000

func (p *Player) adsPath() string { return filepath.Join(filepath.Dir(p.statePath), "ads.json") }

// AdsView lists the advertising.
func (p *Player) AdsView() AdsView {
	now := time.Now()
	p.mu.Lock()
	defer p.mu.Unlock()
	v := AdsView{Ads: Ads{Spots: append([]Spot{}, p.ads.Spots...), Breaks: append([]Break{}, p.ads.Breaks...)}, Running: []string{},
		Next: nextEvent(p.ads.events(), now)}
	for _, s := range p.ads.Spots {
		if s.runs(now) {
			v.Running = append(v.Running, s.ID)
		}
	}
	return v
}

// SetAds checks and saves the advertising.
func (p *Player) SetAds(a Ads) error {
	p.mu.Lock()
	known := map[string]bool{}
	for _, s := range p.ads.Spots {
		known[s.Path] = true
	}
	for _, b := range p.ads.Breaks {
		known[b.Open], known[b.Close] = true, true
	}
	p.mu.Unlock()
	if err := a.check(known); err != nil {
		return err
	}
	if err := saveJSON(p.adsPath(), a); err != nil {
		return err
	}
	p.mu.Lock()
	p.ads = a
	p.mu.Unlock()
	paths := []string{}
	for _, s := range a.Spots {
		paths = append(paths, s.Path)
	}
	for _, b := range a.Breaks {
		paths = append(paths, b.Open, b.Close)
	}
	p.learn(paths, true) // so they go on the air at the station's loudness
	return nil
}

func (a *Ads) check(known map[string]bool) error {
	if len(a.Spots) > maxAds || len(a.Breaks) > maxAds {
		return errors.New("too many spots or breaks")
	}
	if a.Spots == nil {
		a.Spots = []Spot{}
	}
	if a.Breaks == nil {
		a.Breaks = []Break{}
	}
	ids := map[string]bool{}
	for i := range a.Spots {
		s := &a.Spots[i]
		s.Advertiser, s.Name, s.Path = strings.TrimSpace(s.Advertiser), strings.TrimSpace(s.Name), cleanPath(s.Path)
		if s.Advertiser == "" {
			return errors.New("a spot needs its advertiser")
		}
		if err := checkFile(s.Path, known); err != nil {
			return err
		}
		if s.Name == "" {
			s.Name = strings.TrimSuffix(filepath.Base(s.Path), filepath.Ext(s.Path))
		}
		for _, d := range []string{s.From, s.To} {
			if _, err := time.Parse(time.DateOnly, d); d != "" && err != nil {
				return errors.New("the dates are YYYY-MM-DD")
			}
		}
		if s.From != "" && s.To != "" && s.To < s.From {
			return errors.New("the last day is before the first one")
		}
		if s.ID == "" {
			s.ID = newID("s")
		}
		if ids[s.ID] {
			return errors.New("two spots have the same id")
		}
		ids[s.ID] = true
	}
	for i := range a.Breaks {
		b := &a.Breaks[i]
		b.Name, b.Open, b.Close = strings.TrimSpace(b.Name), cleanPath(b.Open), cleanPath(b.Close)
		if b.ID == "" {
			b.ID = newID("b")
		}
		for _, t := range b.Times {
			if !timeRe.MatchString(t) {
				return errors.New("the time is HH:MM, from 00:00 to 23:59")
			}
		}
		slices.Sort(b.Times)
		b.Times = slices.Compact(b.Times)
		if b.Times == nil {
			b.Times = []string{}
		}
		if err := checkDays(&b.Days); err != nil {
			return err
		}
		if b.Max < 0 {
			return errors.New("the number of spots cannot be negative")
		}
		for _, f := range []string{b.Open, b.Close} {
			if f == "" {
				continue
			}
			if err := checkFile(f, known); err != nil {
				return err
			}
		}
		keep := []string{} // a spot that was deleted leaves its breaks
		for _, id := range b.Spots {
			if ids[id] {
				keep = append(keep, id)
			}
		}
		b.Spots = keep
	}
	return nil
}

func checkDays(days *[]int) error {
	for _, d := range *days {
		if d < 0 || d > 6 {
			return errors.New("the days go from 0 (Sunday) to 6")
		}
	}
	slices.Sort(*days)
	*days = slices.Compact(*days)
	return nil
}

// runs says whether the spot plays on the day of now.
func (s Spot) runs(now time.Time) bool {
	day := now.Format(time.DateOnly)
	return !s.Disabled && (s.From == "" || day >= s.From) && (s.To == "" || day <= s.To)
}

// events are the timed events the breaks make.
func (a Ads) events() []Event {
	var out []Event
	for _, b := range a.Breaks {
		for _, t := range b.Times {
			out = append(out, Event{ID: b.ID + "@" + t, Name: b.Name, Time: t, Days: b.Days, Action: ActBreak, Path: b.ID,
				Cut: b.Cut, Disabled: b.Disabled})
		}
	}
	return out
}

// ErrNoSpots: the break has nothing to play today.
var ErrNoSpots = errors.New("the break has no spots for today")

// PlayBreak plays a break now, or after the song on the air.
func (p *Player) PlayBreak(id string) error { return p.playBreak(id, time.Now()) }

func (p *Player) playBreak(id string, now time.Time) error {
	p.mu.Lock()
	i := slices.IndexFunc(p.ads.Breaks, func(b Break) bool { return b.ID == id })
	if i < 0 {
		p.mu.Unlock()
		return errors.New("no such break")
	}
	b := p.ads.Breaks[i]
	byID := map[string]Spot{}
	for _, s := range p.ads.Spots {
		byID[s.ID] = s
	}
	from := 0
	if b.Max > 0 {
		from = p.breakAt[id]
	}
	p.mu.Unlock()

	name := b.Name
	if name == "" {
		name = ActBreak
	}
	paths := []string{b.Open, b.Close}
	for _, id := range b.Spots {
		paths = append(paths, byID[id].Path)
	}
	files := map[string]Track{} // what could be read of them
	for _, t := range p.resolveAll(paths, resolveWait) {
		if t != nil {
			files[t.Path] = *t
		}
	}
	var items []Item
	want := len(b.Spots)
	if b.Max > 0 {
		want = min(want, b.Max)
	}
	at := from
	for n := 0; n < len(b.Spots) && len(items) < want; n++ {
		at = (from + n) % len(b.Spots)
		s := byID[b.Spots[at]]
		at++ // the next time goes on after it
		if !s.runs(now) {
			continue
		}
		t, ok := files[s.Path]
		if !ok {
			continue // its file is missing: the others still go out
		}
		items = append(items, Item{Track: t, Quiet: true, Ad: &AdRef{Advertiser: s.Advertiser, Name: s.Name, Break: b.Name}})
	}
	if len(items) == 0 {
		return ErrNoSpots
	}
	jingle := func(path string) []Item {
		if t, ok := files[path]; ok {
			return []Item{{Track: t, Quiet: true}}
		}
		return nil
	}
	items = append(jingle(b.Open), append(items, jingle(b.Close)...)...)
	p.mu.Lock()
	p.breakAt[id] = at
	p.mu.Unlock()
	p.insertEvent(items, name, b.Cut, now)
	return nil
}
