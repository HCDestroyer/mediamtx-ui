package service

import (
	"context"
	"fmt"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"nodo/agent/internal/addr"
	"nodo/agent/internal/media"
)

// leaveWait is how long a new output waits for the ones that leave to give back their port or connection. Past it, it
// begins anyway and tries again as any output that fails.
const leaveWait = 10 * time.Second

type outputRun struct {
	cfg     Output
	sink    media.Output
	queue   chan []byte
	stop    context.CancelFunc
	done    chan struct{} // closed when it has let go of everything
	begun   atomic.Bool   // until then nothing is queued: it would begin with old data
	mu      sync.Mutex    // guards up and lastErr, written by the output goroutine
	up      bool
	lastErr string
	dropped uint64
}

func newOutputRun(out Output, cfg media.Config) (*outputRun, error) {
	a, err := addr.Parse(out.URL)
	if err != nil {
		return nil, err
	}
	sink, err := media.NewOutput(a, cfg)
	if err != nil {
		return nil, err
	}
	return &outputRun{cfg: out, sink: sink, queue: make(chan []byte, outputQueue), done: make(chan struct{})}, nil
}

// startOutput sets an output going once the ones in after are gone.
func (r *Runtime) startOutput(out *outputRun, after []<-chan struct{}) {
	ctx, cancel := context.WithCancel(r.ctx)
	out.stop = cancel
	if len(after) == 0 {
		out.begun.Store(true)
	}
	go func() {
		defer close(out.done)
		defer cancel()
		defer r.guard("output")
		if !waitGone(ctx, after) {
			return
		}
		out.begun.Store(true)
		out.write(ctx)
	}()
}

func (out *outputRun) write(ctx context.Context) {
	for ctx.Err() == nil {
		out.mu.Lock()
		out.up, out.lastErr = true, ""
		out.mu.Unlock()
		err := out.sink.Run(ctx, out.queue)
		out.mu.Lock()
		out.up = false
		if err != nil {
			out.lastErr = redactURL(err.Error())
		}
		out.mu.Unlock()
		if ctx.Err() != nil {
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(restartBackoff):
		}
	}
}

// planOutputs pairs the new list with what runs. It changes nothing.
func (r *Runtime) planOutputs(outs []Output) ([]*outputRun, error) {
	have := slices.Clone(r.outputs)
	next := make([]*outputRun, len(outs))
	for i, o := range outs {
		if j := slices.IndexFunc(have, func(x *outputRun) bool { return x.cfg == o }); j >= 0 {
			next[i] = have[j]
			have = slices.Delete(have, j, j+1)
			continue
		}
		x, err := newOutputRun(o, r.media)
		if err != nil {
			return nil, fmt.Errorf("output %d: %w", i+1, err)
		}
		next[i] = x
	}
	return next, nil
}

// setOutputs puts the list planOutputs made in place. What stays the same goes on without noticing.
func (r *Runtime) setOutputs(next []*outputRun) {
	r.leaving = closing(r.leaving) // of a change just before this one
	left, fresh := 0, 0
	for _, x := range r.outputs {
		if !slices.Contains(next, x) {
			x.stop()
			r.leaving = append(r.leaving, x.done)
			left++
		}
	}
	r.outputs = next
	for _, x := range next {
		if x.stop == nil {
			r.startOutput(x, r.leaving)
			fresh++
		}
	}
	if left+fresh > 0 {
		r.note("info", fmt.Sprintf("Salidas cambiadas sin cortar el canal: %d siguen, %d nuevas, %d quitadas", len(next)-fresh, fresh, left))
	}
}
