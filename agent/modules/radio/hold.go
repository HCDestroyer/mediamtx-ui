package radio

import (
	"context"
	"fmt"
	"time"
)

// holdChunk is the play time of the waiting audio written at once.
const holdChunk = 100 * time.Millisecond

// track is a waiting audio file cut into frames.
type track struct {
	b     batch
	total time.Duration
}

// parseTrack cuts an uploaded file into frames; it must be MP3, AAC (ADTS) or Ogg with at least a second of audio.
func parseTrack(data []byte) (*track, error) {
	fr := newFramer("")
	t := &track{}
	fr.push(data, t.b.add)
	t.b.format = fr.format
	switch fr.format {
	case FormatMP3, FormatAAC, FormatOgg:
	default:
		return nil, fmt.Errorf("%w: the waiting audio must be MP3, AAC (ADTS) or Ogg (Opus, Vorbis)", ErrInvalid)
	}
	for _, f := range t.b.frames {
		t.total += f.dur
	}
	if t.total < time.Second {
		return nil, fmt.Errorf("%w: the waiting audio is shorter than a second", ErrInvalid)
	}
	return t, nil
}

// runHold plays the waiting audio in a loop, at its own pace, whenever no input is on the air. It resumes where it
// stopped, like a radio that kept playing.
func runHold(ctx context.Context, mt *mount, tr *track) {
	f := &feeder{name: "hold", hold: true, priority: holdPriority, since: time.Now()}
	if !mt.addFeeder(f) {
		return
	}
	defer mt.removeFeeder(f)
	var (
		sub  batch
		next time.Time
		i    int
	)
	sub.format = tr.b.format
	for {
		mt.mu.RLock()
		onAir, changed, closed := mt.active == f, mt.changed, mt.closed
		mt.mu.RUnlock()
		if closed {
			return
		}
		if !onAir {
			select {
			case <-ctx.Done():
				return
			case <-changed:
			}
			next = time.Time{}
			continue
		}
		if next.IsZero() {
			next = time.Now()
		}
		sub.reset()
		var d time.Duration
		for n := 0; d < holdChunk && n < len(tr.b.frames); n++ {
			fr := tr.b.frames[i]
			sub.frames = append(sub.frames, frameRec{off: len(sub.buf), n: fr.n, dur: fr.dur, sync: fr.sync,
				header: fr.header, bos: fr.bos, rate: fr.rate, kbps: fr.kbps})
			sub.buf = append(sub.buf, tr.b.buf[fr.off:fr.off+fr.n]...)
			d += fr.dur
			i = (i + 1) % len(tr.b.frames)
		}
		mt.writeBatch(f, &sub)
		next = next.Add(d)
		wait := time.Until(next)
		if wait < -time.Second {
			next = time.Now() // the host was asleep or overloaded: do not rush to catch up
			continue
		}
		if wait <= 0 {
			continue
		}
		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-changed:
			timer.Stop()
		case <-timer.C:
		}
	}
}
