package service

import (
	"context"
	"fmt"
	"time"

	"nodo/agent/internal/ts"
)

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
