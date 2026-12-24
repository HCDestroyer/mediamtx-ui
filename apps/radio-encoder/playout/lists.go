package playout

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Saved lists: programmes the operator prepares once and queues when their time comes, by hand or as an event.
// They hold paths, so a file added to the library later is found. Kept in lists.json next to the settings.

// List is a saved list.
type List struct {
	ID    string   `json:"id"`
	Name  string   `json:"name"`
	Paths []string `json:"paths"`
}

// ListTrack is a file of a list as the page shows it.
type ListTrack struct {
	Track
	Missing bool `json:"missing,omitempty"` // no file there now
}

// ListView is a list with its tracks.
type ListView struct {
	ID     string      `json:"id"`
	Name   string      `json:"name"`
	Length float64     `json:"length"` // seconds on the air
	Tracks []ListTrack `json:"tracks"`
}

const (
	maxLists     = 500
	maxListFiles = 2000
)

// ErrNoList: the list was deleted.
var ErrNoList = errors.New("no such list")

func (p *Player) listsPath() string { return filepath.Join(filepath.Dir(p.statePath), "lists.json") }

// Lists gives every saved list.
func (p *Player) Lists() []ListView {
	p.mu.Lock()
	lists := append([]List{}, p.lists...)
	outside := make(map[string]Track, len(p.outside))
	for k, v := range p.outside {
		outside[k] = v
	}
	p.mu.Unlock()
	out := make([]ListView, 0, len(lists))
	for _, l := range lists {
		v := ListView{ID: l.ID, Name: l.Name, Tracks: make([]ListTrack, 0, len(l.Paths))}
		for _, path := range l.Paths {
			t, ok := p.lib.Track(path)
			if !ok && isOwn(path) {
				if own, err := p.resolve(path); err == nil {
					t, ok = own, true
				}
			}
			if !ok {
				if t, ok = outside[path]; !ok {
					t = Track{Path: path}
				}
				_, err := os.Stat(path)
				ok = err == nil
			}
			in, _, mix := t.points()
			if mix < 1e8 {
				v.Length += max(0, mix-in)
			}
			v.Tracks = append(v.Tracks, ListTrack{Track: t, Missing: !ok})
		}
		out = append(out, v)
	}
	return out
}

// SaveList adds a list (with no id) or changes one, and gives its id.
func (p *Player) SaveList(l List) (string, error) {
	l.Name = strings.TrimSpace(l.Name)
	if l.Name == "" {
		return "", errors.New("the list needs a name")
	}
	if len(l.Paths) > maxListFiles {
		return "", errors.New("a list holds 2000 files at most")
	}
	paths := make([]string, 0, len(l.Paths))
	for _, path := range l.Paths {
		if path = cleanPath(path); path != "" {
			paths = append(paths, path)
		}
	}
	l.Paths = paths
	p.listing.Lock()
	defer p.listing.Unlock()
	p.mu.Lock()
	lists := slices.Clone(p.lists)
	p.mu.Unlock()
	if l.ID == "" {
		if len(lists) >= maxLists {
			return "", errors.New("there are too many lists")
		}
		l.ID = newID("l")
		lists = append(lists, l)
	} else if i := listAt(lists, l.ID); i >= 0 {
		lists[i] = l
	} else {
		return "", ErrNoList
	}
	if err := saveJSON(p.listsPath(), lists); err != nil {
		return "", err
	}
	p.mu.Lock()
	p.lists = lists
	p.mu.Unlock()
	p.learn(l.Paths, false)
	return l.ID, nil
}

// DeleteList forgets a list; its files stay.
func (p *Player) DeleteList(id string) error {
	p.listing.Lock()
	defer p.listing.Unlock()
	p.mu.Lock()
	old, events := p.lists, p.events
	p.mu.Unlock()
	i := listAt(old, id)
	if i < 0 {
		return ErrNoList
	}
	for _, e := range events {
		if e.List == id {
			return errors.New("the event of " + e.Time + " plays this list: change that event first")
		}
	}
	lists := slices.Delete(slices.Clone(old), i, i+1)
	if err := saveJSON(p.listsPath(), lists); err != nil {
		return err
	}
	p.mu.Lock()
	p.lists = lists
	p.mu.Unlock()
	return nil
}

func listAt(lists []List, id string) int {
	return slices.IndexFunc(lists, func(l List) bool { return l.ID == id })
}

func (p *Player) list(id string) (List, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if i := listAt(p.lists, id); i >= 0 {
		return p.lists[i], nil
	}
	return List{}, ErrNoList
}

// QueueList puts a list's files in the queue, in order: next, or after the operator's other tracks.
func (p *Player) QueueList(id string, next bool) error {
	l, err := p.list(id)
	if err != nil {
		return err
	}
	var items []Item
	for _, t := range p.resolveAll(l.Paths, resolveWait) {
		if t != nil {
			items = append(items, Item{Track: *t})
		}
	}
	if len(items) == 0 {
		return ErrNoTrack
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	at := 0
	if next {
		if p.next != nil && !p.next.sounding {
			p.dropNextLocked()
		}
	} else {
		at = p.operatorEndLocked()
	}
	p.insertLocked(items, at)
	p.changed()
	return nil
}

// ImportList saves an M3U or PLS file as a list, named as the file, and gives its id.
func (p *Player) ImportList(path string) (string, error) {
	path = strings.TrimSpace(path)
	paths, err := readPlaylist(path)
	if err != nil {
		return "", err
	}
	return p.SaveList(List{Name: strings.TrimSuffix(filepath.Base(path), filepath.Ext(path)), Paths: paths})
}

// ExportList is a list as an M3U8 file, for any other program.
func (p *Player) ExportList(id string) (name string, m3u []byte, err error) {
	l, err := p.list(id)
	if err != nil {
		return "", nil, err
	}
	var b bytes.Buffer
	b.WriteString("#EXTM3U\r\n")
	for _, path := range l.Paths {
		if t, ok := p.lib.Track(path); ok {
			b.WriteString("#EXTINF:" + strconv.Itoa(int(t.Duration+0.5)) + "," + strings.NewReplacer("\r", " ", "\n", " ").Replace(t.Name()) + "\r\n")
		}
		b.WriteString(path + "\r\n")
	}
	return l.Name, b.Bytes(), nil
}

// QueuePaths are the files the operator queued, to save them as a list.
func (p *Player) QueuePaths() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := []string{}
	add := func(it Item) {
		if !it.Auto && it.Ad == nil {
			out = append(out, it.Track.Path)
		}
	}
	if p.next != nil && !p.next.sounding {
		add(p.nextIt)
	}
	for _, it := range p.queue {
		add(it)
	}
	return out
}

// ClearQueue empties the queue; the auto mode fills it again.
func (p *Player) ClearQueue() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.next != nil && !p.next.sounding {
		p.dropNextLocked()
	}
	p.queue = nil
	p.fillLocked()
	p.changed()
}

// operatorEndLocked is where the operator's part of the queue ends: the tracks the player chose come after it.
func (p *Player) operatorEndLocked() int {
	for i, q := range p.queue {
		if q.Auto {
			return i
		}
	}
	return len(p.queue)
}

// insertLocked puts new items in the queue at at, each with its id, and has them measured.
func (p *Player) insertLocked(items []Item, at int) {
	for i := range items {
		p.seq++
		items[i].ID = "q" + strconv.Itoa(p.seq)
		p.measureLocked(items[i].Track)
	}
	p.queue = slices.Insert(p.queue, at, items...)
}

// insertEvent puts an event's items at the head of the queue, in order, after those of other events of the same
// minute, and cuts the song on the air if asked.
func (p *Player) insertEvent(items []Item, name string, cut bool, now time.Time) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.ctx.Err() != nil { // its files took so long that the booth closed
		return
	}
	if p.next != nil && !p.next.sounding {
		p.dropNextLocked()
	}
	minute := now.Format("2006-01-02 15:04")
	for i := range items {
		items[i].Event, items[i].minute = name, minute
	}
	at := 0
	for at < len(p.queue) && p.queue[at].minute == minute {
		at++
	}
	p.insertLocked(items, at)
	p.playing = true
	if cut { // what cuts the song is wanted on the air more than the silence after it
		p.stopAfter = false
	}
	if cut && p.cur != nil && !p.cur.stays() && p.cur.minute != minute && p.cur.fadeN == 0 && (p.next == nil || !p.next.sounding) {
		p.cur.mix = p.cur.pos
		p.cur.fadeOut(skipFade)
	}
	p.changed()
}
