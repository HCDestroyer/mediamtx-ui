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
	kind    string // "switch", "release", "profile" or "slate"
	index   int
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

type outputRun struct {
	cfg     Output
	sink    media.Output
	queue   chan []byte
	mu      sync.Mutex // guards up and lastErr, written by the output goroutine
	up      bool
	lastErr string
	dropped uint64
}

// Runtime is a running service. All its processing happens in one goroutine (loop); everything
// else talks to it through channels, so the stabilizer needs no locks.
type Runtime struct {
	pinned bool // set by a manual switch: failback leaves the chosen input alone until it fails
	svc    Service
	log    *slog.Logger
	cancel context.CancelFunc
	done   chan struct{}

	inputs  []*inputRun
	outputs []*outputRun
	stab    *stabilizer.Stabilizer
	hub     *Hub
	// crashed is set when an internal error stopped the service by itself (not Stop): the manager restarts it.
	crashed atomic.Bool

	chunks    chan chunk
	errs      chan inputErr
	cmds      chan command
	statusReq chan chan Status

	// owned by the loop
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
		active: -1, events: newRing(eventsKept), notify: cfg.Notify, slateIdx: -1,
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
		a, err := addr.Parse(out.URL)
		if err != nil {
			return nil, err
		}
		sink, err := media.NewOutput(a, cfg)
		if err != nil {
			return nil, err
		}
		r.outputs = append(r.outputs, &outputRun{cfg: out, sink: sink, queue: make(chan []byte, outputQueue)})
	}

	ctx, cancel := context.WithCancel(parent)
	r.cancel = cancel
	r.startedAt = time.Now()
	r.note("info", "Servicio iniciado")
	for i := range r.inputs {
		go r.readInput(ctx, i)
	}
	for i := range r.outputs {
		go r.writeOutput(ctx, i)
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
	return stoppedStatus(r.svc)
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

// ---- goroutines that touch the network ----

func (r *Runtime) readInput(ctx context.Context, idx int) {
	defer r.guard("input")
	in := r.inputs[idx]
	for ctx.Err() == nil {
		err := in.source.Run(ctx, func(data []byte) {
			c := chunk{idx: idx, data: getChunk(data), at: time.Now()}
			select {
			case r.chunks <- c:
			default: // the loop is behind: drop rather than grow without bound
				putChunk(c.data)
			}
		})
		if ctx.Err() != nil {
			return
		}
		if err == nil {
			err = fmt.Errorf("input ended")
		}
		select {
		case r.errs <- inputErr{idx, err}:
		default:
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(restartBackoff):
		}
	}
}

func (r *Runtime) writeOutput(ctx context.Context, idx int) {
	defer r.guard("output")
	out := r.outputs[idx]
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

// ---- the loop ----

func (r *Runtime) loop(ctx context.Context) {
	defer close(r.done)
	defer r.closeDescramblers()
	defer r.guard("loop")
	defer r.hub.Shutdown() // ends the HTTP viewers when the service stops
	tick := time.NewTicker(loopTick)
	health := time.NewTicker(healthTick)
	var drainC <-chan time.Time // only a buffered service plays out on its own clock
	if r.svc.BufferMs > 0 {
		drain := time.NewTicker(drainTick)
		defer drain.Stop()
		drainC = drain.C
	}
	defer tick.Stop()
	defer health.Stop()
	r.rateAt = time.Now()
	for {
		if h := testHook.Load(); h != nil {
			(*h)(r.svc.ID)
		}
		select {
		case <-ctx.Done():
			r.flush(time.Now(), true)
			return
		case c := <-r.chunks:
			r.onChunk(c)
			if r.inputs[c.idx].desc == nil { // a descrambler may keep the data while it waits for a key
				putChunk(c.data)
			}
		case now := <-tick.C:
			if !r.svc.Passthrough {
				r.stab.Tick(now, r.emit)
			}
			r.flush(now, false)
		case now := <-drainC:
			r.drain(now)
			r.flush(now, false)
		case now := <-health.C:
			r.checkHealth(now)
			r.updateRates(now)
		case e := <-r.errs:
			r.inputs[e.idx].lastErr = redactURL(e.err.Error())
			if r.isLive(e.idx) && !r.inputs[e.idx].up {
				break // an event input that is simply not there yet keeps retrying quietly
			}
			r.note("warn", fmt.Sprintf("Entrada %d: %s", e.idx+1, r.inputs[e.idx].lastErr))
		case reply := <-r.statusReq:
			reply <- r.snapshot(time.Now())
		case c := <-r.cmds:
			c.reply <- r.handle(c)
		}
	}
}

func (r *Runtime) onChunk(c chunk) {
	in := r.inputs[c.idx]
	in.lastData = c.at
	in.bytes += uint64(len(c.data))
	data := c.data
	if in.desc != nil {
		data = in.desc.ProcessChunk(data)
	}
	pass := r.svc.Passthrough
	var changed *ts.Program // a structure change of the active input, to apply when the buffered data reaches it
	for off := 0; off+ts.PacketSize <= len(data); off += ts.PacketSize {
		p := data[off : off+ts.PacketSize]
		changedProgram := in.an.Feed(p)
		if c.idx == r.active && c.idx != r.slateIdx && ts.PID(p) == ts.PIDEIT {
			r.feedEIT(in, p)
		}
		if in.qual != nil {
			if changedProgram {
				in.qual.setProgram(in.an.Current(), c.at)
			}
			in.qual.feed(p, c.at)
		}
		if changedProgram && c.idx == r.active && !pass {
			// The source changed its PIDs or languages: follow it. The output does not change.
			if in.play != nil {
				changed = in.an.Current()
			} else {
				r.stab.SetProgram(in.an.Current(), false)
			}
			in.changeCount++
			if now := time.Now(); now.Sub(in.changeAt) >= 10*time.Second {
				msg := fmt.Sprintf("La entrada %d cambió su estructura; la salida sigue igual", c.idx+1)
				if in.changeCount > 1 {
					msg = fmt.Sprintf("La entrada %d cambió su estructura %d veces en los últimos segundos; la salida sigue igual. Si se repite, hay dos emisores distintos en la misma dirección.", c.idx+1, in.changeCount)
				}
				r.note("info", msg)
				in.changeAt, in.changeCount = now, 0
			}
		}
		if in.play == nil && c.idx == r.active && !pass {
			r.stab.Process(p, c.at, r.emit)
		}
	}
	n := len(data) / ts.PacketSize * ts.PacketSize
	if in.play != nil {
		// Every input keeps its last stretch, so a backup is ready with a full buffer; only the active one is played.
		in.play.push(data[:n], c.at, changed)
		return
	}
	if pass && c.idx == r.active && c.idx == r.slateIdx {
		if r.slatePass == nil {
			r.slatePass = newSlatePass(r.passTarget, in.an.Current())
		}
		if r.slatePass != nil {
			for off := 0; off < n; off += ts.PacketSize {
				r.slatePass.process(data[off:off+ts.PacketSize], r.passScratch[:], r.countPass)
			}
		}
		if len(r.batch) >= batchPackets*ts.PacketSize {
			r.dispatch()
		}
		return
	}
	if pass && c.idx == r.active {
		r.batch = append(r.batch, data[:n]...)
		r.passPackets += uint64(n / ts.PacketSize)
		if len(r.batch) >= batchPackets*ts.PacketSize {
			r.dispatch()
		}
	}
}

// feedEIT follows the present/following EIT of the active input for the program it plays.
func (r *Runtime) feedEIT(in *inputRun, p []byte) {
	prog := in.an.Current()
	if prog == nil || prog.Number == 0 {
		return
	}
	if r.eit == nil || r.eitFrom != in || r.eit.Service() != prog.Number {
		r.eit, r.eitFrom = ts.NewEITReader(prog.Number), in
	}
	if r.eit.Feed(p) {
		nn := r.eit.Current()
		r.guide.Store(&nn)
	}
	if r.sched == nil || r.schedFrom != in || r.sched.Service() != prog.Number {
		r.sched, r.schedFrom = ts.NewScheduleReader(prog.Number), in
		r.schedule.Store(nil)
	}
	if r.sched.Feed(p) {
		ev := r.sched.Events()
		r.schedule.Store(&ev)
	}
}

// Schedule is the days ahead of the service, as its source's EIT schedule tells; nil when the source sends none.
func (r *Runtime) Schedule() []ts.Event {
	if s := r.schedule.Load(); s != nil {
		return *s
	}
	return nil
}

// Guide is what the service shows now and next, as its source's EIT tells; empty when the source sends none.
func (r *Runtime) Guide() ts.NowNext {
	if g := r.guide.Load(); g != nil {
		return *g
	}
	return ts.NowNext{}
}

// drain plays the active input's buffer at the pace it was measured.
func (r *Runtime) drain(now time.Time) {
	if r.active < 0 {
		return
	}
	in := r.inputs[r.active]
	if in.play == nil {
		return
	}
	in.play.pull(now, func(data []byte, program *ts.Program) {
		if program != nil && !r.svc.Passthrough {
			r.stab.SetProgram(program, false)
		}
		if r.svc.Passthrough {
			r.batch = append(r.batch, data...)
			r.passPackets += uint64(len(data) / ts.PacketSize)
			if len(r.batch) >= batchPackets*ts.PacketSize {
				r.dispatch()
			}
			return
		}
		for off := 0; off+ts.PacketSize <= len(data); off += ts.PacketSize {
			r.stab.Process(data[off:off+ts.PacketSize], now, r.emit)
		}
	})
}

func (r *Runtime) emit(p []byte) {
	r.batch = append(r.batch, p...)
	if len(r.batch) >= batchPackets*ts.PacketSize {
		r.dispatch()
	}
}

// countPass sends a packet of a passthrough service and counts it.
func (r *Runtime) countPass(p []byte) {
	r.passPackets++
	r.emit(p)
}

func (r *Runtime) flush(now time.Time, force bool) {
	if len(r.batch) > 0 && (force || now.Sub(r.lastFlush) >= flushEvery) {
		r.dispatch()
	}
	r.lastFlush = now
}

// dispatch hands the batch to every output. A slow output drops batches instead of stalling the others.
func (r *Runtime) dispatch() {
	data := append([]byte(nil), r.batch...)
	r.batch = r.batch[:0]
	r.hub.Publish(data)
	for _, out := range r.outputs {
		select {
		case out.queue <- data:
		default:
			out.mu.Lock()
			out.dropped++
			out.mu.Unlock()
		}
	}
}

func (r *Runtime) note(level, msg string) {
	r.events.add(Event{At: time.Now(), Level: level, Message: msg})
	r.log.Info(msg, "level", level)
	if r.notify != nil {
		r.notify(r.svc.ID, level, msg)
	}
}

// degraded reports whether the quality check found the input's stream unusable.
func (in *inputRun) degraded() bool { return in.qual != nil && in.qual.degraded }

// checkHealth marks inputs up or down, judges their quality and applies the backup policy.
func (r *Runtime) checkHealth(now time.Time) {
	if !r.svc.Passthrough {
		if n, why := r.stab.CBRJumps(); n != r.cbrJumps {
			r.cbrJumps = n
			r.note("info", "Salida CBR: nueva base de tiempo, marcada como discontinuidad ("+why+")")
		}
		if arr := r.stab.CBRByArrival(now); arr != r.cbrArrival {
			r.cbrArrival = arr
			if arr {
				r.note("warn", "Salida CBR: el reloj de la entrada no sigue su llegada; se envía en orden de llegada con su PCR original durante un minuto")
			} else {
				r.note("info", "Salida CBR: vuelve a programar por el reloj de la entrada (PCR recalculado)")
			}
		}
	}
	for i, in := range r.inputs {
		up := !in.lastData.IsZero() && now.Sub(in.lastData) < in.timeout
		if in.isSlate {
			in.up = up // the waiting screen is not a source: no history entries, no quality check
			continue
		}
		if up != in.up {
			in.up = up
			live := r.isLive(i) // an event input is not always there: its absence is no fault, only its coming and going are news
			if up {
				in.upSince = now
				if in.qual != nil {
					in.qual.reset(now)
					in.qual.setProgram(in.an.Current(), now)
				}
				if live {
					r.note("info", fmt.Sprintf("Entrada en vivo %d: llegó señal", i+1))
				} else {
					r.note("info", fmt.Sprintf("Entrada %d: llegan datos", i+1))
				}
			} else {
				in.downSince = now
				if live {
					r.note("info", fmt.Sprintf("Entrada en vivo %d: terminó la señal", i+1))
				} else {
					r.note("warn", fmt.Sprintf("Entrada %d: sin datos desde hace %d s", i+1, int(in.timeout.Seconds())))
				}
			}
		}
		if in.qual != nil && in.up {
			was := in.qual.degraded
			in.qual.evaluate(now, in.an.Stats.CCErrors)
			switch {
			case in.qual.degraded && !was:
				r.note("warn", fmt.Sprintf("Entrada %d: calidad degradada: %s. Se considera sana tras %d s sin problemas.", i+1, in.qual.reason, int(qualityRecover.Seconds())))
			case !in.qual.degraded && was:
				in.cleanSince = now
				r.note("info", fmt.Sprintf("Entrada %d: la calidad se recuperó", i+1))
			}
		}
	}
	best := r.firstUsable(now)
	if r.slateStep(now, best) {
		return
	}
	active := r.active >= 0 && r.active < len(r.inputs)
	live := r.liveWanted(now)
	delay := time.Duration(r.svc.Backup.ReturnDelaySec) * time.Second
	stableFor := func(i int) time.Duration {
		stable := r.inputs[i].upSince
		if c := r.inputs[i].cleanSince; c.After(stable) {
			stable = c
		}
		return now.Sub(stable)
	}
	switch {
	case active && r.isLive(r.active) && !r.pinned && !r.inputs[r.active].up && now.Sub(r.inputs[r.active].downSince) < r.inputs[r.active].cfg.Live.hold():
		// The event input lost its flow: it keeps the channel for its hold time, so a flaky link does not make the
		// channel flap between it and the backup.
	case !active || !r.inputs[r.active].up || r.inputs[r.active].degraded():
		// Nothing active, or the active one fell or is unusable: take the best that works (the one that lacks fewer
		// streams of the output first, an open event input before the list order). If none is clean the
		// output keeps what it has: the last input (its structure, PAT, PMT and clock padding stay) until something
		// better comes back, so two bad inputs never take turns.
		if best >= 0 && best != r.active {
			why := "arranque"
			if active {
				if r.inputs[r.active].up {
					why = fmt.Sprintf("calidad de la entrada %d: %s", r.active+1, r.inputs[r.active].qual.reason)
				} else {
					why = fmt.Sprintf("cayó la entrada %d", r.active+1)
				}
			}
			r.switchTo(best, why)
		} else if best < 0 && (!active || !r.inputs[r.active].up) {
			// The active input is gone and every other one is degraded: the least bad still beats silence.
			if lb := r.leastBad(now); lb >= 0 && lb != r.active {
				r.switchTo(lb, "ninguna entrada está sana; la menos mala")
			}
		}
	case r.pinned:
		// An operator's choice beats every automatic rule, the event input included, until "Soltar".
	case live >= 0 && live != r.active:
		// The event input has flow: it bypasses the priority order and the backup mode.
		r.switchTo(live, fmt.Sprintf("entrada en vivo %d: llegó señal limpia y estable %d s", live+1, int(r.inputs[live].cfg.Live.takeAfter().Seconds())))
	case r.liveOnAir(now):
		// The event input holds the channel until its window and hold time end (or its flow drops, handled above).
	case r.isLive(r.active) && best >= 0 && best != r.active:
		// The window and hold time of the active event input are over: back to the normal order.
		r.switchTo(best, fmt.Sprintf("terminó la ventana de la entrada en vivo %d", r.active+1))
	case r.svc.Backup.Mode != ModeActive:
		// Manual mode: nothing else moves the service by itself.
	case best >= 0 && best != r.active && !r.isLive(best) && r.better(best, r.active, now) && stableFor(best) >= delay:
		// (an event input is never moved to by the failback: it follows its own take-over rule above)
		why := fmt.Sprintf("la entrada %d estuvo estable %d s", best+1, r.svc.Backup.ReturnDelaySec)
		if r.lacking(best) < r.lacking(r.active) {
			why = fmt.Sprintf("la entrada %d trae más pistas de la salida y estuvo estable %d s", best+1, r.svc.Backup.ReturnDelaySec)
		}
		r.switchTo(best, why)
	}
}

// firstUsable is the best input that has data, a program to follow and a clean stream: the one that fits the output
// best, then an open event input, then the lowest in the list. An event input outside its window is not considered.
func (r *Runtime) firstUsable(now time.Time) int { return r.pickBest(now, true) }

// leastBad is the input with data and a program whose quality is the least poor: it fits the output best, then has
// the lowest score, then the lowest index.
func (r *Runtime) leastBad(now time.Time) int {
	best, score := -1, 0
	for i, in := range r.inputs {
		if !r.eligible(i, now) {
			continue
		}
		s := 0
		if in.qual != nil {
			s = in.qual.score
		}
		if best < 0 || r.lacking(i) < r.lacking(best) || (r.lacking(i) == r.lacking(best) && s < score) {
			best, score = i, s
		}
	}
	return best
}

func (r *Runtime) switchTo(idx int, why string) {
	r.pinned = false
	first := r.active < 0
	leavingSlate := r.slateIdx >= 0 && r.active == r.slateIdx && idx != r.slateIdx
	if old := r.active; old >= 0 && old != idx && r.inputs[old].play != nil {
		r.inputs[old].play.reset() // what the old input had waiting belongs to a stream that is no longer played
	}
	if r.svc.Passthrough && idx == r.slateIdx {
		// The waiting screen takes the program of what was playing, so receivers stay on the channel.
		if old := r.active; old >= 0 && old != r.slateIdx {
			if p := r.inputs[old].an.Current(); p != nil {
				r.passTarget = p
			}
		}
		r.slatePass = newSlatePass(r.passTarget, r.inputs[idx].an.Current())
	}
	r.active = idx
	if !r.svc.Passthrough {
		r.stab.SetRules(r.inputs[idx].cfg.Map) // nil for the waiting screen: the profile's own selectors apply
		r.stab.SetProgram(r.inputs[idx].an.Current(), !first)
	}
	switch {
	case idx == r.slateIdx:
		r.slateSince, r.slateReason = time.Now(), why
		r.note("warn", fmt.Sprintf("Pantalla de espera activa: %s. La salida mantiene sus PIDs.", why))
	case leavingSlate:
		r.slateSince, r.slateReason = time.Time{}, ""
		r.note("info", fmt.Sprintf("Pantalla de espera terminada; entrada activa: %d (%s). La salida mantiene sus PIDs.", idx+1, why))
	default:
		r.note("info", fmt.Sprintf("Entrada activa: %d (%s). La salida mantiene sus PIDs.", idx+1, why))
		r.noteCompat(idx)
	}
}

// slateStep decides about the waiting screen. It returns true when the slate owns this round (it is on air), so the
// ordinary backup policy must not run. It only ever acts when the service has a slate turned on and no real input
// has anything usable: while any input delivers a program, the slate is never chosen.
func (r *Runtime) slateStep(now time.Time, best int) bool {
	if r.slateIdx < 0 || r.slateSpec == nil {
		return false
	}
	sl := r.inputs[r.slateIdx]
	if r.active == r.slateIdx {
		if best >= 0 {
			in := r.inputs[best]
			stable := in.upSince
			if in.cleanSince.After(stable) {
				stable = in.cleanSince
			}
			delay := min(max(time.Duration(r.svc.Backup.ReturnDelaySec)*time.Second, slateReturnMin), slateReturnMax)
			if now.Sub(stable) >= delay {
				r.switchTo(best, fmt.Sprintf("la entrada %d lleva %d s estable", best+1, int(delay.Seconds())))
				r.slateDownSince = time.Time{}
			}
		}
		return true
	}
	if best >= 0 || r.leastBad(now) >= 0 {
		r.slateDownSince = time.Time{} // some input still has a stream: it keeps the output, even a poor one
		return false
	}
	if r.slateDownSince.IsZero() {
		r.slateDownSince = now
	}
	if !sl.up || sl.an.Current() == nil || now.Sub(r.slateDownSince) < r.slateSpec.After() {
		return false
	}
	// A continuity buffer plays out what it still holds first, so the screen never cuts into good picture.
	if r.active >= 0 && r.active < r.slateIdx {
		if pl := r.inputs[r.active].play; pl != nil && pl.playing && pl.fill > 0 &&
			now.Sub(r.slateDownSince) < r.slateSpec.After()+pl.target+5*time.Second {
			return false
		}
	}
	r.switchTo(r.slateIdx, fmt.Sprintf("ninguna entrada entrega datos desde hace %d s", int(now.Sub(r.slateDownSince).Seconds())))
	return true
}

func (r *Runtime) handle(c command) error {
	switch c.kind {
	case "slate":
		r.setSlate(c.slate)
		return nil
	case "release":
		if r.pinned {
			r.pinned = false
			r.note("info", "Entrada liberada: vuelve el orden normal de prioridad")
		}
		return nil
	case "switch":
		if c.index < 0 || c.index >= len(r.svc.Inputs) {
			return fmt.Errorf("input %d does not exist", c.index)
		}
		in := r.inputs[c.index]
		if in.an.Current() == nil {
			return fmt.Errorf("input %d has no program yet", c.index+1)
		}
		if c.index != r.active {
			r.switchTo(c.index, "cambio manual")
		}
		r.pinned = true // an operator's choice holds until that input fails; failback must not undo it
		return nil
	case "profile":
		if err := r.stab.SetProfile(c.profile); err != nil {
			return err
		}
		r.svc.Profile = c.profile
		for _, in := range r.inputs {
			in.compatFor = nil // the output structure changed: every input is checked again
		}
		if c.profile.CBRAuto {
			r.stab.SetCBR(r.auto.cur) // the profile carries no rate of its own; keep the one already assigned
		}
		r.note("info", "Perfil de salida actualizado en caliente")
		return nil
	}
	return fmt.Errorf("unknown command")
}

func (r *Runtime) updateRates(now time.Time) {
	if now.Sub(r.rateAt) < rateWindow {
		return
	}
	secs := now.Sub(r.rateAt).Seconds()
	for _, in := range r.inputs {
		in.kbps = float64(in.bytes-in.rateMark) * 8 / 1000 / secs
		in.rateMark = in.bytes
	}
	outPackets := r.stab.OutPackets
	if r.svc.Passthrough {
		outPackets = r.passPackets
	}
	r.outKbps = float64(outPackets-r.outMark) * ts.PacketSize * 8 / 1000 / secs
	r.outMark = outPackets
	r.rateAt = now
	if r.svc.Profile.CBRAuto && !r.svc.Passthrough {
		if kbps, changed := r.auto.observe(now, r.stab.OutPackets-r.stab.NullPackets); changed {
			r.stab.SetCBR(kbps)
			r.note("info", fmt.Sprintf("Tasa constante automática: %d kb/s", kbps))
		}
	}
}

func (r *Runtime) snapshot(now time.Time) Status {
	st := Status{
		State: "running", ActiveInput: r.active, UptimeSec: int64(now.Sub(r.startedAt).Seconds()),
		OutKbps: r.outKbps, PMTVersion: r.stab.PMTVersion(), Mapping: r.stab.Mapping(), Events: r.events.list(),
		Inputs: []InputStatus{}, Outputs: []OutputStatus{}, Viewers: r.hub.Viewers(),
	}
	st.Pinned = r.pinned
	if r.svc.Profile.CBRAuto {
		st.CBRAuto, st.CBRKbps = true, r.auto.cur
	}
	if r.active >= 0 && r.inputs[r.active].play != nil {
		pl := r.inputs[r.active].play
		st.Buffer = &BufferStatus{TargetMs: pl.target.Milliseconds(), FillMs: pl.fillDuration().Milliseconds(), Playing: pl.playing, Underruns: pl.underruns}
	}
	if r.slateIdx >= 0 && r.slateSpec != nil {
		note, errMsg := r.inputs[r.slateIdx].source.(*slateSource).report()
		sl := &SlateStatus{Ready: r.inputs[r.slateIdx].up, Active: r.active == r.slateIdx, AfterSec: r.slateSpec.AfterSec, Note: note, Error: errMsg}
		if sl.Active {
			sl.Since, sl.Reason = r.slateSince.Unix(), r.slateReason
			st.ActiveInput = -1 // the screen is not one of the service's inputs
		}
		st.Slate = sl
	}
	for i, in := range r.inputs {
		if in.isSlate {
			continue
		}
		st.Inputs = append(st.Inputs, InputStatus{
			Index: i, URL: redactURL(in.cfg.URL), Up: in.up, Active: i == r.active, Kbps: in.kbps,
			Quality: qualityOf(in, now), CCErrors: in.an.Stats.CCErrors, LastDataMs: sinceMs(in.lastData, now), LastError: in.lastErr, Program: in.an.Current(), Link: linkOf(in.source), HLS: hlsOf(in.source), Descramble: descrambleOf(in.desc, now),
			Compat: r.compatStatus(i), Live: r.liveStatus(i, now),
		})
	}
	for i, out := range r.outputs {
		out.mu.Lock()
		st.Outputs = append(st.Outputs, OutputStatus{Index: i, URL: redactURL(out.cfg.URL), Up: out.up, Dropped: out.dropped, LastError: out.lastErr, Link: linkOf(out.sink)})
		out.mu.Unlock()
	}
	return st
}

// linkOf reports the network link of an input or output that can describe it.
func descrambleOf(d media.Descrambler, now time.Time) *DescrambleStatus {
	if d == nil {
		return nil
	}
	s := d.Stats()
	age := int64(-1)
	if !s.LastKeyAt.IsZero() {
		age = now.Sub(s.LastKeyAt).Milliseconds()
	}
	return &DescrambleStatus{Scrambled: s.Scrambled, CAID: s.CAID, Descrambled: s.Descrambled, Dropped: s.Dropped, ECMs: s.ECMs, ECMFailed: s.ECMFailed, KeyAgeMs: age, LastError: s.LastError}
}

func linkOf(v any) *media.LinkStats {
	if l, ok := v.(media.LinkReporter); ok {
		return l.LinkStats()
	}
	return nil
}

func hlsOf(v any) *media.HLSStats {
	if h, ok := v.(media.HLSReporter); ok {
		return h.HLSStats()
	}
	return nil
}

func qualityOf(in *inputRun, now time.Time) *QualityStatus {
	if in.qual == nil || !in.up {
		return nil
	}
	if in.qual.degraded {
		return &QualityStatus{State: "degraded", Reason: in.qual.reason}
	}
	return &QualityStatus{State: "ok"}
}
