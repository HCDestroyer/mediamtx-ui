package restream

import (
	"math"
	"slices"
	"sync"
	"time"

	"nodo/agent/internal/ts"
)

// pushQueue is what may wait for one destination: about 20 s of an 8 Mbps video.
const pushQueue = 20 << 20

// feedSub is one reader of what the encoder makes.
type feedSub struct {
	q *queue
	// lost says the reader was too slow and some video was dropped.
	lost func()
}

// fan hands what the encoder makes to every destination: a slow one never holds the others.
type fan struct {
	mu   sync.Mutex
	subs map[*feedSub]struct{}
	last time.Time // when the encoder last gave something

	an       *ts.Analyzer
	rest     []byte // the start of a packet that a read cut
	meter    meter
	keyAt    time.Time
	keyEvery float64 // seconds between the last keyframes
	// clock is the time of the last picture or sound that went out, in seconds. An encoder that starts again goes on
	// from it: for the platforms it is one video without a jump.
	clock float64
	ticks uint64
}

// pesWrap is where the clock of a transport stream starts again: 33 bits of 90 kHz.
const pesWrap = 1 << 33

func (f *fan) keepTime(t uint64) {
	if f.clock == 0 {
		f.clock, f.ticks = float64(t)/90000, t
		return
	}
	step := int64((t - f.ticks) & (pesWrap - 1))
	if step >= pesWrap/2 {
		step -= pesWrap
	}
	if step > 0 {
		f.clock, f.ticks = f.clock+float64(step)/90000, t
	}
}

// next is when the video of a new encoder must begin.
func (f *fan) next() float64 {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.clock == 0 {
		return 1
	}
	return f.clock + 0.2 // room for the pictures that are sent out of order
}

func newFan() *fan {
	return &fan{subs: map[*feedSub]struct{}{}, an: ts.NewAnalyzer(0)}
}

func (f *fan) subscribe(lost func()) *feedSub {
	s := &feedSub{q: newQueue(pushQueue), lost: lost}
	f.mu.Lock()
	f.subs[s] = struct{}{}
	f.mu.Unlock()
	return s
}

func (f *fan) leave(s *feedSub) {
	f.mu.Lock()
	delete(f.subs, s)
	f.mu.Unlock()
	s.q.close()
}

// write gives a chunk to everybody. The chunk belongs to the fan from here on.
func (f *fan) write(b []byte, now time.Time) {
	f.mu.Lock()
	f.last = now
	f.meter.add(len(b), now)
	f.watchKeys(b, now)
	subs := make([]*feedSub, 0, len(f.subs))
	for s := range f.subs {
		subs = append(subs, s)
	}
	f.mu.Unlock()
	for _, s := range subs {
		if !s.q.push(b) && s.lost != nil {
			s.lost()
		}
	}
}

// watchKeys measures how far apart the keyframes are: platforms refuse or cut a video with few of them.
func (f *fan) watchKeys(b []byte, now time.Time) {
	f.rest = append(f.rest, b...)
	i := 0
	for ; i+ts.PacketSize <= len(f.rest); i += ts.PacketSize {
		p := f.rest[i : i+ts.PacketSize]
		if p[0] != 0x47 {
			f.rest = nil
			return
		}
		f.an.Feed(p)
		prog := f.an.Current()
		if prog == nil || !ts.PUSI(p) {
			continue
		}
		if t, ok := ts.PESTime(p); ok && slices.ContainsFunc(prog.Streams, func(s ts.Stream) bool { return s.PID == ts.PID(p) }) {
			f.keepTime(t)
		}
		if !ts.RandomAccess(p) {
			continue
		}
		for _, s := range prog.Streams {
			if s.Kind == ts.KindVideo && s.PID == ts.PID(p) {
				if !f.keyAt.IsZero() {
					f.keyEvery = math.Round(now.Sub(f.keyAt).Seconds()*10) / 10
				}
				f.keyAt = now
			}
		}
	}
	f.rest = append(f.rest[:0], f.rest[i:]...)
}

// state is what the panel shows of the encoder's output: its bitrate and the seconds between keyframes. A gap in
// progress counts once it is longer than the last one.
func (f *fan) state(now time.Time) (kbps int, key float64) {
	f.mu.Lock()
	defer f.mu.Unlock()
	key = f.keyEvery
	if !f.keyAt.IsZero() {
		if gap := now.Sub(f.keyAt).Seconds(); gap > key && gap > 4 {
			key = math.Round(gap*10) / 10
		}
	}
	return f.meter.kbps(now), key
}

func (f *fan) lastAt() time.Time {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.last
}

// reset forgets the measures: the encoder starts again.
func (f *fan) reset() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.last, f.keyAt, f.keyEvery, f.meter, f.rest = time.Time{}, time.Time{}, 0, meter{}, nil
	f.an = ts.NewAnalyzer(0)
}

// meter measures a bitrate over the last seconds.
type meter struct {
	at    [6]int64 // the second each count belongs to
	bytes [6]int64
	first time.Time
}

func (m *meter) add(n int, now time.Time) {
	if m.first.IsZero() {
		m.first = now
	}
	sec := now.Unix()
	i := int(sec % int64(len(m.at)))
	if m.at[i] != sec {
		m.at[i], m.bytes[i] = sec, 0
	}
	m.bytes[i] += int64(n)
}

// kbps averages the seconds that are over, up to five.
func (m *meter) kbps(now time.Time) int {
	if m.first.IsZero() {
		return 0
	}
	sec := now.Unix()
	var sum int64
	for i, at := range m.at {
		if at < sec && at >= sec-5 {
			sum += m.bytes[i]
		}
	}
	span := min(sec-m.first.Unix(), 5)
	if span < 1 {
		return 0
	}
	return int(sum * 8 / 1000 / span)
}
