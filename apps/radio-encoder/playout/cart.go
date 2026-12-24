package playout

import (
	"encoding/json"
	"errors"
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// The cart wall: pages of keys, each one a short file (a jingle, a sweeper, an effect) that sounds over the
// music when pressed. A key may lower the music while it sounds (the ducker), and pressing a key that sounds
// fades it out. The keys are kept in carts.json next to the settings, with each file's measure.

const (
	// CartKeys is the number of keys on a page; CartPages the most pages.
	CartKeys  = 12
	CartPages = 8
	// duckGain is how far the music goes down under a cart or the microphone (-12 dB).
	duckGain = 0.25
	duckDown = 0.3 // seconds to go down
	duckUp   = 0.8 // seconds to come back
)

// CartKey is one key of the wall.
type CartKey struct {
	Label string `json:"label,omitempty"`
	Path  string `json:"path,omitempty"`
	// Duck lowers the music while the key sounds.
	Duck    bool      `json:"duck,omitempty"`
	Measure *Analysis `json:"measure,omitempty"`
}

// CartPage is a page of keys.
type CartPage struct {
	Name string    `json:"name"`
	Keys []CartKey `json:"keys"`
}

// CartSound is a key that sounds now.
type CartSound struct {
	Page int     `json:"page"`
	Key  int     `json:"key"`
	Left float64 `json:"left"` // seconds
}

// CartsView is the wall as the page shows it.
type CartsView struct {
	Pages    []CartPage  `json:"pages"`
	Sounding []CartSound `json:"sounding"`
}

type cartPlay struct {
	page, key int
	duck      bool
	name      string
	d         *deck
}

// Errors of the cart wall.
var ErrNoKey = errors.New("that key has no file")

func (p *Player) cartsPath() string { return filepath.Join(filepath.Dir(p.statePath), "carts.json") }

// loadCarts reads the wall, or makes an empty first page.
func (p *Player) loadCarts() {
	var pages []CartPage
	if raw, err := os.ReadFile(p.cartsPath()); err == nil {
		_ = json.Unmarshal(raw, &pages)
	}
	p.carts = normalPages(pages)
}

// normalPages gives every page its CartKeys keys and the wall at least one page.
func normalPages(pages []CartPage) []CartPage {
	if len(pages) == 0 {
		pages = []CartPage{{Name: "Página 1"}}
	}
	if len(pages) > CartPages {
		pages = pages[:CartPages]
	}
	out := make([]CartPage, len(pages))
	for i, pg := range pages {
		keys := make([]CartKey, CartKeys)
		copy(keys, pg.Keys)
		out[i] = CartPage{Name: strings.TrimSpace(pg.Name), Keys: keys}
	}
	return out
}

// Carts is the wall and what sounds on it.
func (p *Player) Carts() CartsView {
	p.mu.Lock()
	defer p.mu.Unlock()
	v := CartsView{Pages: normalPages(p.carts), Sounding: []CartSound{}}
	for _, c := range p.cartsOn {
		v.Sounding = append(v.Sounding, CartSound{Page: c.page, Key: c.key, Left: math.Max(0, c.d.out-c.d.pos)})
	}
	return v
}

// SetCarts saves the wall. A key keeps its measure while its file stays; new files are measured in the background.
func (p *Player) SetCarts(pages []CartPage) error {
	pages = normalPages(pages)
	for _, pg := range pages {
		for _, k := range pg.Keys {
			if k.Path == "" {
				continue
			}
			if st, err := os.Stat(k.Path); err != nil || st.IsDir() {
				return errors.New("no file at " + k.Path)
			}
		}
	}
	p.mu.Lock()
	old := map[string]*Analysis{}
	for _, pg := range p.carts {
		for _, k := range pg.Keys {
			if k.Measure != nil {
				old[k.Path] = k.Measure
			}
		}
	}
	var todo []string
	for i := range pages {
		for j := range pages[i].Keys {
			k := &pages[i].Keys[j]
			k.Measure = old[k.Path]
			if k.Path != "" && k.Measure == nil {
				todo = append(todo, k.Path)
			}
		}
	}
	p.carts = pages
	p.mu.Unlock()
	if err := p.saveCarts(); err != nil {
		return err
	}
	for _, path := range todo {
		p.measureCart(path)
	}
	return nil
}

func (p *Player) saveCarts() error {
	p.mu.Lock()
	raw, err := json.MarshalIndent(p.carts, "", "  ")
	p.mu.Unlock()
	if err != nil {
		return err
	}
	tmp := p.cartsPath() + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, p.cartsPath())
}

// measureCart measures a key's file and keeps it with every key that plays it.
func (p *Player) measureCart(path string) {
	p.wg.Add(1)
	go func() {
		defer p.wg.Done()
		measuring.Lock()
		a, err := Analyze(p.ctx, p.ffmpeg, path)
		measuring.Unlock()
		if err != nil {
			return
		}
		p.mu.Lock()
		for i := range p.carts {
			for j := range p.carts[i].Keys {
				if p.carts[i].Keys[j].Path == path {
					p.carts[i].Keys[j].Measure = &a
				}
			}
		}
		p.mu.Unlock()
		_ = p.saveCarts()
	}()
}

// PlayCart sounds a key over the music, or fades it out when it already sounds.
func (p *Player) PlayCart(page, key int) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if page < 0 || page >= len(p.carts) || key < 0 || key >= len(p.carts[page].Keys) || p.carts[page].Keys[key].Path == "" {
		return ErrNoKey
	}
	for _, c := range p.cartsOn {
		if c.page == page && c.key == key && c.d.fadeN == 0 {
			c.d.fadeOut(0.2)
			return nil
		}
	}
	k := p.carts[page].Keys[key]
	t := Track{Path: k.Path}
	if k.Measure != nil {
		t.Analysis = *k.Measure
	}
	d := openDeck(p.ctx, &p.wg, p.ffmpeg, t, 0)
	d.mix = math.Inf(1)
	d.sounding = true
	name := k.Label
	if name == "" {
		name = t.Name()
	}
	p.cartsOn = append(p.cartsOn, &cartPlay{page: page, key: key, duck: k.Duck, name: name, d: d})
	return nil
}

// StopCarts fades out every key that sounds.
func (p *Player) StopCarts() {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, c := range p.cartsOn {
		c.d.fadeOut(0.3)
	}
}

// overlayLocked puts on the music what sounds over it: the music goes down while a ducking key or the microphone
// sounds, then the keys and the microphone are added.
func (p *Player) overlayLocked(out []float32, frames int) {
	duck := p.micOnLocked()
	for _, c := range p.cartsOn {
		duck = duck || c.duck && !c.d.done()
	}
	target := float32(1)
	if duck {
		target = duckGain
	}
	down, up := float32((1-duckGain)/(duckDown*Rate)), float32((1-duckGain)/(duckUp*Rate))
	if p.duck == 0 {
		p.duck = 1
	}
	for i := range frames {
		switch {
		case p.duck > target:
			p.duck = max(target, p.duck-down)
		case p.duck < target:
			p.duck = min(target, p.duck+up)
		}
		if p.duck != 1 {
			for c := range Channels {
				out[i*Channels+c] *= p.duck
			}
		}
	}
	keep := p.cartsOn[:0]
	for _, c := range p.cartsOn {
		c.d.take(out, frames)
		if !c.d.announced && c.d.given > 0 {
			c.d.announced = true
			p.recordLocked(Played{Name: c.name, Path: c.d.t.Path, At: time.Now(), Kind: KindCart})
		}
		if c.d.done() {
			c.d.close()
			continue
		}
		keep = append(keep, c)
	}
	p.cartsOn = keep
	p.mixMicLocked(out, frames)
	for i, v := range out { // a key over loud music must not wrap around
		out[i] = max(-1, min(1, v))
	}
}
