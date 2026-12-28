package uplink

import (
	"context"
	"encoding/binary"
	"errors"
	"math/rand/v2"
	"time"
)

// Capacity is what a link gave when it was measured.
type Capacity struct {
	ID   string  `json:"id"`
	Name string  `json:"name"`
	Mbps float64 `json:"mbps"` // 0: it did not answer
}

// Errors of Measure.
var (
	ErrBusy    = errors.New("a program is sending")
	ErrNoLinks = errors.New("no link reaches the server")
)

const (
	measureSize = 1316 + 16 // as a data packet of a stream
	measureMost = 60.0      // Mbit/s of a link: more is of no use to a stream, and may cost money
	measureWarm = 0.4       // part of the time given to finding the limit
)

// measuring is a measurement in progress.
type measuring struct {
	seq, to uint32 // to is no socket of the receiver, which throws these packets away after counting them
}

// Measure fills every link in use at once for a while, and tells what each one gives; those in reserve are spared. They
// are measured together because two may share the same way out. It needs that nobody is sending: the receiver counts
// these packets as a stream's.
func (s *Sender) Measure(ctx context.Context, during time.Duration) ([]Capacity, error) {
	s.mu.Lock()
	now := time.Now()
	if s.caller != nil && now.Sub(s.heard) < sourceGone || s.measure != nil {
		s.mu.Unlock()
		return nil, ErrBusy
	}
	any := false
	for _, l := range s.links {
		if l.usable(now) && l.p.Use == UseNormal {
			any = true
			l.window, l.slow, l.loss = max(l.window, firstWindow), false, 0
			clear(l.flight)
		}
	}
	if !any {
		s.mu.Unlock()
		return nil, ErrNoLinks
	}
	s.measure = &measuring{seq: rand.Uint32() >> 2, to: rand.Uint32() | 1<<31}
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.measure = nil
		for _, l := range s.links {
			clear(l.flight)
			l.loss = 0
		}
	}()

	wait := func(d time.Duration) error {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(d):
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.measure == nil {
			return ErrBusy // a program began: it goes first
		}
		return nil
	}
	warm := time.Duration(float64(during) * measureWarm)
	if err := wait(warm); err != nil {
		return nil, err
	}
	start := time.Now()
	s.mu.Lock()
	before := map[*link]uint64{}
	for _, l := range s.links {
		before[l] = l.got
	}
	s.mu.Unlock()
	if err := wait(during - warm); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	secs := time.Since(start).Seconds()
	var out []Capacity
	for _, l := range s.links {
		if l.p.Use != UseNormal {
			continue
		}
		c := Capacity{ID: l.p.ID, Name: l.p.Name}
		if from, ok := before[l]; ok {
			c.Mbps = float64(l.got-from) * measureSize * 8 / 1e6 / secs
		}
		out = append(out, c)
	}
	return out, nil
}

// fill gives a link that is being measured all it has room for.
func (s *Sender) fill(l *link, now time.Time) {
	m := s.measure
	if m == nil || !l.usable(now) || l.p.Use != UseNormal {
		return
	}
	// A server that is very near lets the window grow past what is looked for: it is held there. To stop sending instead
	// would leave the link empty, and measured as if it gave nothing.
	l.window = min(l.window, 1.5*measureMost*1e6*max(l.rtt, 5*time.Millisecond).Seconds()/(measureSize*8))
	for l.room(now) {
		b := make([]byte, measureSize)
		m.seq = (m.seq + 1) & 0x7FFFFFFF
		binary.BigEndian.PutUint32(b, m.seq)
		binary.BigEndian.PutUint32(b[4:], 0xC0000001) // a whole message, not encrypted
		binary.BigEndian.PutUint32(b[12:], m.to)
		l.send(packet{seq: m.seq, b: b}, now)
	}
}
