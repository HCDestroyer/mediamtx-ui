package restream

import (
	"sync"
	"time"
)

// What a broadcast is playing.
const (
	fromMain  = "main"
	fromSpare = "spare" // the backup channel
	fromClip  = "clip"  // the waiting screen
)

const (
	// epochHead is how long an epoch keeps its start, for the encoders that come to it a moment later.
	epochHead = 6 * time.Second
	// encodeQueue is what may wait for one encoder.
	encodeQueue = 40 << 20
)

// epoch is a stretch of one source with the same streams in it: every encoder starts again when another begins.
type epoch struct {
	from  string
	media Media
	ended chan struct{}

	mu    sync.Mutex
	began time.Time
	head  [][]byte
	subs  map[*queue]func()
	over  bool
}

func newEpoch(from string, m Media, head []byte) *epoch {
	return &epoch{from: from, media: m, ended: make(chan struct{}), began: time.Now(), head: [][]byte{head}, subs: map[*queue]func(){}}
}

// join gives an encoder the stream; slow is called when it cannot keep up.
func (e *epoch) join(slow func()) *queue {
	q := newQueue(encodeQueue)
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, b := range e.head {
		q.push(b)
	}
	if e.over {
		q.close()
	}
	e.subs[q] = slow
	return q
}

func (e *epoch) leave(q *queue) {
	e.mu.Lock()
	delete(e.subs, q)
	e.mu.Unlock()
}

func (e *epoch) write(b []byte) {
	e.mu.Lock()
	if e.head != nil {
		if time.Since(e.began) < epochHead {
			e.head = append(e.head, b)
		} else {
			e.head = nil
		}
	}
	var slow []func()
	for q, f := range e.subs {
		if !q.push(b) {
			slow = append(slow, f)
		}
	}
	e.mu.Unlock()
	for _, f := range slow {
		f()
	}
}

func (e *epoch) end() {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.over {
		return
	}
	e.over = true
	for q := range e.subs {
		q.close()
	}
	close(e.ended)
}
