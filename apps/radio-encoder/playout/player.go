package playout

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"math/rand/v2"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"nodo/radioenc/capture"
	"nodo/radioenc/keep"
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
	// Auto: the player chose it to fill the queue; Event: a timed event put it there.
	Auto  bool   `json:"auto,omitempty"`
	Event string `json:"event,omitempty"`
	// Ad: it is a spot. Quiet: its name is not «now playing» (a spot, a jingle, the time).
	Ad     *AdRef  `json:"ad,omitempty"`
	Quiet  bool    `json:"quiet,omitempty"`
	Again  bool    `json:"-"` // a station with no end that has sounded: it is looked for when it falls silent
	minute string  // the minute of the event that put it there
	start  float64 // where it resumes, after a restart
}

// Playing is a track on a deck.
type Playing struct {
	Track  Track   `json:"track"`
	Pos    float64 `json:"pos"`  // seconds in the file
	Left   float64 `json:"left"` // seconds until it ends
	Fading bool    `json:"fading,omitempty"`
	Ad     *AdRef  `json:"ad,omitempty"`
}

// Played is a line of the broadcast log.
type Played struct {
	Name string    `json:"name"`
	Path string    `json:"path"`
	At   time.Time `json:"at"`
	Kind string    `json:"kind,omitempty"` // "" a track, or one of the Kind constants
	// Of a spot, written when it ends: who pays for it, its break, how long it sounded and whether it was cut.
	Advertiser string  `json:"advertiser,omitempty"`
	Break      string  `json:"break,omitempty"`
	Secs       float64 `json:"secs,omitempty"`
	Result     string  `json:"result,omitempty"` // "" whole, or ResultCut or ResultOff
}

// Kinds of the log's lines besides tracks.
const (
	KindCart = "cart"
	KindMic  = "mic"
	KindAd   = "ad"
	KindTime = "time" // the time, over the music
	// KindRelay is another station's stream, and KindIdent an identification over a song.
	KindRelay = "relay"
	KindIdent = "ident"
)

// How a spot went out, when it did not go out whole.
const (
	ResultCut = "cut" // skipped or stopped before its end
	ResultOff = "off" // no output was on the air during all or part of it: nobody could hear it whole
)

// Status is the player as the page shows it.
type Status struct {
	Mode    string `json:"mode"`
	Playing bool   `json:"playing"`
	// StopAfter: it stops when the song on the air ends.
	StopAfter bool     `json:"stopAfter,omitempty"`
	Now       *Playing `json:"now,omitempty"`
	Next      *Playing `json:"next,omitempty"` // the track coming in while the current one fades
	Queue     []Item   `json:"queue"`
	Log       []Played `json:"log"`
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
	// stopAfter stops it at the end of the song on the air.
	stopAfter bool
	cur       *deck
	next      *deck // decoding ahead, or coming in (next.sounding)
	nextIt    Item
	queue     []Item
	log       []Played
	seq       int
	busy      map[string]bool // tracks being measured
	saveCh    chan struct{}
	logCh     chan Played
	// carts is the cart wall and cartsOn the keys that sound; duck is the music's gain under them.
	carts   []CartPage
	cartsOn []*cartPlay
	duck    float32
	// mic is the open microphone; openMic opens a device (capture.Open, or a test's).
	mic                        *mic
	micSet                     atomic.Pointer[MicSettings]
	micTap                     atomic.Pointer[func([]float32)]
	micTurn                    sync.Mutex // one opening or closing at a time
	micDevice, micName, micErr string
	openMic                    func(string) (capture.Source, error)
	// events are the timed events; fired holds the minute each one last ran.
	// outside holds the files played from outside the library (events, files added by path), with their measure.
	outside map[string]Track
	// waves are the last waveforms asked for.
	waves waves
	// clocks are the rotation clocks; slot is where each one goes on (by its id).
	clocks    []Clock
	slot      map[string]int
	events    []Event
	fired     map[string]string
	lastEvent *EventFired
	// ads is the advertising; breakAt is where each break goes on in its spots. lists are the saved lists.
	ads     Ads
	breakAt map[string]int
	lists   []List
	relays  []RelayStation // relaystay.go
	// ident is the identification over the songs: identSongs counts them since the last one (identLast), and identOn is
	// the song that will have identTrack over it.
	ident      Ident
	identSongs int
	identLast  string
	identOn    *deck
	identTrack Track
	// voice is who says the time (TimeVoice): a string, read with and without the lock.
	voice   atomic.Value
	listing sync.Mutex // one change of the lists at a time: they are written without mu
	// isLive says whether any output is on the air (nil: always); live is its last answer.
	isLive func() bool
	live   bool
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
	// Items says what the ones that are not just a track are: by their place in Queue, and "" the current one.
	Items map[string]savedItem `json:"items,omitempty"`
	// Tracks is what was known of those files, by path: a start does not wait to read them again.
	Tracks  map[string]Track `json:"tracks,omitempty"`
	BreakAt map[string]int   `json:"breakAt,omitempty"`
	Log     []Played         `json:"log,omitempty"`
	Mic     string           `json:"mic,omitempty"` // the microphone's device (it always starts closed)
}

// savedItem is what a queued track keeps besides its file.
type savedItem struct {
	Event string `json:"event,omitempty"`
	Ad    *AdRef `json:"ad,omitempty"`
	Quiet bool   `json:"quiet,omitempty"`
	Again bool   `json:"again,omitempty"`
}

func (it Item) saved() savedItem {
	return savedItem{Event: it.Event, Ad: it.Ad, Quiet: it.Quiet, Again: it.Again}
}

func (s savedItem) on(it Item) Item {
	it.Event, it.Ad, it.Quiet, it.Again = s.Event, s.Ad, s.Quiet, s.Again
	return it
}

// NewPlayer makes the player of a library; it keeps its queue at statePath and tells each new song to onTitle.
// It picks up where it was: the same queue, and the song that was playing from where it stopped.
func NewPlayer(ctx context.Context, lib *Library, ffmpeg, statePath string, onTitle func(string)) *Player {
	p := &Player{lib: lib, ffmpeg: ffmpeg, statePath: statePath, onTitle: onTitle, mode: ModeAuto,
		busy: map[string]bool{}, saveCh: make(chan struct{}, 1), logCh: make(chan Played, 256), openMic: capture.Open,
		fired: map[string]string{}, outside: map[string]Track{}, slot: map[string]int{}, breakAt: map[string]int{}}
	p.ctx, p.cancel = context.WithCancel(ctx)
	p.loadMic()
	var f playerFile
	loadJSON(statePath, &f)
	p.pickUp(f)
	p.loadCarts()
	p.loadEvents()
	p.loadClocks()
	loadJSON(p.adsPath(), &p.ads)
	loadJSON(p.listsPath(), &p.lists)
	loadJSON(p.relaysPath(), &p.relays)
	loadJSON(p.identPath(), &p.ident)
	var voice TimeVoice
	loadJSON(p.voicePath(), &voice)
	p.voice.Store(voice.Voice)
	p.wg.Add(3)
	go p.saver()
	go p.logWriter()
	go p.eventLoop()
	p.mu.Lock()
	p.fillLocked()
	p.mu.Unlock()
	return p
}

// pickUp goes on where the last run left.
func (p *Player) pickUp(f playerFile) {
	if f.Mode == ModeAssisted {
		p.mode = ModeAssisted
	}
	p.playing, p.log, p.micDevice = f.Playing, f.Log, f.Mic
	if f.BreakAt != nil {
		p.breakAt = f.BreakAt
	}
	known := map[string]Track{}
	var ask []string
	for _, path := range append([]string{f.Current}, f.Queue...) {
		if t, ok := p.lib.Track(path); ok {
			known[path] = t
		} else if t, ok := f.Tracks[path]; ok && t.Path == path {
			known[path], p.outside[path] = t, t
		} else if path != "" {
			ask = append(ask, path)
		}
	}
	for _, t := range p.resolveAll(ask, startWait) {
		if t != nil {
			known[t.Path] = *t
		}
	}
	if t, ok := known[f.Current]; ok {
		p.queue = append(p.queue, f.Items[""].on(p.item(t, false)))
		p.queue[0].start = f.Pos
	}
	for i, path := range f.Queue {
		if t, ok := known[path]; ok {
			p.queue = append(p.queue, f.Items[strconv.Itoa(i)].on(p.item(t, false)))
		}
	}
}

// Close stops the automation and keeps its state for the next start.
func (p *Player) Close() {
	p.mu.Lock()
	for _, d := range []*deck{p.cur, p.next} {
		if d != nil && d.sounding {
			p.logSpotLocked(d) // it did not get to its end; the next start plays it again whole
		}
	}
	p.mu.Unlock()
	p.cancel()
	p.wg.Wait()
}

func (p *Player) item(t Track, auto bool) Item {
	p.seq++
	return Item{ID: "q" + strconv.Itoa(p.seq), Track: t, Auto: auto}
}

// Errors of the player's controls.
var (
	ErrNoTrack = errors.New("no audio file FFmpeg can read at that path")
	ErrNoItem  = errors.New("that track is no longer in the queue")
)

// Play starts the automation.
func (p *Player) Play() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.playing, p.stopAfter = true, false
	p.fillLocked()
	p.changed()
}

// StopAfter stops the automation when the song on the air ends, whole; off takes it back.
func (p *Player) StopAfter(on bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.stopAfter = on && p.playing && p.cur != nil && !p.cur.stays()
}

// Stop fades the song out and stays silent; Play goes on with the queue.
func (p *Player) Stop() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.playing, p.stopAfter = false, false
	if p.next != nil {
		p.dropNextLocked()
	}
	if p.cur != nil {
		p.cur.mix = math.Inf(1)
		p.cur.fadeOut(stopFade)
	}
	p.changed()
}

// SetLive tells the player how to know whether the station is on the air, for the spots' proof.
func (p *Player) SetLive(f func() bool) {
	p.mu.Lock()
	p.isLive = f
	p.mu.Unlock()
}

// checkLive asks it, and marks the spots that sound while nothing is on the air.
func (p *Player) checkLive() {
	p.mu.Lock()
	f := p.isLive
	p.mu.Unlock()
	live := f == nil || f() // not under the lock: it takes the booth's and the engine's
	p.mu.Lock()
	defer p.mu.Unlock()
	p.live = live
	for _, d := range []*deck{p.cur, p.next} {
		if d != nil && d.sounding && !live {
			d.off = true
		}
	}
}

// Next skips to the next track: the current one fades in a second while the next comes in.
func (p *Player) Next() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.stopAfter = false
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
	t, err := p.resolve(path)
	if err != nil {
		return Item{}, err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	it := p.item(t, false)
	if at == 0 && p.next != nil && !p.next.sounding { // it goes before the one decoding ahead
		p.dropNextLocked()
	}
	// The operator's tracks go before the ones the player chose.
	firstAuto := p.operatorEndLocked()
	if at < 0 || at > firstAuto {
		at = firstAuto
	}
	p.queue = append(p.queue[:at], append([]Item{it}, p.queue[at:]...)...)
	p.measureLocked(t)
	p.changed()
	return it, nil
}

// resolve is a track by its path: the library's, or any audio file FFmpeg reads (jingles, ads and hourly
// announcements usually live outside the library, so the auto mode never picks them).
func (p *Player) resolve(path string) (Track, error) {
	if path == TimePath {
		return timeTrack(time.Now(), p.TimeVoice().Voice), nil
	}
	if t, ok := p.relayTrack(path); ok {
		return t, nil
	}
	if t, ok := p.lib.Track(path); ok {
		return t, nil
	}
	info, err := os.Stat(path)
	if err != nil || info.IsDir() {
		return Track{}, ErrNoTrack
	}
	p.mu.Lock()
	known, ok := p.outside[path]
	p.mu.Unlock()
	if ok && known.Size == info.Size() && known.Mod == info.ModTime().Unix() {
		return known, nil
	}
	t := Track{Path: path, Size: info.Size(), Mod: info.ModTime().Unix()}
	if probe(p.ctx, p.ffmpeg, &t) != nil {
		return Track{}, ErrNoTrack
	}
	p.mu.Lock()
	p.outside[path] = t
	p.mu.Unlock()
	return t, nil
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
	st := Status{Mode: p.mode, Playing: p.playing, StopAfter: p.stopAfter, Queue: []Item{}, Log: append([]Played{}, p.log...), Error: p.lastErr}
	t := 0.0
	if p.cur != nil {
		st.Now = &Playing{Track: p.cur.shown(), Pos: p.cur.pos, Left: math.Max(0, p.cur.out-p.cur.pos), Fading: p.cur.fadeN > 0, Ad: p.cur.Ad}
		t = math.Max(0, math.Min(p.cur.mix, p.cur.out)-p.cur.pos)
	}
	if p.next != nil {
		if p.next.sounding {
			st.Next = &Playing{Track: p.next.shown(), Pos: p.next.pos, Left: math.Max(0, p.next.out-p.next.pos), Ad: p.next.Ad}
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
		if p.log[i].Kind == "" { // songs only: carts and the microphone do not count
			recent[p.log[i].Path] = true
		}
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
	ahead := p.queuedSecondsLocked()
	for ; n < keepAhead; n++ {
		pool := p.rotationLocked(all, time.Now().Add(time.Duration(ahead*float64(time.Second))))
		var pick []Track
		for _, t := range pool {
			if !recent[t.Path] && (lastArtist == "" || strings.ToLower(t.Artist) != lastArtist) {
				pick = append(pick, t)
			}
		}
		if len(pick) == 0 {
			for _, t := range pool {
				if !recent[t.Path] {
					pick = append(pick, t)
				}
			}
		}
		if len(pick) == 0 {
			pick = pool
		}
		t := pick[rand.IntN(len(pick))]
		ahead += t.Duration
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
		a, err := Analyze(p.ctx, p.ffmpeg, t.Path, t.Duration)
		measuring.Unlock()
		p.mu.Lock()
		defer p.mu.Unlock()
		delete(p.busy, t.Path)
		if err != nil {
			return
		}
		p.lib.setAnalysis(t.Path, a)
		if o, ok := p.outside[t.Path]; ok { // a file outside the library (an event's): kept while the booth runs
			o.Analysis = a
			p.outside[t.Path] = o
		}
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
	f := playerFile{Mode: p.mode, Playing: p.playing, Queue: []string{}, Log: p.log, Mic: p.micDevice,
		Items: map[string]savedItem{}, BreakAt: p.breakAt, Tracks: map[string]Track{}}
	outside := func(t Track) {
		if _, ok := p.lib.Track(t.Path); !ok {
			f.Tracks[t.Path] = t
		}
	}
	note := func(key string, it savedItem) {
		if it != (savedItem{}) {
			f.Items[key] = it
		}
	}
	queued := func(it Item) {
		note(strconv.Itoa(len(f.Queue)), it.saved())
		f.Queue = append(f.Queue, it.Track.Path)
		outside(it.Track)
	}
	if p.cur != nil && p.playing {
		f.Current, f.Pos = p.cur.t.Path, p.cur.pos
		outside(p.cur.t)
		if p.cur.Ad != nil || p.cur.t.Path == TimePath {
			f.Pos = 0 // a spot broken off is no spot: it plays again whole; the time will be another
		}
		note("", p.cur.savedItem)
	}
	if p.next != nil && (!p.next.sounding || p.playing) { // also the one coming in over the current
		queued(p.nextIt)
	}
	for _, it := range p.queue {
		if !it.Auto {
			queued(it)
		}
	}
	raw, err := json.Marshal(f)
	p.mu.Unlock()
	if err != nil {
		return
	}
	_ = keep.Write(p.statePath, raw)
}
