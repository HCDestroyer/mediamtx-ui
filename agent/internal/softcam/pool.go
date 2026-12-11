package softcam

import (
	"context"
	"crypto/sha1"
	"errors"
	"log/slog"
	"sync"
	"time"
)

// Pool tries several servers in order, remembers recent answers and shares one request between callers that ask for
// the same ECM at once (the same channel in two services costs one ECM).
type Pool struct {
	log     *slog.Logger
	timeout time.Duration
	ttl     time.Duration

	mu       sync.Mutex
	clients  []*Client
	cache    map[[20]byte]cached
	inflight map[[20]byte]*flight
	cancel   context.CancelFunc
}

type cached struct {
	cw  CW
	at  time.Time
	err error
}

type flight struct {
	done chan struct{}
	cw   CW
	err  error
}

// NewPool starts a connection to every server. Call Close to stop them.
func NewPool(servers []Server, log *slog.Logger) *Pool {
	if log == nil {
		log = slog.Default()
	}
	p := &Pool{log: log, timeout: 2500 * time.Millisecond, ttl: 25 * time.Second, cache: map[[20]byte]cached{}, inflight: map[[20]byte]*flight{}}
	ctx, cancel := context.WithCancel(context.Background())
	p.cancel = cancel
	for _, s := range servers {
		c := NewClient(s, log)
		p.clients = append(p.clients, c)
		go c.Run(ctx)
	}
	return p
}

// Close disconnects from every server.
func (p *Pool) Close() {
	if p != nil && p.cancel != nil {
		p.cancel()
	}
}

// Status lists the servers.
func (p *Pool) Status() []Status {
	if p == nil {
		return nil
	}
	out := make([]Status, 0, len(p.clients))
	for _, c := range p.clients {
		out = append(out, c.Status())
	}
	return out
}

// Online reports whether at least one server is connected.
func (p *Pool) Online() bool {
	if p == nil {
		return false
	}
	for _, c := range p.clients {
		if c.Online() {
			return true
		}
	}
	return false
}

// Supports tells whether any server could answer for this CAID.
func (p *Pool) Supports(caid uint16) bool {
	if p == nil {
		return false
	}
	for _, c := range p.clients {
		if c.Supports(caid) {
			return true
		}
	}
	return false
}

func keyOf(r Request) [20]byte {
	h := sha1.New()
	h.Write([]byte{byte(r.SID >> 8), byte(r.SID), byte(r.CAID >> 8), byte(r.CAID)})
	h.Write(r.Section)
	var k [20]byte
	copy(k[:], h.Sum(nil))
	return k
}

// Request returns the control words for an ECM, from a recent answer, from an identical request already in flight, or
// from the first server that answers.
func (p *Pool) Request(ctx context.Context, r Request) (CW, error) {
	if p == nil || len(p.clients) == 0 {
		return CW{}, ErrNoServers
	}
	key := keyOf(r)
	p.mu.Lock()
	if c, ok := p.cache[key]; ok && time.Since(c.at) < p.ttl {
		p.mu.Unlock()
		return c.cw, c.err
	}
	if f, ok := p.inflight[key]; ok {
		p.mu.Unlock()
		select {
		case <-f.done:
			return f.cw, f.err
		case <-ctx.Done():
			return CW{}, ErrTimeout
		}
	}
	f := &flight{done: make(chan struct{})}
	p.inflight[key] = f
	p.mu.Unlock()

	f.cw, f.err = p.ask(ctx, r)

	p.mu.Lock()
	delete(p.inflight, key)
	if f.err == nil {
		p.cache[key] = cached{cw: f.cw, at: time.Now()}
		if len(p.cache) > 512 {
			for k, v := range p.cache {
				if time.Since(v.at) > p.ttl {
					delete(p.cache, k)
				}
			}
		}
	}
	p.mu.Unlock()
	close(f.done)
	return f.cw, f.err
}

func (p *Pool) ask(ctx context.Context, r Request) (CW, error) {
	last := ErrNoServers
	for _, c := range p.clients {
		if !c.Online() || !c.Supports(r.CAID) {
			continue
		}
		cctx, cancel := context.WithTimeout(ctx, p.timeout)
		cw, err := c.Request(cctx, r)
		cancel()
		if err == nil {
			return cw, nil
		}
		last = err
		if ctx.Err() != nil {
			break
		}
	}
	if errors.Is(last, ErrNoServers) && p.Online() {
		return CW{}, ErrNoKey
	}
	return CW{}, last
}
