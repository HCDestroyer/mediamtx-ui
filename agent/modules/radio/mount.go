package radio

import (
	"log/slog"
	"sync"
	"sync/atomic"
	"time"
)

const (
	ringSize = 1 << 21 // 2 MiB of audio per station: about 2 minutes at 128 kbps
	syncMax  = 4096    // sync points kept per station
	// syncEvery spaces the points a listener may start at, so the index stays small.
	syncEvery = 100 * time.Millisecond
	// stallAfter is how long an input may send nothing before the next one in priority takes the air.
	stallAfter = 2 * time.Second
	// holdPriority puts the waiting audio under every input.
	holdPriority = -1 << 30
)

// syncPoint is a place in the ring a listener can start at, with the stream's play time there.
type syncPoint struct {
	off uint64
	t   time.Duration
}

// frameRec is a frame of a batch: data is batch.buf[off:off+n].
type frameRec struct {
	off, n            int
	dur               time.Duration
	sync, header, bos bool
	rate, kbps        int
}

// batch is frames gathered from one read of a source, written to the ring at once so listeners wake once.
type batch struct {
	buf    []byte
	frames []frameRec
	format Format // what the framer found, FormatUnknown while it looks
}

func (b *batch) add(fr frame) {
	b.frames = append(b.frames, frameRec{off: len(b.buf), n: len(fr.data), dur: fr.dur, sync: fr.sync, header: fr.header,
		bos: fr.bos, rate: fr.rate, kbps: fr.kbps})
	b.buf = append(b.buf, fr.data...)
}

func (b *batch) reset() { b.buf, b.frames = b.buf[:0], b.frames[:0] }

// feeder is something that can be on the air of a station: a connected source (a studio, a booth) or the waiting
// audio.
type feeder struct {
	input    string // id of the station's input, "" for the waiting audio
	password string // the input's password when it connected: a new one disconnects it
	name     string
	priority int
	hold     bool
	addr     string
	agent    string
	ctype    string
	since    time.Time
	lastData atomic.Int64 // unix nanoseconds of the last bytes; 0 before the first
	bytes    atomic.Uint64
	kick     func()

	// Guarded by the mount's lock.
	title  string
	format Format
	kbps   int
	rate   int
	hdr    []byte // Ogg header pages of this feeder, sent when it takes the air
	icy    map[string]string
	// Silence detection (only while the station has it on): soundAt is when sound was last heard, loud counts the
	// frames with sound in a row (a click is not sound back), checked says the format can be read for silence, and
	// silent is the state last told.
	soundAt time.Time
	loud    int
	checked bool
	silent  bool
}

// loudFrames in a row are sound back after a silence (about 80 ms of MP3).
const loudFrames = 3

// isSilent says whether the feeder has been quiet for at least after (0: no detection).
func (f *feeder) isSilent(now time.Time, after time.Duration) bool {
	return after > 0 && !f.hold && f.checked && !f.soundAt.IsZero() && now.Sub(f.soundAt) >= after
}

// hear notes how quiet a frame was.
func (f *feeder) hear(q int8, now time.Time) {
	switch q {
	case quietNo:
		f.checked = true
		if f.loud++; f.loud >= loudFrames {
			f.soundAt = now
		}
	case quietYes:
		f.checked = true
		f.loud = 0
	}
}

func (f *feeder) alive(now time.Time) bool {
	if f.hold {
		return true
	}
	last := f.lastData.Load()
	return last != 0 && now.Sub(time.Unix(0, last)) < stallAfter
}

// mount is the live state of a station: its ring of audio, who feeds it and who listens.
type mount struct {
	id  string
	log *slog.Logger

	mu       sync.RWMutex
	data     []byte
	head     uint64 // bytes ever written
	t        time.Duration
	lastWall time.Time
	syncs    [syncMax]syncPoint
	nsync    uint64
	lastSync time.Duration
	wake     chan struct{}
	changed  chan struct{} // closed when the feeder on the air changes
	closed   bool

	format   Format
	ctype    string
	kbps     int
	rate     int
	hdr      []byte // Ogg headers of what is on the air
	hdrOff   uint64 // where they start in the ring
	title    string
	titleVer uint64
	defTitle string // title when the feeder has none
	songs    []song // the last titles on the air, the oldest first
	hls      segmenter

	feeders   []*feeder
	active    *feeder
	onAirAt   time.Time // when the feeder on the air took it
	switches  uint64
	airOff    uint64 // where the ring was at the last switch
	listeners map[*listener]struct{}
	seats     map[string]int // listeners by their key (seats.go)
	peak      int
	// silence is how long an input may stay silent before the next one takes the air; 0 is off. notify tells the
	// module when an input goes silent or gets its sound back.
	silence  time.Duration
	notify   func(f *feeder, silent bool, quiet time.Duration)
	sessions uint64
	bytesOut atomic.Uint64
}

func newMount(id string, log *slog.Logger) *mount {
	return &mount{id: id, log: log, data: make([]byte, ringSize), wake: make(chan struct{}), changed: make(chan struct{}),
		listeners: map[*listener]struct{}{}, seats: map[string]int{}}
}

// addFeeder puts a source on the station; it takes the air when it has the highest priority among those alive.
func (m *mount) addFeeder(f *feeder) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return false
	}
	m.feeders = append(m.feeders, f)
	m.pickLocked(time.Now())
	return true
}

func (m *mount) removeFeeder(f *feeder) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i, x := range m.feeders {
		if x == f {
			m.feeders = append(m.feeders[:i], m.feeders[i+1:]...)
			break
		}
	}
	m.pickLocked(time.Now())
}

// inputBusy says whether an input already has a source connected.
func (m *mount) inputBusy(input string) bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, f := range m.feeders {
		if !f.hold && f.input == input {
			return true
		}
	}
	return false
}

// pick re-chooses the feeder on the air: a stalled source gives way, a returning one takes it back.
func (m *mount) pick() {
	m.mu.Lock()
	m.pickLocked(time.Now())
	m.mu.Unlock()
}

// pickLocked puts on the air the alive input with the highest priority that has sound; when all of them are silent,
// the best silent one stays (silence is better than nothing).
func (m *mount) pickLocked(now time.Time) {
	var best, bestSilent *feeder
	better := func(f, b *feeder) bool {
		return b == nil || f.priority > b.priority || (f.priority == b.priority && f.since.Before(b.since))
	}
	for _, f := range m.feeders {
		silent := f.isSilent(now, m.silence)
		if silent != f.silent {
			f.silent = silent
			if m.notify != nil {
				m.notify(f, silent, now.Sub(f.soundAt))
			}
		}
		if !f.alive(now) {
			continue
		}
		if silent {
			if better(f, bestSilent) {
				bestSilent = f
			}
		} else if better(f, best) {
			best = f
		}
	}
	if best == nil {
		best = bestSilent
	}
	if best == m.active {
		return
	}
	prev := m.active
	m.active = best
	m.onAirAt = now
	m.switches++
	m.airOff = m.head
	close(m.changed)
	m.changed = make(chan struct{})
	if best == nil {
		m.closeSegmentLocked()
		m.log.Info("station off the air", "station", m.id)
		m.setTitleLocked(m.defTitle)
		return
	}
	if prev != nil {
		m.log.Info("station switched", "station", m.id, "from", prev.name, "to", best.name)
	} else {
		m.log.Info("station on the air", "station", m.id, "input", best.name)
	}
	m.adoptLocked(best)
	if best.format == FormatOgg && len(best.hdr) > 0 {
		// A chained Ogg stream: the listeners get the new headers inline, new listeners start from them.
		m.hdr, m.hdrOff = append(m.hdr[:0], best.hdr...), m.head
		m.writeLocked(best.hdr, 0, true)
		m.wakeLocked()
	}
	t := best.title
	if t == "" {
		t = m.defTitle
	}
	m.setTitleLocked(t)
}

func (m *mount) adoptLocked(f *feeder) {
	if f.format != FormatUnknown {
		m.format, m.kbps, m.rate = f.format, f.kbps, f.rate
		m.ctype = f.format.ContentType(f.ctype)
	}
}

func (m *mount) setTitleLocked(t string) {
	if t != m.title {
		m.title = t
		m.titleVer++
	}
	m.noteSongLocked()
}

// setTitle is a title sent by a feeder; listeners get it when that feeder is on the air.
func (m *mount) setTitle(f *feeder, t string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	f.title = t
	if m.active == f {
		if t == "" {
			t = m.defTitle
		}
		m.setTitleLocked(t)
	}
}

func (m *mount) setDefaultTitle(t string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.defTitle = t
	if m.active == nil || m.active.title == "" {
		m.setTitleLocked(t)
	}
}

// oggHeadMax is the most an Ogg stream's headers may take (a cover picture may be in them); a source whose headers
// never end is disconnected.
const oggHeadMax = 1 << 20

// writeBatch is what a feeder read: it reaches the ring only when the feeder is on the air.
func (m *mount) writeBatch(f *feeder, b *batch) {
	if len(b.frames) == 0 {
		return
	}
	now := time.Now()
	f.lastData.Store(now.UnixNano())
	f.bytes.Add(uint64(len(b.buf)))
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return
	}
	for _, fr := range b.frames {
		data := b.buf[fr.off : fr.off+fr.n]
		if fr.header {
			if fr.bos {
				f.hdr = f.hdr[:0]
			}
			if len(f.hdr)+len(data) > oggHeadMax {
				if f.kick != nil {
					go f.kick() // it takes locks of its own
				}
				return
			}
			f.hdr = append(f.hdr, data...)
			f.format = FormatOgg
		}
		if fr.kbps > 0 {
			f.kbps = fr.kbps
		}
		if fr.rate > 0 {
			f.rate = fr.rate
		}
		if m.silence > 0 && !fr.header {
			f.hear(frameQuiet(data), now)
		}
	}
	if f.soundAt.IsZero() {
		f.soundAt = now // silence counts from the first audio
	}
	if b.format != FormatUnknown {
		f.format = b.format
	}
	skipHeaders := false
	if m.active != f {
		if m.active == nil || !m.active.alive(now) || f.priority > m.active.priority || m.active.silent {
			m.pickLocked(now) // the first bytes of a source with priority
		}
		if m.active != f {
			return
		}
		// pickLocked already sent this feeder's headers, this batch's included.
		skipHeaders = f.format == FormatOgg && len(f.hdr) > 0
	}
	m.adoptLocked(f)
	for _, fr := range b.frames {
		data := b.buf[fr.off : fr.off+fr.n]
		if fr.header && skipHeaders {
			continue
		}
		if fr.header && fr.bos {
			m.hdr, m.hdrOff = m.hdr[:0], m.head
		}
		if fr.header {
			m.hdr = append(m.hdr, data...)
		}
		d := fr.dur
		if d == 0 && !fr.header {
			d = now.Sub(m.lastWall)
			if d > time.Second || d < 0 {
				d = 0
			}
		}
		m.writeLocked(data, d, fr.sync && (fr.bos || !fr.header))
	}
	m.lastWall = now
	m.wakeLocked()
}

// writeLocked appends data to the ring; sync records a point a listener can start at.
func (m *mount) writeLocked(data []byte, dur time.Duration, sync bool) {
	if sync && (m.nsync == 0 || m.t-m.lastSync >= syncEvery || dur == 0) {
		m.syncs[m.nsync%syncMax] = syncPoint{off: m.head, t: m.t}
		m.nsync++
		m.lastSync = m.t
		m.cutLocked()
	}
	for len(data) > 0 {
		i := int(m.head % ringSize)
		n := copy(m.data[i:], data)
		data = data[n:]
		m.head += uint64(n)
	}
	m.t += dur
}

func (m *mount) wakeLocked() {
	close(m.wake)
	m.wake = make(chan struct{})
}

// oldest is the first byte still in the ring.
func (m *mount) oldestLocked() uint64 {
	if m.head > ringSize {
		return m.head - ringSize
	}
	return 0
}

// startLocked is where a new listener begins: burst of play time before the live edge, at a sync point.
func (m *mount) startLocked(burst time.Duration) uint64 {
	oldest := m.oldestLocked()
	first := uint64(0)
	if m.nsync > syncMax {
		first = m.nsync - syncMax
	}
	pos := m.head
	for i := m.nsync; i > first; i-- {
		sp := m.syncs[(i-1)%syncMax]
		if sp.off < oldest {
			break
		}
		pos = sp.off
		if m.t-sp.t >= burst {
			break
		}
	}
	if m.format == FormatOgg && pos < m.hdrOff && m.hdrOff <= m.head {
		pos = m.hdrOff
	}
	return pos
}

// liveLocked is the newest sync point, where a listener that fell behind jumps to.
func (m *mount) liveLocked() uint64 {
	return m.startLocked(0)
}

// close ends the station: sources are kicked, listeners leave.
func (m *mount) close() {
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return
	}
	m.closed = true
	feeders := append([]*feeder(nil), m.feeders...)
	m.wakeLocked()
	close(m.changed)
	m.changed = make(chan struct{})
	m.mu.Unlock()
	for _, f := range feeders {
		if f.kick != nil {
			f.kick()
		}
	}
}

// kick disconnects the sources of an input ("" for all of them).
func (m *mount) kick(input string) int {
	m.mu.RLock()
	var ks []func()
	for _, f := range m.feeders {
		if !f.hold && (input == "" || f.input == input) && f.kick != nil {
			ks = append(ks, f.kick)
		}
	}
	m.mu.RUnlock()
	for _, k := range ks {
		k()
	}
	return len(ks)
}

// setSilence changes how long an input may stay silent; 0 turns detection off and clears it.
func (m *mount) setSilence(d time.Duration) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if d == m.silence {
		return
	}
	m.silence = d
	for _, f := range m.feeders {
		f.loud, f.checked, f.silent = 0, false, false
		f.soundAt = time.Now()
	}
	m.pickLocked(time.Now())
}
