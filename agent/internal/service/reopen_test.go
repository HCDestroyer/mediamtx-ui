package service

import (
	"context"
	"testing"
	"time"
)

// calls is an input that lasts what each entry says and tells when it is opened.
type calls struct {
	last   []time.Duration
	opened chan time.Time
}

func (c *calls) Run(ctx context.Context, _ func([]byte)) error {
	c.opened <- time.Now()
	lasts := time.Hour
	if len(c.last) > 0 {
		lasts, c.last = c.last[0], c.last[1:]
	}
	select {
	case <-ctx.Done():
	case <-time.After(lasts):
	}
	return nil
}

// A sender that connects again finds the port of its reception open; an input that never works is not tried in a loop.
func TestAnInputThatWorkedOpensAgainAtOnce(t *testing.T) {
	t.Parallel()
	c := &calls{last: []time.Duration{2*restartBackoff + 100*time.Millisecond, 0}, opened: make(chan time.Time, 9)}
	ctx, cancel := context.WithCancel(t.Context())
	r := &Runtime{errs: make(chan inputErr, 16), chunks: make(chan chunk, 1)}
	over := make(chan struct{})
	go func() { defer close(over); r.readInput(ctx, &inputRun{source: c}) }()
	first, second, third := <-c.opened, <-c.opened, <-c.opened
	if gap := second.Sub(first) - 2*restartBackoff; gap > time.Second {
		t.Errorf("one that worked took %v to open again", gap)
	}
	if gap := third.Sub(second); gap < restartBackoff {
		t.Errorf("one that fails at once was tried again after %v", gap)
	}
	cancel()
	<-over
}
