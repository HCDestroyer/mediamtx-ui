package srt

import (
	"runtime"
	"sync"
	"sync/atomic"
	"time"
)

// Nodo: the 10 ms tick of every connection (periodic ACK/NAK, delivery of ripe packets, sending) runs on a few
// shared goroutines instead of one goroutine and one timer per connection. With hundreds of connections the per
// connection tickers kept the Go scheduler busy waking and parking goroutines (about a third of the CPU of a
// production headend). A shard goroutine ticks its connections one after the other and stops when it has none.
const hubTick = 10 * time.Millisecond

type tickShard struct {
	idx     int
	n       int
	mu      sync.Mutex
	conns   []*srtConn
	scratch []*srtConn
	running bool
}

type tickHub struct {
	shards []*tickShard
	next   atomic.Uint32
}

var hub = newTickHub(runtime.GOMAXPROCS(0))

func newTickHub(n int) *tickHub {
	n = max(1, min(n, 32))
	h := &tickHub{shards: make([]*tickShard, n)}
	for i := range h.shards {
		h.shards[i] = &tickShard{idx: i, n: n}
	}
	return h
}

// add starts ticking c every hubTick. It is ticked until remove, or until its context is done.
func (h *tickHub) add(c *srtConn) {
	s := h.shards[int(h.next.Add(1))%len(h.shards)]
	s.mu.Lock()
	defer s.mu.Unlock()
	c.tickShard = s
	s.conns = append(s.conns, c)
	if !s.running {
		s.running = true
		go s.run()
	}
}

func (h *tickHub) remove(c *srtConn) {
	s := c.tickShard
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.drop(c)
}

func (s *tickShard) drop(c *srtConn) {
	for i, x := range s.conns {
		if x == c {
			last := len(s.conns) - 1
			s.conns[i] = s.conns[last]
			s.conns[last] = nil
			s.conns = s.conns[:last]
			return
		}
	}
}

func (s *tickShard) run() {
	// Shards tick at different phases so that the connections do not all send their 10 ms of packets at once.
	time.Sleep(hubTick * time.Duration(s.idx) / time.Duration(s.n))
	t := time.NewTicker(hubTick)
	defer t.Stop()
	for now := range t.C {
		s.mu.Lock()
		if len(s.conns) == 0 {
			s.running = false
			s.mu.Unlock()
			return
		}
		s.scratch = append(s.scratch[:0], s.conns...)
		s.mu.Unlock()

		for i, c := range s.scratch {
			if c.ctx.Err() != nil {
				s.mu.Lock()
				s.drop(c)
				s.mu.Unlock()
			} else {
				c.tickOnce(now)
			}
			s.scratch[i] = nil
		}
	}
}
