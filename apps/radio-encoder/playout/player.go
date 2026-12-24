package playout

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Modes of the player.
const (
	// ModeAuto plays the queue and, when it runs low, adds tracks of the library at random: the station never
	// stops.
	ModeAuto = "auto"
	// ModeAssisted plays only what the operator queues, and stops at its end.
	ModeAssisted = "assisted"
)

const (
	preload   = 5.0 // seconds before its mix point the next track starts decoding
	keepAhead = 3   // tracks the auto mode keeps queued
	skipFade  = 1.0 // seconds a skipped track takes to fade
	stopFade  = 0.5
	history   = 50
	failWait  = 5 * time.Second
)

// Item is a track in the queue.
type Item struct {
	ID    string  `json:"id"`
	Track Track   `json:"track"`
	ETA   float64 `json:"eta"` // seconds until it starts sounding
	// Auto: the player chose it to fill the queue.
	Auto  bool    `json:"auto,omitempty"`
	start float64 // where it resumes, after a restart
}

// Playing is a track on a deck.
type Playing struct {
	Track  Track   `json:"track"`
	Pos    float64 `json:"pos"`  // seconds in the file
	Left   float64 `json:"left"` // seconds until it ends
	Fading bool    `json:"fading,omitempty"`
}

// Played is a line of the broadcast log.
type Played struct {
	Name string    `json:"name"`
	Path string    `json:"path"`
	At   time.Time `json:"at"`
}

// Status is the player as the page shows it.
type Status struct {
	Mode    string   `json:"mode"`
	Playing bool     `json:"playing"`
	Now     *Playing `json:"now,omitempty"`
	Next    *Playing `json:"next,omitempty"` // the track coming in while the current one fades
	Queue   []Item   `json:"queue"`
	Log     []Played `json:"log"`
	// Error is why the last track could not play (a file FFmpeg cannot decode).
	Error string `json:"error,omitempty"`
}

// Player is the automation: two decks, the queue and the log.
type Player struct {
	lib       *Library
	ffmpeg    string
	statePath string
	onTitle   func(string)
	ctx       context.Context
	cancel    context.CancelFunc
	wg        sync.WaitGroup // the decks' decoders, the measures and the saver

	mu      sync.Mutex
	mode    string
	playing bool
	cur     *deck
	next    *deck // decoding ahead, or coming in (next.sounding)
	nextIt  Item
	queue   []Item
	log     []Played
	seq     int
	busy    map[string]bool // tracks being measured
	saveCh  chan struct{}
	// failures counts the tracks in a row that gave no sound; lastErr says why the last one did not.
	failures  int
	lastErr   string
	holdUntil time.Time
}

type playerFile struct {
	Mode    string   `json:"mode"`
	Playing bool     `json:"playing"`
	Current string   `json:"current,omitempty"`
	Pos     float64  `json:"pos,omitempty"`
	Queue   []string `json:"queue"`
	Log     []Played `json:"log,omitempty"`
}

// NewPlayer makes the player of a library; it keeps its queue at statePath and tells each new song to onTitle.
// It picks up where it was: the same queue, and the song that was playing from where it stopped.
func NewPlayer(ctx context.Context, lib *Library, ffmpeg, statePath string, onTitle func(string)) *Player {
	p := &Player{lib: lib, ffmpeg: ffmpeg, statePath: statePath, onTitle: onTitle, mode: ModeAuto,
		busy: map[string]bool{}, saveCh: make(chan struct{}, 1)}
	p.ctx, p.cancel = context.WithCancel(ctx)
	if raw, err := os.ReadFile(statePath); err == nil {
		var f playerFile
		if json.Unmarshal(raw, &f) == nil {
			if f.Mode == ModeAssisted {
				p.mode = ModeAssisted
			}
			p.playing, p.log = f.Playing, f.Log
			if t, ok := lib.Track(f.Current); ok {
				p.queue = append(p.queue, p.item(t, false))
				p.queue[0].start = f.Pos
			}
			for _, path := range f.Queue {
				if t, ok := lib.Track(path); ok {
					p.queue = append(p.queue, p.item(t, false))
				}
			}
		}
	}
	p.wg.Add(1)
	go p.saver()
	p.mu.Lock()
	p.fillLocked()
	p.mu.Unlock()
	return p
}

// Close stops the automation and keeps its state for the next start.
func (p *Player) Close() {
	p.cancel()
	p.wg.Wait()
}

func (p *Player) item(t Track, auto bool) Item {
	p.seq++
	return Item{ID: "q" + strconv.Itoa(p.seq), Track: t, Auto: auto}
}

// Errors of the player's controls.
var (
	ErrNoTrack = errors.New("that file is not in the library")
	ErrNoItem  = errors.New("that track is no longer in the queue")
)

// Play starts the automation.
func (p *Player) Play() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.playing = true
	p.fillLocked()
	p.changed()
}

// Stop fades the song out and stays silent; Play goes on with the queue.
func (p *Player) Stop() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.playing = false
	if p.next != nil {
		p.dropNextLocked()
	}
	if p.cur != nil {
		p.cur.mix = math.Inf(1)
		p.cur.fadeOut(stopFade)
	}
	p.changed()
}

// Next skips to the next track: the current one fades in a second while the next comes in.
func (p *Player) Next() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.cur == nil {
		return
	}
	if p.next != nil && p.next.sounding { // already mixing: just end the old one
		p.cur.fadeOut(0.3)
		return
	}
	p.cur.mix = p.cur.pos
	p.cur.fadeOut(skipFade)
	p.changed()
}

// SetMode changes between the auto and the assisted modes.
func (p *Player) SetMode(mode string) error {
	if mode != ModeAuto && mode != ModeAssisted {
		return errors.New("the mode is auto or assisted")
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.mode = mode
	if mode == ModeAssisted { // the tracks it chose itself leave the queue
		q := p.queue[:0]
		for _, it := range p.queue {
			if !it.Auto {
				q = append(q, it)
			}
		}
		p.queue = q
	}
	p.fillLocked()
	p.changed()
	return nil
}

// Add queues a track of the library at position at (0 is next; past the end or -1 is last).
func (p *Player) Add(path string, at int) (Item, error) {
	t, ok := p.lib.Track(path)
	if !ok {
		return Item{}, ErrNoTrack
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	it := p.item(t, false)
	// The operator's tracks go before the ones the player chose.
	firstAuto := len(p.queue)
	for i, q := range p.queue {
		if q.Auto {
			firstAuto = i
			break
		}
	}
	if at < 0 || at > firstAuto {
		at = firstAuto
	}
	p.queue = append(p.queue[:at], append([]Item{it}, p.queue[at:]...)...)
	if at == 0 && p.next != nil && !p.next.sounding { // it goes before the one decoding ahead
		p.dropNextLocked()
	}
	p.measureLocked(t)
	p.changed()
	return it, nil
}

// Remove takes a track out of the queue.
func (p *Player) Remove(id string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.next != nil && !p.next.sounding && p.nextIt.ID == id {
		p.next.close()
		p.next = nil
		p.fillLocked()
		p.changed()
		return nil
	}
	for i, it := range p.queue {
		if it.ID == id {
			p.queue = append(p.queue[:i], p.queue[i+1:]...)
			p.fillLocked()
			p.changed()
			return nil
		}
	}
	return ErrNoItem
}

// Move puts a queued track at position to.
func (p *Player) Move(id string, to int) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.next != nil && !p.next.sounding {
		p.dropNextLocked() // the order changes: decode again whatever ends up first
	}
	for i, it := range p.queue {
		if it.ID == id {
			p.queue = append(p.queue[:i], p.queue[i+1:]...)
			to = max(0, min(to, len(p.queue)))
			it.Auto = false // the operator placed it
			p.queue = append(p.queue[:to], append([]Item{it}, p.queue[to:]...)...)
			p.changed()
			return nil
		}
	}
	return ErrNoItem
}

// dropNextLocked puts the track decoding ahead back at the head of the queue.
func (p *Player) dropNextLocked() {
	p.next.close()
	p.next = nil
	p.queue = append([]Item{p.nextIt}, p.queue...)
}

// Status says what plays and what comes, with when each track starts.
func (p *Player) Status() Status {
	p.mu.Lock()
	defer p.mu.Unlock()
	st := Status{Mode: p.mode, Playing: p.playing, Queue: []Item{}, Log: append([]Played{}, p.log...), Error: p.lastErr}
	t := 0.0
	if p.cur != nil {
		st.Now = &Playing{Track: p.cur.t, Pos: p.cur.pos, Left: math.Max(0, p.cur.out-p.cur.pos), Fading: p.cur.fadeN > 0}
		t = math.Max(0, math.Min(p.cur.mix, p.cur.out)-p.cur.pos)
	}
	if p.next != nil {
		if p.next.sounding {
			st.Next = &Playing{Track: p.next.t, Pos: p.next.pos, Left: math.Max(0, p.next.out-p.next.pos)}
			t = math.Max(0, p.next.mix-p.next.pos)
		} else {
			it := p.nextIt
			it.ETA = t
			st.Queue = append(st.Queue, it)
			in, _, mix := it.Track.points()
			t += math.Max(0, mix-in)
		}
	}
	for _, it := range p.queue {
		it.ETA = t
		st.Queue = append(st.Queue, it)
		in, _, mix := it.Track.points()
		t += math.Max(0, mix-math.Max(in, it.start))
	}
	return st
}

// fillLocked keeps the auto mode's queue full with tracks of the library at random: not one heard lately, and
// not the same artist twice in a row when it can help it.
func (p *Player) fillLocked() {
	if p.mode != ModeAuto {
		return
	}
	n := len(p.queue)
	if p.next != nil && !p.next.sounding {
		n++
	}
	if n >= keepAhead {
		return
	}
	all := p.lib.All()
	if len(all) == 0 {
		return
	}
	recent := map[string]bool{}
	lastArtist := ""
	for i := len(p.log) - 1; i >= 0 && len(recent) < len(all)/2; i-- {
		recent[p.log[i].Path] = true
	}
	mark := func(t Track) {
		recent[t.Path] = true
		lastArtist = strings.ToLower(t.Artist)
	}
	if p.cur != nil {
		mark(p.cur.t)
	}
	if p.next != nil {
		mark(p.nextIt.Track)
	}
	for _, it := range p.queue {
		mark(it.Track)
	}
	for ; n < keepAhead; n++ {
		var pick []Track
		for _, t := range all {
			if !recent[t.Path] && (lastArtist == "" || strings.ToLower(t.Artist) != lastArtist) {
				pick = append(pick, t)
			}
		}
		if len(pick) == 0 {
			for _, t := range all {
				if !recent[t.Path] {
					pick = append(pick, t)
				}
			}
		}
		if len(pick) == 0 {
			pick = all
		}
		t := pick[rand.IntN(len(pick))]
		p.queue = append(p.queue, p.item(t, true))
		mark(t)
		p.measureLocked(t)
	}
}

// measureLocked measures a track in the background (one at a time), so it mixes well when its turn comes.
func (p *Player) measureLocked(t Track) {
	if t.Analyzed || p.busy[t.Path] {
		return
	}
	p.busy[t.Path] = true
	p.wg.Add(1)
	go func() {
		defer p.wg.Done()
		measuring.Lock()
		a, err := Analyze(p.ctx, p.ffmpeg, t.Path)
		measuring.Unlock()
		p.mu.Lock()
		defer p.mu.Unlock()
		delete(p.busy, t.Path)
		if err != nil {
			return
		}
		p.lib.setAnalysis(t.Path, a)
		for i := range p.queue {
			if p.queue[i].Track.Path == t.Path {
				p.queue[i].Track.Analysis = a
			}
		}
		if p.next != nil && !p.next.sounding && p.nextIt.Track.Path == t.Path {
			p.dropNextLocked() // decode it again with its cue points and gain
		}
	}()
}

var measuring sync.Mutex

// changed asks the saver to keep the state.
func (p *Player) changed() {
	select {
	case p.saveCh <- struct{}{}:
	default:
	}
}

// saver writes the state when it changes, and every ten seconds while playing so a restart resumes close to
// where it was.
func (p *Player) saver() {
	defer p.wg.Done()
	tick := time.NewTicker(10 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-p.ctx.Done():
			p.save()
			return
		case <-p.saveCh:
		case <-tick.C:
			p.mu.Lock()
			on := p.cur != nil
			p.mu.Unlock()
			if !on {
				continue
			}
		}
		p.save()
	}
}

func (p *Player) save() {
	p.mu.Lock()
	f := playerFile{Mode: p.mode, Playing: p.playing, Queue: []string{}, Log: p.log}
	if p.cur != nil && p.playing {
		f.Current, f.Pos = p.cur.t.Path, p.cur.pos
	}
	if p.next != nil && !p.next.sounding {
		f.Queue = append(f.Queue, p.nextIt.Track.Path)
	}
	for _, it := range p.queue {
		if !it.Auto {
			f.Queue = append(f.Queue, it.Track.Path)
		}
	}
	raw, err := json.Marshal(f)
	p.mu.Unlock()
	if err != nil {
		return
	}
	_ = os.MkdirAll(filepath.Dir(p.statePath), 0o700)
	tmp := p.statePath + ".tmp"
	if os.WriteFile(tmp, raw, 0o600) == nil {
		_ = os.Rename(tmp, p.statePath)
	}
}
