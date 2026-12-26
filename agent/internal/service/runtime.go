package service

import (
	"context"
	"fmt"
	"log/slog"
	"runtime/debug"
	"sync"
	"sync/atomic"
	"time"

	"nodo/agent/internal/addr"
	"nodo/agent/internal/media"
	"nodo/agent/internal/slate"
	"nodo/agent/internal/stabilizer"
	"nodo/agent/internal/ts"
)

const (
	batchPackets   = 7
	flushEvery     = 5 * time.Millisecond
	loopTick       = 20 * time.Millisecond
	healthTick     = 250 * time.Millisecond
	drainTick      = 5 * time.Millisecond
	rateWindow     = time.Second
	chunkQueue     = 1024
	outputQueue    = 512
	restartBackoff = 2 * time.Second
	eventsKept     = 100
)

// chunkPool recycles the buffers that carry input chunks from the reader to the loop: one allocation per datagram
// otherwise, which with a hundred services is most of the garbage collector's work.
var chunkPool = sync.Pool{New: func() any { b := make([]byte, 0, ts.PacketSize*64); return &b }}

func getChunk(data []byte) []byte {
	bp := chunkPool.Get().(*[]byte)
	return append((*bp)[:0], data...)
}

func putChunk(b []byte) {
	if cap(b) == ts.PacketSize*64 {
		b = b[:0]
		chunkPool.Put(&b)
	}
}

type chunk struct {
	idx  int
	data []byte
	at   time.Time
}

type inputErr struct {
	idx int
	err error
}

type command struct {
	kind    string // "switch", "release", "profile", "slate" or "outputs"
	index   int
	outputs []Output
	profile stabilizer.Profile
	slate   *slate.Spec
	reply   chan error
}

type inputRun struct {
	cfg     Input
	addr    addr.Address
	source  media.Input
	an      *ts.Analyzer
	timeout time.Duration
	up      bool
	upSince time.Time
	// cleanSince is when the quality check last cleared the input.
	cleanSince time.Time
	lastData   time.Time
	bytes      uint64
	rateMark   uint64
	kbps       float64
	lastErr    string
	desc       media.Descrambler
	// qual judges the stream when the service asked for quality failover; nil otherwise.
	qual *qualityMonitor
	// play is the continuity buffer; nil when the service has none.
	play *playout
	// liveFrom/liveTo bound the window of an event input (zero = unbounded); compat caches the map check per program.
	liveFrom, liveTo time.Time
	// downSince is when the input last stopped delivering data (zero while it is up).
	downSince time.Time
	compatFor *ts.Program
	compat    stabilizer.Compat
	// isSlate marks the hidden waiting-screen input (always the last one); it is not a source of the service.
	isSlate bool
	// Structure-change notices are rare for a healthy source. A source that flips between layouts many times a second
	// (two senders on one multicast group) would flood the history, so they are summed up.
	changeAt    time.Time
	changeCount int
}

// Runtime is a running service. All its processing happens in one goroutine (loop); everything
// else talks to it through channels, so the stabilizer needs no locks.
type Runtime struct {
	pinned bool // set by a manual switch: failback leaves the chosen input alone until it fails
	svc    Service
	log    *slog.Logger
	ctx    context.Context // of its goroutines
	cancel context.CancelFunc
	done   chan struct{}
	media  media.Config
	saved  atomic.Pointer[[]Output] // the outputs after a change while it runs; nil before

	inputs  []*inputRun
	outputs []*outputRun // owned by the loop once it runs
	stab    *stabilizer.Stabilizer
	hub     *Hub
	// crashed is set when an internal error stopped the service by itself (not Stop): the manager restarts it.
	crashed atomic.Bool

	chunks    chan chunk
	errs      chan inputErr
	cmds      chan command
	statusReq chan chan Status

	// owned by the loop
	leaving    []<-chan struct{} // outputs that were taken out and may still be closing
	active     int
	events     *ring
	notify     func(service, level, msg string)
	batch      []byte
	lastFlush  time.Time
	startedAt  time.Time
	outMark    uint64
	outKbps    float64
	cbrArrival bool // the constant rate plays the stream by arrival (see Stabilizer.CBRByArrival)
	cbrJumps   uint64
	rateAt     time.Time
	// auto assigns the constant bitrate when the profile asks for it.
	auto autoCBR
	// passPackets counts what a passthrough service forwarded (the stabilizer counts its own output otherwise).
	passPackets uint64
	// A passthrough service's waiting screen goes out on the program of the input that played before it.
	passTarget  *ts.Program
	slatePass   *slatePass
	passScratch [ts.PacketSize]byte

	// Waiting screen: slateIdx is the index of its hidden input (-1 when the service has none); slateSpec is what it
	// shows now (nil while off). slateDownSince is when no real input had data any more.
	slateIdx       int
	slateSpec      *slate.Spec
	slateDownSince time.Time
	slateSince     time.Time
	slateReason    string

	// eit reads what the active input says the service shows now and next; guide is the last of it, for any reader.
	eit     *ts.EITReader
	eitFrom *inputRun
	guide   atomic.Pointer[ts.NowNext]
	// sched reads the days ahead the same input sends (EIT schedule); schedule is its last list, for any reader.
	sched     *ts.ScheduleReader
	schedFrom *inputRun
	schedule  atomic.Pointer[[]ts.Event]
}

// Start launches a service. The context bounds its life; Stop also ends it.
func Start(parent context.Context, svc Service, cfg media.Config, log *slog.Logger) (*Runtime, error) {
	return StartWithSlate(parent, svc, cfg, log, nil)
}

// StartWithSlate is Start for a service that may show a waiting screen when all its inputs are down. A nil feed has
// none. A passthrough service shows it on the program of the input that played before it (see slatePass).
func StartWithSlate(parent context.Context, svc Service, cfg media.Config, log *slog.Logger, feed *SlateFeed) (*Runtime, error) {
	profile := svc.Profile
	if svc.Passthrough && profile.Validate() != nil {
		// The stabilizer is not used in passthrough; give it something valid so it can exist.
		profile = stabilizer.Profile{ServiceID: 1, PMTPID: 4096, Streams: []stabilizer.OutStream{{PID: 256, Selector: stabilizer.Selector{Kind: ts.KindVideo}}}}
	}
	stab, err := stabilizer.New(profile)
	if err != nil {
		return nil, err
	}
	r := &Runtime{
		svc: svc, log: log.With("service", svc.ID), stab: stab, hub: newHub(), done: make(chan struct{}),
		chunks: make(chan chunk, chunkQueue), errs: make(chan inputErr, 16),
		cmds: make(chan command), statusReq: make(chan chan Status),
		active: -1, events: newRing(eventsKept), notify: cfg.Notify, slateIdx: -1, media: cfg,
	}
	for _, in := range svc.Inputs {
		a, err := addr.Parse(in.URL)
		if err != nil {
			return nil, err
		}
		src, err := media.NewInput(a, cfg)
		if err != nil {
			return nil, err
		}
		pnr, _ := a.Int("pnr", 0)
		run := &inputRun{cfg: in, addr: a, source: src, an: ts.NewAnalyzer(uint16(pnr)), timeout: in.InputTimeout(a)}
		run.liveFrom, run.liveTo, _ = in.Live.window() // validated when the service was saved
		if svc.Descramble && cfg.Descramble != nil {
			run.desc = cfg.Descramble.NewDescrambler(uint16(pnr), svc.Cam)
		}
		if svc.QualityFailover {
			run.qual = &qualityMonitor{}
		}
		if svc.BufferMs > 0 {
			run.play = newPlayout(time.Duration(svc.BufferMs) * time.Millisecond)
		}
		r.inputs = append(r.inputs, run)
	}
	if feed != nil && feed.Store != nil {
		// The waiting screen is the last input: it only exists to be chosen by checkHealth when nothing else works.
		r.slateIdx = len(r.inputs)
		r.slateSpec = feed.Spec
		r.inputs = append(r.inputs, &inputRun{isSlate: true, source: newSlateSource(feed.Store, feed.Spec), an: ts.NewAnalyzer(0), timeout: slateFresh})
	}
	for _, out := range svc.Outputs {
		run, err := newOutputRun(out, cfg)
		if err != nil {
			return nil, err
		}
		r.outputs = append(r.outputs, run)
	}

	ctx, cancel := context.WithCancel(parent)
	r.ctx, r.cancel = ctx, cancel
	r.startedAt = time.Now()
	r.note("info", "Servicio iniciado")
	for i := range r.inputs {
		go r.readInput(ctx, i)
	}
	for _, out := range r.outputs {
		r.startOutput(out, nil)
	}
	go r.loop(ctx)
	return r, nil
}

// testHook runs at the start of every loop iteration. It is nil outside tests, where it injects faults.
var testHook atomic.Pointer[func(service string)]

// guard turns a panic in one of the service's goroutines into a stopped service instead of a dead agent.
// It must be deferred directly: recover only works when called by the deferred function itself.
func (r *Runtime) guard(where string) {
	if rec := recover(); rec != nil {
		r.log.Error("internal error: the service was stopped", "where", where, "panic", fmt.Sprint(rec), "stack", string(debug.Stack()))
		r.crashed.Store(true)
		r.cancel()
	}
}

// Done is closed when the service has stopped, whatever the reason.
func (r *Runtime) Done() <-chan struct{} { return r.done }

// Stop ends the service and waits for the loop to finish.
func (r *Runtime) Stop() {
	r.cancel()
	<-r.done
}

// closeDescramblers ends the pending ECM requests of every input.
func (r *Runtime) closeDescramblers() {
	for _, in := range r.inputs {
		if in.desc != nil {
			in.desc.Close()
		}
	}
}

// Status returns a snapshot; it is answered by the loop so it never races with processing.
func (r *Runtime) Status() Status {
	reply := make(chan Status, 1)
	select {
	case r.statusReq <- reply:
		select {
		case s := <-reply:
			return s
		case <-time.After(time.Second):
		}
	case <-r.done:
	case <-time.After(time.Second):
	}
	svc := r.svc
	if outs := r.saved.Load(); outs != nil {
		svc.Outputs = *outs
	}
	return stoppedStatus(svc)
}

// SwitchTo moves the service to another input.
func (r *Runtime) SwitchTo(index int) error {
	return r.command(command{kind: "switch", index: index})
}

// Release lets the backup policy move the service again after an operator chose an input by hand.
func (r *Runtime) Release() error { return r.command(command{kind: "release"}) }

// SetSlate turns the waiting screen on, changes it (a new text or picture) or turns it off (nil) without restarting
// the service. A service without a slate input (passthrough) ignores it.
func (r *Runtime) SetSlate(sp *slate.Spec) error {
	return r.command(command{kind: "slate", slate: sp})
}

func (r *Runtime) setSlate(sp *slate.Spec) {
	if r.slateIdx < 0 {
		return
	}
	r.slateSpec = sp
	r.slateDownSince = time.Time{}
	r.inputs[r.slateIdx].source.(*slateSource).SetSpec(sp)
	if sp == nil {
		r.note("info", "Pantalla de espera desactivada")
	} else {
		r.note("info", "Pantalla de espera configurada")
	}
}

// UpdateProfile changes selectors, PIDs and CBR while running, without restarting anything.
func (r *Runtime) UpdateProfile(p stabilizer.Profile) error {
	return r.command(command{kind: "profile", profile: p})
}

func (r *Runtime) command(c command) error {
	c.reply = make(chan error, 1)
	select {
	case r.cmds <- c:
		return <-c.reply
	case <-r.done:
		return fmt.Errorf("service is not running")
	case <-time.After(2 * time.Second):
		return fmt.Errorf("service did not answer")
	}
}
