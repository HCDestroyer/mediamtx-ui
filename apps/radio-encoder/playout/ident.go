package playout

import (
	"errors"
	"math/rand/v2"
	"path/filepath"
	"strings"
)

// The station's identification by itself: every so many songs, a file of a category (a sweeper, a jingle) sounds over
// the beginning of the song, which goes down while it speaks.

// Ident is how often, and which.
type Ident struct {
	// Every is after how many songs; 0 is never.
	Every    int    `json:"every"`
	Category string `json:"category"`
	// After is how many seconds into the song.
	After float64 `json:"after"`
}

// identRoom is the seconds a song must still have when it is time: a shorter one is left alone.
const identRoom = 15

func (p *Player) identPath() string { return filepath.Join(filepath.Dir(p.statePath), "ident.json") }

// Ident is the identification's settings.
func (p *Player) Ident() Ident {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.ident
}

// SetIdent checks and saves them.
func (p *Player) SetIdent(v Ident) error {
	v.Category = strings.TrimSpace(v.Category)
	switch {
	case v.Every < 0 || v.Every > 50:
		return errors.New("an identification goes from every song to every 50")
	case v.Every > 0 && v.Category == "":
		return errors.New("choose the category of the identifications")
	case !(v.After >= 0 && v.After <= 60):
		return errors.New("an identification comes in the first 60 seconds of the song")
	}
	if err := saveJSON(p.identPath(), v); err != nil {
		return err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.ident, p.identSongs, p.identOn = v, 0, nil
	return nil
}

// identLocked counts a song that begins, and chooses the identification when it is its turn.
func (p *Player) identLocked(d *deck) {
	if p.ident.Every <= 0 || strings.EqualFold(d.t.Category, p.ident.Category) {
		return
	}
	if p.identSongs++; p.identSongs < p.ident.Every {
		return
	}
	var pool []Track
	for _, t := range p.lib.All() {
		if strings.EqualFold(t.Category, p.ident.Category) {
			pool = append(pool, t)
		}
	}
	if len(pool) == 0 {
		return
	}
	i := rand.IntN(len(pool))
	if pool[i].Path == p.identLast { // not the same one twice in a row
		i = (i + 1) % len(pool)
	}
	p.identOn, p.identTrack = d, pool[i]
	p.measureLocked(pool[i])
}

// identifyLocked sounds the identification chosen for the song on the air when its second comes. With the microphone
// open, or the song leaving, it waits for the next song.
func (p *Player) identifyLocked() {
	d := p.identOn
	if d == nil {
		return
	}
	if d != p.cur && d != p.next || d.done() || d.fadeN > 0 {
		p.identOn = nil
		return
	}
	if d.pos-d.in < p.ident.After {
		return
	}
	p.identOn = nil
	if d.out-d.pos < identRoom || p.micOnLocked() {
		return
	}
	t := p.identTrack
	if now, ok := p.lib.Track(t.Path); ok { // its measure
		t = now
	}
	p.identSongs, p.identLast = 0, t.Path
	p.overLocked(t, cartPlay{page: -1, key: -1, duck: true, name: t.Name(), kind: KindIdent})
}

// withoutIdentsLocked leaves the identifications out of what the auto mode picks as songs, unless nothing else is left.
func (p *Player) withoutIdentsLocked(all []Track) []Track {
	if p.ident.Every <= 0 {
		return all
	}
	var out []Track
	for _, t := range all {
		if !strings.EqualFold(t.Category, p.ident.Category) {
			out = append(out, t)
		}
	}
	if len(out) == 0 {
		return all
	}
	return out
}
