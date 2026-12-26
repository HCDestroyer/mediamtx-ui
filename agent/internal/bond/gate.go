package bond

import (
	"sync"
	"time"
)

// Gate says how many streams may come in by several links at once. It never takes a stream out: one that is over the
// limit works with a single link, and one that already uses several keeps them until it ends. A nil gate lets all in.
type Gate struct {
	// Limit is how many streams may use several links at the same time; less than 0 is no limit.
	Limit func() int

	mu      sync.Mutex
	held    map[*group]bool
	refused time.Time
}

// take lets a stream use more than one link.
func (g *Gate) take(x *group) bool {
	if g == nil {
		return true
	}
	limit := g.Limit()
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.held[x] {
		return true
	}
	if limit >= 0 && len(g.held) >= limit {
		g.refused = time.Now()
		return false
	}
	if g.held == nil {
		g.held = map[*group]bool{}
	}
	g.held[x] = true
	return true
}

func (g *Gate) leave(x *group) {
	if g == nil {
		return
	}
	g.mu.Lock()
	delete(g.held, x)
	g.mu.Unlock()
}

// Use is how many streams use several links now, and when one was last kept to a single link.
func (g *Gate) Use() (streams int, refused time.Time) {
	g.mu.Lock()
	defer g.mu.Unlock()
	return len(g.held), g.refused
}
