package playout

import (
	"errors"
	"path/filepath"
	"slices"
	"strings"
)

// Another station can stay with no end: until the operator goes on to the next, or stops. What was planned still has
// its turn (an event or a break comes in at its time, and the station is back after it), and one that falls silent is
// looked for again after each song.

// maxRelayStations is the most saved stations.
const maxRelayStations = 200

// RelayStation is another station the operator saved, to connect without writing its address again.
type RelayStation struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	URL  string `json:"url"`
}

// ErrNoStation: the saved station was deleted.
var ErrNoStation = errors.New("that saved station is gone")

func (p *Player) relaysPath() string { return filepath.Join(filepath.Dir(p.statePath), "relays.json") }

// RelayStations gives the saved ones, by name.
func (p *Player) RelayStations() []RelayStation {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]RelayStation{}, p.relays...)
}

// SaveRelayStation adds a station (with no id) or changes one, and gives its id. An address is saved once.
func (p *Player) SaveRelayStation(s RelayStation) (string, error) {
	s.Name = strings.TrimSpace(s.Name)
	if s.Name == "" || len([]rune(s.Name)) > maxSong {
		return "", errors.New("the saved station needs a name")
	}
	at, err := RelayPath(s.URL, 0)
	if err != nil {
		return "", err
	}
	s.URL, _, _ = relayURL(at)
	return s.ID, p.changeRelays(func(all []RelayStation) ([]RelayStation, error) {
		if slices.ContainsFunc(all, func(o RelayStation) bool { return o.URL == s.URL && o.ID != s.ID }) {
			return nil, errors.New("that address is already saved")
		}
		if s.ID == "" {
			if len(all) >= maxRelayStations {
				return nil, errors.New("there are too many saved stations")
			}
			s.ID = newID("r")
			return append(all, s), nil
		}
		i := slices.IndexFunc(all, func(o RelayStation) bool { return o.ID == s.ID })
		if i < 0 {
			return nil, ErrNoStation
		}
		all[i] = s
		return all, nil
	})
}

// DeleteRelayStation forgets one; the events that connect with it keep its address.
func (p *Player) DeleteRelayStation(id string) error {
	return p.changeRelays(func(all []RelayStation) ([]RelayStation, error) {
		left := slices.DeleteFunc(all, func(o RelayStation) bool { return o.ID == id })
		if len(left) == len(p.RelayStations()) {
			return nil, ErrNoStation
		}
		return left, nil
	})
}

// relayTrack is a stream as a track, with the name it was saved with.
func (p *Player) relayTrack(path string) (Track, bool) {
	t, ok := relayTrack(path)
	if !ok {
		return t, false
	}
	address, _, _ := relayURL(path)
	for _, s := range p.RelayStations() {
		if s.URL == address {
			t.Title = s.Name
		}
	}
	return t, true
}

func (p *Player) changeRelays(change func([]RelayStation) ([]RelayStation, error)) error {
	p.listing.Lock()
	defer p.listing.Unlock()
	all, err := change(p.RelayStations())
	if err != nil {
		return err
	}
	slices.SortStableFunc(all, func(a, b RelayStation) int {
		return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	if err := saveJSON(p.relaysPath(), all); err != nil {
		return err
	}
	p.mu.Lock()
	p.relays = all
	p.mu.Unlock()
	return nil
}

// stays says whether a path is a station with no end.
func stays(path string) bool { return strings.HasPrefix(path, relayPath+"0:") }

// stays says whether the deck is a station with no end, still wanted on the air.
func (d *deck) stays() bool { return d != nil && d.fadeN == 0 && stays(d.t.Path) }

// yieldLocked gives an event its turn when a station with no end is on the air, which would never leave it one: the
// station goes away as when a song is cut, and waits behind what came, unless that is another one that stays.
func (p *Player) yieldLocked() {
	if !p.cur.stays() || len(p.queue) == 0 || p.next != nil {
		return
	}
	head := p.queue[0]
	if head.minute == "" || head.minute == p.cur.minute && head.Event == p.cur.Event {
		return
	}
	n, back := 0, true
	for ; n < len(p.queue) && p.queue[n].minute == head.minute; n++ {
		back = back && !stays(p.queue[n].Track.Path)
	}
	if back {
		p.returnLocked(p.cur, n)
	}
	p.cur.mix = p.cur.pos
	p.cur.fadeOut(skipFade)
	p.changed()
}

// comeBackLocked looks again, after one song, for a station with no end that went silent by itself. One that never
// sounded is not looked for: its address is most likely wrong.
func (p *Player) comeBackLocked(d *deck) {
	if d.stays() && d.Again && !d.heard.whole.Load() && p.playing && !p.stopAfter {
		p.returnLocked(d, min(1, len(p.queue)))
	}
}

func (p *Player) returnLocked(d *deck, at int) {
	it := d.savedItem.on(p.item(d.t, false))
	p.queue = slices.Insert(p.queue, at, it)
}
