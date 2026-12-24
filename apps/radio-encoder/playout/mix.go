package playout

import (
	"strings"
	"sync"
	"time"

	"nodo/radioenc/capture"
)

// render makes the next frames of the station: the current track, and the next one over it while the current
// fades. It never waits: a deck that is not ready sounds as silence.
func (p *Player) render(frames int) []float32 {
	out := make([]float32, frames*Channels)
	p.mu.Lock()
	defer p.mu.Unlock()
	done := 0
	for done < frames {
		if p.cur == nil {
			if !p.playing || time.Now().Before(p.holdUntil) || !p.advanceLocked() {
				break
			}
		}
		p.yieldLocked()
		// Decode the next track ahead of its turn.
		if p.next == nil && p.playing && !p.stopAfter && p.cur.mix-p.cur.pos < p.aheadLocked() {
			p.openNextLocked()
		}
		// Its turn: it comes in while the current one fades out over what is left of it.
		if p.next != nil && !p.next.sounding && !p.stopAfter && (p.cur.pos >= p.cur.mix || p.cur.done()) {
			p.cur.fadeOut(p.cur.out - p.cur.pos)
			p.startLocked(p.next)
		}
		n := frames - done
		if p.next == nil || !p.next.sounding { // stop at the mix point, to bring the next track in exactly there
			if left := int((p.cur.mix - p.cur.pos) * Rate); left > 0 && left < n {
				n = left
			}
		}
		dst := out[done*Channels : (done+n)*Channels]
		p.cur.take(dst, n)
		p.announceLocked(p.cur)
		if p.next != nil && p.next.sounding {
			p.next.take(dst, n)
			p.announceLocked(p.next)
		}
		done += n
		if p.cur.done() {
			p.cur.close()
			p.checkLocked(p.cur)
			p.comeBackLocked(p.cur)
			p.cur = nil
			if p.next != nil && p.next.sounding {
				p.cur, p.next = p.next, nil
				p.fillLocked()
			} else if p.stopAfter {
				p.stopAfter, p.playing = false, false
				if p.next != nil {
					p.dropNextLocked()
				}
			}
			p.changed()
		}
	}
	p.overlayLocked(out, frames)
	return out
}

// advanceLocked starts the next track when nothing plays; false when there is none (the assisted mode then stops).
func (p *Player) advanceLocked() bool {
	if p.next == nil {
		p.openNextLocked()
	}
	if p.next == nil {
		if p.mode == ModeAssisted {
			p.playing = false
			p.changed()
		}
		return false
	}
	p.startLocked(p.next)
	p.cur, p.next = p.next, nil
	p.fillLocked()
	return true
}

// aheadLocked is how many seconds before its turn the next track starts decoding.
func (p *Player) aheadLocked() float64 {
	if len(p.queue) > 0 && strings.HasPrefix(p.queue[0].Track.Path, relayPath) {
		return relayAhead
	}
	return preload
}

// openNextLocked takes the head of the queue onto the free deck.
func (p *Player) openNextLocked() {
	p.fillLocked()
	if len(p.queue) == 0 {
		return
	}
	it := p.queue[0]
	p.queue = p.queue[1:]
	if t, ok := p.lib.Track(it.Track.Path); ok { // what was measured since it was queued
		it.Track = t
	}
	if it.Track.Path == TimePath { // the time it will be, not the one it was when queued
		wait := 0.0
		if p.cur != nil {
			wait = max(0, min(p.cur.mix, p.cur.out)-p.cur.pos)
		}
		it.Track = timeTrack(time.Now().Add(time.Duration(wait*float64(time.Second))), p.TimeVoice().Voice)
	}
	p.nextIt = it
	p.next = openDeck(p.ctx, &p.wg, p.ffmpeg, it.Track, it.start)
	p.next.savedItem, p.next.minute = it.saved(), it.minute
	p.fillLocked()
}

// startLocked gives a deck its turn: it is mixed into the station from now on.
func (p *Player) startLocked(d *deck) {
	d.sounding = true
	p.changed()
}

// announceLocked sends a deck's title (none for a spot or a jingle: the station's own) and logs it once it has
// given its first sound: a file that cannot be decoded never reaches the listeners' screens.
func (p *Player) announceLocked(d *deck) {
	if d.given == 0 {
		return
	}
	song, news := d.heard.due(d.given)
	if d.announced {
		if news {
			p.relaySongLocked(d, song)
		}
		return
	}
	d.announced, d.began = true, time.Now()
	d.Again = stays(d.t.Path)
	d.off = d.off || p.isLive != nil && !p.live
	if d.Ad == nil { // a spot is written when it ends, with how long it sounded
		kind := ""
		if _, _, ok := relayURL(d.t.Path); ok {
			kind = KindRelay
		}
		name := d.t.Name()
		if kind == KindRelay {
			name = d.heard.logName(name)
		}
		p.recordLocked(Played{Name: name, Path: d.t.Path, At: d.began, Kind: kind})
		if !d.Quiet && !isOwn(d.t.Path) {
			p.identLocked(d)
		}
	}
	if p.onTitle != nil {
		name := d.t.Name()
		if d.Quiet {
			name = song // of another station; "" for the rest
		}
		go p.onTitle(name)
	}
}

// relaySongLocked is a new song on the station that is connected: it goes out as this one's title, and to the log. With
// no song (its news, a spot) this station's own title is back.
func (p *Player) relaySongLocked(d *deck, song string) {
	if d == p.cur && p.next != nil && p.next.announced {
		return // it is going away: the title is the next one's
	}
	if song != "" {
		p.recordLocked(Played{Name: song, Path: d.t.Path, At: time.Now(), Kind: KindRelay})
	} else {
		p.changed()
	}
	if p.onTitle != nil {
		go p.onTitle(song)
	}
}

// logSpotLocked writes a spot that ended (nothing for any other track): when it went out, how long it sounded and
// whether it went out whole.
func (p *Player) logSpotLocked(d *deck) {
	if d.Ad == nil || d.given == 0 {
		return
	}
	result := ""
	switch {
	case d.out < d.full-0.3 || !d.done() || d.error() != "": // skipped, still going, or its file is broken
		result = ResultCut
	case d.off:
		result = ResultOff
	}
	p.recordLocked(Played{Name: d.Ad.Name, Path: d.t.Path, At: d.began, Kind: KindAd, Advertiser: d.Ad.Advertiser,
		Break: d.Ad.Break, Secs: round1(float64(d.given) / Rate), Result: result})
}

// checkLocked looks at a deck that ended: one that gave no sound failed. After three failures in a row the
// player waits a few seconds before the next try, rather than running through the whole library.
func (p *Player) checkLocked(d *deck) {
	p.logSpotLocked(d)
	if d.given > 0 {
		p.failures, p.lastErr = 0, ""
		return
	}
	p.failures++
	p.lastErr = d.t.Name()
	if e := d.error(); e != "" {
		p.lastErr += ": " + e
	}
	if p.failures >= 3 {
		p.holdUntil = time.Now().Add(failWait)
	}
}

// Source is the player as an input of the engine. The engine may close it (to open another input) without
// stopping the automation.
func (p *Player) Source() capture.Source {
	return &source{p: p, closed: make(chan struct{})}
}

type source struct {
	p      *Player
	start  time.Time
	sent   int64
	once   sync.Once
	closed chan struct{}
}

func (s *source) Format() capture.Format { return capture.Format{Rate: Rate, Channels: Channels} }
func (s *source) Name() string           { return "Automatización" }

func (s *source) Close() error {
	s.once.Do(func() { close(s.closed) })
	return nil
}

// Read gives the frames due by now, at least 10 ms of them, paced by the clock like a sound card.
func (s *source) Read() ([]float32, error) {
	if s.start.IsZero() {
		s.start = time.Now()
	}
	block := int64(Rate / 100)
	for {
		select {
		case <-s.closed:
			return nil, capture.ErrClosed
		default:
		}
		due := int64(time.Since(s.start).Seconds() * Rate)
		if n := due - s.sent; n >= block {
			n = min(n, block*10)
			s.sent += n
			if due-s.sent > Rate { // far behind (the computer slept): skip ahead rather than rush
				s.sent = due
			}
			return s.p.render(int(n)), nil
		}
		wait := time.Duration(float64(s.sent+block-due) / Rate * float64(time.Second))
		select {
		case <-s.closed:
			return nil, capture.ErrClosed
		case <-time.After(wait):
		}
	}
}
