package restream

import (
	"context"
	"errors"
	"io"
	"os/exec"
	"regexp"
	"sync"
	"time"

	"nodo/agent/internal/media"
	"nodo/agent/internal/ts"
)

// rendition prepares the video in one quality, once for every destination that asks for it.
type rendition struct {
	q      Quality
	ffmpeg string
	epochs func(ctx context.Context, not *epoch) *epoch // waits for one that is not over, and is not the one given
	moved  func(rd *rendition)                          // its destinations must connect again
	fan    *fan

	cancel context.CancelFunc
	done   chan struct{}

	mu     sync.Mutex
	plan   *Plan // what goes out now
	main   *Plan // what goes out of the main source: the backup is made to look the same
	fault  fault
	slowAt time.Time
	noGPU  bool // the card could not: the processor does it
}

func (rd *rendition) start(ctx context.Context) {
	ctx, rd.cancel = context.WithCancel(ctx)
	go func() {
		defer close(rd.done)
		rd.run(ctx)
	}()
}

var encoderWaits = []time.Duration{time.Second, 2 * time.Second, 5 * time.Second, 10 * time.Second, 15 * time.Second}

var gpuRe = regexp.MustCompile(`(?i)nvenc|cuda|no capable devices|unknown encoder`)

func (rd *rendition) run(ctx context.Context) {
	fails := 0
	var not *epoch // the epoch that is over
	for {
		e := rd.epochs(ctx, not)
		if e == nil {
			return
		}
		rd.prepare(e)
		began := time.Now()
		err := rd.encode(ctx, e)
		if ctx.Err() != nil {
			return
		}
		select {
		case <-e.ended:
			not, fails = e, 0
			continue
		default:
		}
		f := fault{code: codeEncoder}
		if !errors.As(err, &f) && err != nil {
			f.detail = err.Error()
		}
		rd.mu.Lock()
		if rd.q.GPU && !rd.noGPU && gpuRe.MatchString(f.detail) {
			rd.noGPU = true
			rd.mu.Unlock()
			continue
		}
		rd.fault = f
		rd.mu.Unlock()
		if time.Since(began) > time.Minute {
			fails = 0
		}
		if !sleep(ctx, encoderWaits[min(fails, len(encoderWaits)-1)]) {
			return
		}
		fails++
	}
}

// prepare decides how an epoch goes out. A converted video keeps its size and rhythm whatever the source, so the
// platforms notice nothing; one that is copied changes with it, and then they must connect again.
func (rd *rendition) prepare(e *epoch) {
	rd.mu.Lock()
	q := rd.q
	if rd.noGPU {
		q.GPU = false
	}
	p := makePlan(e.media, q)
	switch {
	case e.from == fromMain:
		if rd.main != nil && !rd.main.Copy && !p.Copy {
			p.follow(*rd.main)
		}
		main := p
		rd.main = &main
	case rd.main != nil && !rd.main.Copy:
		q.Mode = ModeEncode
		p = makePlan(e.media, q)
		p.follow(*rd.main)
	}
	reconnect := rd.plan != nil && !rd.plan.alike(p)
	rd.plan = &p
	rd.mu.Unlock()
	rd.fan.reset()
	if reconnect {
		rd.moved(rd)
	}
}

// How long an encoder that is being fed may give nothing.
const encoderQuiet = 25 * time.Second

// encode runs the encoder until the epoch ends or it fails.
func (rd *rendition) encode(parent context.Context, e *epoch) error {
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	rd.mu.Lock()
	plan := *rd.plan
	if rd.noGPU {
		plan.gpu = false
	}
	rd.mu.Unlock()
	cmd := exec.CommandContext(ctx, rd.ffmpeg, plan.args(rd.fan.next())...)
	stderr := &tail{max: 8 << 10}
	cmd.Stderr = stderr
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return fault{code: codeFFmpeg, detail: err.Error()}
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return fault{code: codeFFmpeg, detail: err.Error()}
	}
	if err := cmd.Start(); err != nil {
		return fault{code: codeFFmpeg, detail: err.Error()}
	}
	q := e.join(func() {
		rd.mu.Lock()
		rd.slowAt = time.Now()
		rd.mu.Unlock()
	})
	defer e.leave(q)
	var fed sync.Mutex
	fedAt := time.Now()
	go func() {
		defer stdin.Close()
		for {
			b, ok := q.pop(ctx)
			if !ok {
				return
			}
			if _, err := stdin.Write(b); err != nil {
				return
			}
			fed.Lock()
			fedAt = time.Now()
			fed.Unlock()
		}
	}()
	exited := make(chan struct{})
	go func() {
		defer close(exited)
		var whole media.Aligner // an encoder that is cut must not leave half a packet
		var clocks ts.Clocks
		var made pictures
		out := func(b []byte) { rd.fan.write(b, time.Now()) }
		buf := make([]byte, 64<<10)
		for {
			n, err := stdout.Read(buf)
			if n > 0 {
				whole.Write(buf[:n], func(b []byte) { made.write(clocks.Add(b), out) })
			}
			if err != nil {
				break
			}
		}
		_, _ = io.Copy(io.Discard, stdout)
		if cmd.Wait() == nil {
			made.flush(out)
		}
	}()
	defer func() {
		cancel()
		<-exited
	}()
	began := time.Now()
	tick := time.NewTicker(500 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-e.ended: // what is waiting is let out, but the next epoch is more important
			select {
			case <-exited:
			case <-time.After(1500 * time.Millisecond):
			}
			return nil
		case <-exited:
			select {
			case <-e.ended:
				return nil
			default:
			}
			return fault{code: codeEncoder, detail: lastLine(stderr.String())}
		case now := <-tick.C:
			last := rd.fan.lastAt()
			fed.Lock()
			hungry := now.Sub(fedAt) > 5*time.Second && q.empty()
			fed.Unlock()
			if !last.IsZero() && now.Sub(last) < 3*time.Second {
				rd.mu.Lock()
				rd.fault = fault{}
				rd.mu.Unlock()
			}
			if !hungry && now.Sub(began) > encoderQuiet && now.Sub(last) > encoderQuiet {
				return fault{code: codeEncoder, detail: lastLine(stderr.String())}
			}
		}
	}
}

// live says whether video is going out in this quality.
func (rd *rendition) live() bool { return time.Since(rd.fan.lastAt()) < 5*time.Second }
