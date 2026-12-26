package service

import (
	"context"
	"fmt"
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
		limit := time.NewTimer(leaveWait)
		defer limit.Stop()
		for _, gone := range after {
			select {
			case <-gone:
				continue
			case <-ctx.Done():
				return
			case <-limit.C:
			}
			break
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

// UpdateOutputs changes where the service sends, while it runs. What stays the same goes on without noticing, and so do
// the inputs and the viewers.
func (r *Runtime) UpdateOutputs(outs []Output) error {
	return r.command(command{kind: "outputs", outputs: outs})
}

// setOutputs runs in the loop, the owner of the list. If one of the new ones is not valid nothing changes.
func (r *Runtime) setOutputs(outs []Output) error {
	have := append([]*outputRun(nil), r.outputs...)
	next := make([]*outputRun, len(outs))
	var fresh []*outputRun
	for i, o := range outs {
		for j, x := range have {
			if x != nil && x.cfg == o {
				next[i], have[j] = x, nil
				break
			}
		}
		if next[i] == nil {
			x, err := newOutputRun(o, r.media)
			if err != nil {
				return fmt.Errorf("output %d: %w", i+1, err)
			}
			next[i] = x
			fresh = append(fresh, x)
		}
	}
	var leaving []<-chan struct{}
	for _, gone := range r.leaving { // of a change just before this one
		select {
		case <-gone:
		default:
			leaving = append(leaving, gone)
		}
	}
	left := 0
	for _, x := range have {
		if x != nil {
			x.stop()
			leaving = append(leaving, x.done)
			left++
		}
	}
	r.outputs, r.leaving = next, leaving
	for _, x := range fresh {
		r.startOutput(x, leaving)
	}
	saved := append([]Output{}, outs...)
	r.saved.Store(&saved)
	if left+len(fresh) > 0 {
		r.note("info", fmt.Sprintf("Salidas cambiadas sin cortar el canal: %d siguen, %d nuevas, %d quitadas", len(outs)-len(fresh), len(fresh), left))
	}
	return nil
}
