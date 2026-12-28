package restream

import (
	"bytes"
	"context"
	"errors"
	"sync"
	"time"

	"nodo/agent/internal/media"
	"nodo/agent/internal/ts"
)

const (
	// tapKeeps is what a tap remembers, so that whoever changes to it starts at once and not from nothing.
	tapKeeps    = 4 * time.Second
	tapKeepsMax = 32 << 20
	// tapGap is the silence after which a source is taken as lost.
	tapGap = 3 * time.Second
)

type piece struct {
	at time.Time
	b  []byte
}

// tap keeps a source open, the main one and the backup alike, and opens it again for as long as it takes.
type tap struct {
	read func(ctx context.Context, emit func([]byte)) error

	mu    sync.Mutex
	last  time.Time // of the last picture
	since time.Time // pictures have come without a gap since
	eye   eye
	ring  []piece
	size  int
	sink  func([]byte)
	fault fault
	align media.Aligner // a source that loses its step finds it again
}

func (t *tap) run(ctx context.Context) {
	waits := []time.Duration{time.Second, 2 * time.Second, 4 * time.Second}
	for n := 0; ctx.Err() == nil; n++ {
		began := time.Now()
		err := t.read(ctx, t.take)
		if ctx.Err() != nil {
			return
		}
		f := fault{code: codeSignal}
		if !errors.As(err, &f) && err != nil {
			f.detail = err.Error()
		}
		t.mu.Lock()
		t.fault = f
		t.mu.Unlock()
		if time.Since(began) > 30*time.Second {
			n = 0
		}
		sleep(ctx, waits[min(n, len(waits)-1)])
	}
}

func (t *tap) take(b []byte) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.align.Write(b, func(b []byte) { t.keep(bytes.Clone(b), time.Now()) })
}

// keep takes whole packets.
func (t *tap) keep(b []byte, now time.Time) {
	if t.eye.sees(b) {
		if now.Sub(t.last) > tapGap {
			if !t.last.IsZero() { // what was kept from before the cut does not go on into this
				t.ring, t.size = nil, 0
			}
			t.since = now
		}
		t.last, t.fault = now, fault{}
	}
	t.ring = append(t.ring, piece{now, b})
	t.size += len(b)
	drop := 0
	for drop < len(t.ring)-1 && (now.Sub(t.ring[drop].at) > tapKeeps || t.size > tapKeepsMax) {
		t.size -= len(t.ring[drop].b)
		drop++
	}
	if drop > 0 {
		t.ring = append(t.ring[:0:0], t.ring[drop:]...)
	}
	if t.sink != nil {
		t.sink(b)
	}
}

// eye finds the pictures in a stream. Data alone does not tell that a channel is well: one without signal still sends
// its tables and its stuffing.
type eye struct {
	an    *ts.Analyzer
	rest  []byte
	pid   uint16
	known bool
}

// sees says whether b carries some video. A stream with none (a radio) is seen by its sound.
func (e *eye) sees(b []byte) (seen bool) {
	if e.an == nil {
		e.an = ts.NewAnalyzer(0)
	}
	e.rest = append(e.rest, b...)
	i := 0
	for ; i+ts.PacketSize <= len(e.rest); i += ts.PacketSize {
		p := e.rest[i : i+ts.PacketSize]
		if p[0] != 0x47 {
			continue
		}
		if e.an.Feed(p) {
			e.pid, e.known = 0, false
			for _, s := range e.an.Current().Streams {
				if s.Kind == ts.KindVideo || s.Kind == ts.KindAudio && !e.known {
					e.pid, e.known = s.PID, true
				}
				if s.Kind == ts.KindVideo {
					break
				}
			}
		}
		seen = seen || e.known && ts.PID(p) == e.pid && p[3]&0x10 != 0
	}
	e.rest = append(e.rest[:0], e.rest[i:]...)
	return seen
}

// attach gives what the tap remembers, and from then on everything it gets, to sink.
func (t *tap) attach(sink func([]byte)) (had time.Duration) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if len(t.ring) > 0 && time.Since(t.last) < tapGap {
		had = time.Since(t.ring[0].at)
		for _, p := range t.ring {
			sink(p.b)
		}
	}
	t.sink = sink
	return had
}

func (t *tap) detach() {
	t.mu.Lock()
	t.sink = nil
	t.mu.Unlock()
}

// alive says whether pictures are coming; steady, whether it has for a while.
func (t *tap) alive() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return time.Since(t.last) < tapGap
}

func (t *tap) steady(d time.Duration) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return time.Since(t.last) < tapGap && time.Since(t.since) >= d
}

func (t *tap) quiet() time.Duration {
	t.mu.Lock()
	defer t.mu.Unlock()
	return time.Since(t.last)
}

// why is what is wrong with a source that brings nothing.
func (t *tap) why() fault {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.fault.code == "" {
		return fault{code: codeSignal}
	}
	return t.fault
}

// sample reads from q the start of a stream until it has been looked at for long enough to know what it is.
func sample(ctx context.Context, q *queue, an *ts.Analyzer, least time.Duration) []byte {
	ctx, cancel := context.WithTimeout(ctx, least+5*time.Second)
	defer cancel()
	enough := time.Now().Add(least)
	var out []byte
	fed := 0
	for {
		b, ok := q.pop(ctx)
		if !ok {
			return out
		}
		out = append(out, b...)
		for ; fed+ts.PacketSize <= len(out); fed += ts.PacketSize {
			if out[fed] == 0x47 {
				an.Feed(out[fed : fed+ts.PacketSize])
			}
		}
		if an.Current() != nil && !time.Now().Before(enough) && q.empty() || len(out) > tapKeepsMax {
			return out
		}
	}
}

// fromPicture leaves out what comes before the first picture that can be seen, but for the tables: an encoder that got
// it would begin with the sound, and the last picture of the other source would stay until then. A stream where none
// is found is left as it is.
func fromPicture(head []byte) []byte {
	an := ts.NewAnalyzer(0)
	var out []byte
	for i := 0; i+ts.PacketSize <= len(head); i += ts.PacketSize {
		p := head[i : i+ts.PacketSize]
		an.Feed(p)
		prog, pid := an.Current(), ts.PID(p)
		if pid == ts.PIDPAT || prog != nil && pid == prog.PMTPID {
			out = append(out, p...)
			continue
		}
		if prog == nil {
			continue
		}
		for _, s := range prog.Streams {
			if s.Kind == ts.KindVideo && s.PID == pid && ts.StartsKeyframe(p, s.Type) {
				return append(out, head[i:]...)
			}
		}
	}
	return head
}

// soundLooks is how many more seconds a stream is looked at when its picture is known and its sound is not heard yet.
const soundLooks = 3

// identify says what a stream carries. had is how much of it was already waiting. One with few keyframes needs a
// longer look, and so does one whose sound comes a moment after its picture: taken as mute, it would go out in silence.
func identify(ctx context.Context, ffmpeg string, q *queue, had time.Duration) ([]byte, Media, error) {
	var all []byte
	an := ts.NewAnalyzer(0)
	for _, least := range []time.Duration{max(0, 2500*time.Millisecond-had), 3 * time.Second, 6 * time.Second} {
		all = append(all, sample(ctx, q, an, least)...)
		if ctx.Err() != nil {
			return nil, Media{}, ctx.Err()
		}
		if len(all) == 0 {
			return nil, Media{}, fault{code: codeSignal}
		}
		m, err := probeMedia(ctx, ffmpeg, all)
		if ctx.Err() != nil {
			return nil, m, ctx.Err()
		}
		if err != nil {
			return nil, m, fault{code: codeFFmpeg, detail: err.Error()}
		}
		if m.Video == nil || m.Video.Width == 0 {
			continue
		}
		for n := 0; n < soundLooks && !m.heard(); n++ {
			more := sample(ctx, q, an, time.Second)
			if ctx.Err() != nil {
				return nil, m, ctx.Err()
			}
			if len(more) == 0 {
				break // it brings nothing now: what it is, is known
			}
			all = append(all, more...)
			if again, err := probeMedia(ctx, ffmpeg, all); err == nil && again.Video != nil && again.Video.Width > 0 {
				m = again
			}
		}
		return all, m, ctx.Err()
	}
	return nil, Media{}, fault{code: codeNoVideo}
}

// heard says whether every sound track that is announced has been heard. A stream without any has nothing to wait for.
func (m Media) heard() bool {
	for _, a := range m.Audio {
		if a.Rate == 0 {
			return false
		}
	}
	return true
}
