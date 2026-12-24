// Package engine is the booth's encoder: it takes the sound from one input, measures it, and sends it to each
// output through its own FFmpeg (a separate LGPL program) over Icecast or SRT, reconnecting on its own. The Windows
// app and the cloud booth drive it the same way.
package engine

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"sync"
	"time"

	"nodo/radioenc/capture"
	"nodo/radioenc/process"
)

const (
	retryMin = time.Second
	retryMax = 30 * time.Second
	// stableAfter is how long an output must stay on the air for its next retry to start from retryMin again.
	stableAfter = 30 * time.Second
	// inputRetry is how often a missing input is tried again.
	inputRetry = 2 * time.Second
)

// Station describes the station to the servers (Icecast's ice-* headers).
type Station struct {
	Name        string `json:"name,omitempty"`
	Genre       string `json:"genre,omitempty"`
	Description string `json:"description,omitempty"`
	URL         string `json:"url,omitempty"`
	Public      bool   `json:"public,omitempty"`
}

// Config is what the booth sends and where.
type Config struct {
	Input   string   `json:"input"` // a capture id: a device, "default", "loopback" or "tone"
	Station Station  `json:"station"`
	Outputs []Output `json:"outputs"`
	// Process is what is done to the sound on its way to the air.
	Process process.Settings `json:"process,omitzero"`
}

// Check validates a configuration and fills the defaults.
func (c *Config) Check() error {
	if c.Input == "" {
		c.Input = capture.DefaultInput
	}
	if err := c.Process.Check(); err != nil {
		return err
	}
	seen := map[string]bool{}
	for i := range c.Outputs {
		o := &c.Outputs[i]
		if o.ID == "" {
			o.ID = fmt.Sprintf("out%d", i+1)
		}
		if seen[o.ID] {
			return fmt.Errorf("two outputs are called %s", o.ID)
		}
		seen[o.ID] = true
		if err := o.check(); err != nil {
			return err
		}
	}
	return nil
}

// Output states.
const (
	StateOff        = "off"        // disabled, or the booth is not on the air
	StateConnecting = "connecting" // connecting to the server
	StateOnAir      = "on air"
	StateRetrying   = "retrying" // it failed: Error says why, Retry when it tries again
)

// OutputStatus is how an output is doing.
type OutputStatus struct {
	ID     string    `json:"id"`
	Name   string    `json:"name,omitempty"`
	Target string    `json:"target"` // the address without its password
	Codec  string    `json:"codec"`
	Kbps   int       `json:"kbps"`
	State  string    `json:"state"`
	Error  string    `json:"error,omitempty"`
	Since  time.Time `json:"since,omitzero"`
	Retry  time.Time `json:"retry,omitzero"`
	Bytes  int64     `json:"bytes"`
	Drops  int       `json:"drops"` // PCM blocks lost because the encoder fell behind
	// Reconnects counts the times it fell off the air and had to connect again.
	Reconnects int        `json:"reconnects"`
	Link       *LinkStats `json:"link,omitempty"` // SRT only, while on the air
}

// InputStatus is how the input is doing, with its levels since the last Status.
type InputStatus struct {
	ID       string          `json:"id"`
	Name     string          `json:"name"`
	Format   capture.Format  `json:"format"`
	Levels   []capture.Level `json:"levels"`
	Clip     bool            `json:"clip"`
	Error    string          `json:"error,omitempty"`
	Running  bool            `json:"running"`
	Captured time.Duration   `json:"captured"`
}

// AirStatus is the sound the outputs get, after the processing: its levels since the last Status.
type AirStatus struct {
	process.Status
	Levels []capture.Level `json:"levels"`
}

// Status is the whole booth.
type Status struct {
	OnAir   bool           `json:"onAir"`
	Title   string         `json:"title"`
	Input   InputStatus    `json:"input"`
	Air     AirStatus      `json:"air"`
	Outputs []OutputStatus `json:"outputs"`
}

// Engine runs a booth.
type Engine struct {
	cfg     Config
	ffmpeg  string
	version string
	open    func(string) (capture.Source, error)
	meter   capture.Meter
	air     capture.Meter // what the outputs get
	proc    *process.Processor
	tap     func([]float32, capture.Format) // also gets it (the monitor)

	mu        sync.Mutex
	onAir     bool
	airCh     chan struct{} // closed and remade when onAir changes
	inCh      chan struct{} // closed and remade when the input opens or fails
	title     string
	input     InputStatus
	outputs   []*output
	ctx       context.Context // the engine's, while it runs
	cancel    context.CancelFunc
	wg        sync.WaitGroup
	src       capture.Source // the open input
	reopening bool           // the input is being closed to open another
}

// output is a running output.
type output struct {
	cfg    Output
	target target
	st     OutputStatus
	enc    *encoder // the running encoder, which gets the PCM
	link   link     // the connection while on the air
	stop   context.CancelFunc
	done   chan struct{} // closed when its loop ends
}

func newOutput(o Output) *output {
	t, _ := parseTarget(o.URL)
	return &output{cfg: o, target: t, st: OutputStatus{ID: o.ID, Name: o.Name, Target: o.Redacted(), Codec: o.Codec,
		Kbps: o.Kbps, State: StateOff}}
}

// New makes an engine; ffmpeg is the FFmpeg program to encode with.
func New(cfg Config, ffmpeg, version string) (*Engine, error) {
	if err := cfg.Check(); err != nil {
		return nil, err
	}
	if ffmpeg == "" {
		ffmpeg = "ffmpeg"
	}
	if _, err := exec.LookPath(ffmpeg); err != nil {
		return nil, fmt.Errorf("FFmpeg is missing: %w", err)
	}
	e := &Engine{cfg: cfg, ffmpeg: ffmpeg, version: version, open: capture.Open, airCh: make(chan struct{}),
		inCh: make(chan struct{}), proc: process.New(cfg.Process)}
	for _, o := range cfg.Outputs {
		e.outputs = append(e.outputs, newOutput(o))
	}
	return e, nil
}

// SetOpen changes how the engine opens its input, before Start: the booth adds its automation ("auto").
func (e *Engine) SetOpen(open func(string) (capture.Source, error)) { e.open = open }

// SetTap gives f every block of the air, before Start. f must not keep or change it, nor wait.
func (e *Engine) SetTap(f func([]float32, capture.Format)) { e.tap = f }

// Start opens the input and starts the outputs; they connect while the booth is on the air.
func (e *Engine) Start(ctx context.Context) {
	ctx, e.cancel = context.WithCancel(ctx)
	e.mu.Lock()
	e.ctx = ctx
	e.input = InputStatus{ID: e.cfg.Input}
	outs := e.outputs
	e.mu.Unlock()
	e.wg.Add(1)
	go e.runInput(ctx)
	for _, o := range outs {
		e.startOutput(o)
	}
}

// startOutput runs an output's loop under its own context, so it can be stopped alone.
func (e *Engine) startOutput(o *output) {
	e.mu.Lock()
	base := e.ctx
	e.mu.Unlock()
	if o.cfg.Disabled || base == nil {
		return
	}
	ctx, stop := context.WithCancel(base)
	o.stop, o.done = stop, make(chan struct{})
	e.wg.Add(1)
	go func() {
		defer close(o.done)
		e.runOutput(ctx, o)
	}()
}

// Stop ends everything and waits for it.
func (e *Engine) Stop() {
	if e.cancel != nil {
		e.cancel()
	}
	e.wg.Wait()
}

// SetOnAir puts the booth on the air (the outputs connect) or takes it off (they disconnect).
func (e *Engine) SetOnAir(on bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.onAir != on {
		e.onAir = on
		close(e.airCh)
		e.airCh = make(chan struct{})
	}
}

// SetTitle changes «now playing» on the outputs that are on the air, and on the ones that connect later.
func (e *Engine) SetTitle(ctx context.Context, title string) {
	e.mu.Lock()
	e.title = title
	var targets []target
	for _, o := range e.outputs {
		if t, ok := titleTarget(o.target); ok && o.st.State == StateOnAir {
			targets = append(targets, t)
		}
	}
	e.mu.Unlock()
	for _, t := range targets {
		go func() { _ = sendTitle(ctx, t, title) }()
	}
}

// Live says whether any output is on the air.
func (e *Engine) Live() bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, o := range e.outputs {
		if o.st.State == StateOnAir {
			return true
		}
	}
	return false
}

// Status says how the booth is doing; the levels are the ones since the last call.
func (e *Engine) Status() Status {
	levels, clip := e.meter.Take()
	air := AirStatus{Status: e.proc.Status()}
	air.Levels, _ = e.air.Take()
	e.mu.Lock()
	defer e.mu.Unlock()
	s := Status{OnAir: e.onAir, Title: e.title, Input: e.input, Air: air, Outputs: make([]OutputStatus, 0, len(e.outputs))}
	s.Input.Levels, s.Input.Clip = levels, clip
	for _, o := range e.outputs {
		st := o.st
		if o.enc != nil {
			st.Drops = o.enc.drops
		}
		if sl, ok := o.link.(statser); ok && st.State == StateOnAir {
			ls := sl.stats()
			st.Link = &ls
		}
		s.Outputs = append(s.Outputs, st)
	}
	return s
}

func (e *Engine) runInput(ctx context.Context) {
	defer e.wg.Done()
	for ctx.Err() == nil {
		e.mu.Lock()
		id := e.cfg.Input
		e.mu.Unlock()
		src, err := e.open(id)
		if err != nil {
			e.setInput(func(in *InputStatus) { in.Error, in.Running = err.Error(), false })
			sleep(ctx, inputRetry)
			continue
		}
		f := src.Format()
		e.mu.Lock()
		e.input = InputStatus{ID: id, Name: src.Name(), Format: f, Running: true}
		e.src = src
		e.mu.Unlock()
		e.inputChanged()
		stop := context.AfterFunc(ctx, func() { src.Close() })
		var frames int64
		for {
			b, err := src.Read()
			if err != nil {
				if ctx.Err() == nil && !errors.Is(err, capture.ErrClosed) {
					e.setInput(func(in *InputStatus) { in.Error, in.Running = err.Error(), false })
					e.inputChanged()
				}
				break
			}
			e.meter.Add(b, f.Channels)
			e.proc.Process(b, f.Rate, f.Channels)
			e.air.Add(b, f.Channels)
			if e.tap != nil {
				e.tap(b, f)
			}
			frames += int64(len(b) / f.Channels)
			e.mu.Lock()
			e.input.Captured = time.Duration(frames) * time.Second / time.Duration(f.Rate)
			for _, o := range e.outputs {
				if o.enc != nil {
					o.enc.give(b)
				}
			}
			e.mu.Unlock()
		}
		stop()
		src.Close()
		e.mu.Lock()
		e.src = nil
		again := e.reopening
		e.reopening = false
		e.mu.Unlock()
		if !again { // a failed input waits before trying again; one changed on purpose opens now
			sleep(ctx, inputRetry)
		}
	}
}

// inputChanged ends the outputs' sessions, whose encoders were started for the input as it was.
func (e *Engine) inputChanged() {
	e.mu.Lock()
	close(e.inCh)
	e.inCh = make(chan struct{})
	e.mu.Unlock()
}

func (e *Engine) setInput(f func(*InputStatus)) {
	e.mu.Lock()
	f(&e.input)
	e.mu.Unlock()
}

func (e *Engine) set(o *output, f func(*OutputStatus)) {
	e.mu.Lock()
	f(&o.st)
	e.mu.Unlock()
}

// waitOnAir waits until the booth is on the air.
func (e *Engine) waitOnAir(ctx context.Context) bool {
	for {
		e.mu.Lock()
		on, ch := e.onAir, e.airCh
		e.mu.Unlock()
		if on {
			return true
		}
		select {
		case <-ctx.Done():
			return false
		case <-ch:
		}
	}
}

// runOutput keeps one output on the air: connect, start its encoder, send until something fails, then wait a
// little longer each time and try again. Each connection gets a fresh encoder, so it starts with the stream's
// headers (Ogg needs them) and at the live edge.
func (e *Engine) runOutput(ctx context.Context, o *output) {
	defer e.wg.Done()
	retry := retryMin
	for ctx.Err() == nil {
		if !e.waitOnAir(ctx) {
			break
		}
		e.set(o, func(s *OutputStatus) { s.State, s.Retry = StateConnecting, time.Time{} })
		began := time.Now()
		err := e.session(ctx, o)
		if ctx.Err() != nil {
			break
		}
		if time.Since(began) > stableAfter {
			retry = retryMin
		}
		e.mu.Lock()
		on, inCh := e.onAir, e.inCh
		if errors.Is(err, errNoInput) && e.input.Running { // it came back meanwhile
			inCh = closedCh
		}
		e.mu.Unlock()
		if !on {
			e.set(o, func(s *OutputStatus) {
				*s = OutputStatus{ID: s.ID, Name: s.Name, Target: s.Target, Codec: s.Codec,
					Kbps: s.Kbps, State: StateOff, Bytes: s.Bytes, Reconnects: s.Reconnects}
			})
			continue
		}
		msg := "the connection ended"
		if err != nil {
			msg = err.Error()
		}
		e.set(o, func(s *OutputStatus) {
			if s.State == StateOnAir {
				s.Reconnects++
			}
			s.State, s.Error, s.Retry = StateRetrying, msg, time.Now().Add(retry)
		})
		t := time.NewTimer(retry)
		select {
		case <-ctx.Done():
		case <-t.C:
			retry = min(retry*2, retryMax)
		case <-inCh: // the input is back: so is the output
			retry = retryMin
		}
		t.Stop()
	}
	e.set(o, func(s *OutputStatus) { s.State = StateOff })
}

var (
	errNoInput = errors.New("the input is not working")
	closedCh   = func() chan struct{} { c := make(chan struct{}); close(c); return c }()
)

// session is one connection of an output, until it fails or the booth goes off the air.
func (e *Engine) session(ctx context.Context, o *output) error {
	e.mu.Lock()
	f, running, airCh, inCh, station := e.input.Format, e.input.Running, e.airCh, e.inCh, e.cfg.Station
	e.mu.Unlock()
	if !running {
		return errNoInput
	}
	c := codecs[o.cfg.Codec]
	muxer := c.muxer
	if o.target.kind == "srt" {
		muxer = "mpegts"
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	l, err := connect(ctx, o.target, c.ctype, o.cfg, station, e.version)
	if err != nil {
		return err
	}
	defer l.Close()
	enc, err := startEncoder(ctx, e.ffmpeg, encoderArgs(f, o.cfg, muxer))
	if err != nil {
		return err
	}
	e.mu.Lock()
	o.enc, o.link = enc, l
	o.st.State, o.st.Error, o.st.Since = StateOnAir, "", time.Now()
	title := e.title
	e.mu.Unlock()
	if t, ok := titleTarget(o.target); ok && title != "" {
		go sendTitleSoon(ctx, t, title)
	}
	// Off the air, or the input reopened or failed: end this session.
	go func() {
		select {
		case <-ctx.Done():
		case <-airCh:
			cancel()
		case <-inCh:
			cancel()
		}
	}()
	err = e.pump(ctx, o, enc.out, l)
	e.mu.Lock()
	o.enc, o.link = nil, nil
	e.mu.Unlock()
	last := enc.stop()
	if ctx.Err() != nil {
		return nil
	}
	if err == nil || errors.Is(err, io.EOF) {
		if last != "" {
			return fmt.Errorf("FFmpeg: %s", last)
		}
		return errors.New("the encoder stopped")
	}
	return err
}

// pump copies the encoder's stream to the server.
func (e *Engine) pump(ctx context.Context, o *output, r io.Reader, w io.Writer) error {
	buf := make([]byte, 16<<10)
	for {
		n, err := r.Read(buf)
		if n > 0 {
			if _, werr := w.Write(buf[:n]); werr != nil {
				if ctx.Err() != nil {
					return nil
				}
				return werr
			}
			e.mu.Lock()
			o.st.Bytes += int64(n)
			e.mu.Unlock()
		}
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return err
		}
	}
}

func sleep(ctx context.Context, d time.Duration) {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
	case <-t.C:
	}
}
