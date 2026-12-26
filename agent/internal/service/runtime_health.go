package service

import (
	"fmt"
	"time"

	"nodo/agent/internal/media"
	"nodo/agent/internal/ts"
)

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
		if in.old {
			in.up = up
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
	if r.retire(now) {
		return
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
		if best >= 0 && best != r.active && active && r.inputs[r.active].up && !r.inputs[best].filled(now) {
			break // a poor picture is better than none while the other one fills its buffer
		}
		if best >= 0 && best != r.active {
			why := "arranque"
			if r.orphan {
				why = "se quitó la que estaba al aire"
			}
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
	case r.isLive(r.active) && best >= 0 && best != r.active && r.inputs[best].filled(now):
		// The window and hold time of the active event input are over: back to the normal order.
		r.switchTo(best, fmt.Sprintf("terminó la ventana de la entrada en vivo %d", r.active+1))
	case r.svc.Backup.Mode != ModeActive:
		// Manual mode: nothing else moves the service by itself.
	case best >= 0 && best != r.active && !r.isLive(best) && r.better(best, r.active, now) && stableFor(best) >= delay && r.inputs[best].filled(now):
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
	first := r.active < 0 && !r.orphan
	r.orphan = false
	leavingSlate := r.slateIdx >= 0 && r.active == r.slateIdx && idx != r.slateIdx
	if old := r.active; old >= 0 && old != idx && r.inputs[old].next != nil {
		r.inputs[old].play, r.inputs[old].next = r.inputs[old].next, nil // it goes on filling
	} else if old >= 0 && old != idx && r.inputs[old].play != nil {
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
			if now.Sub(stable) >= delay && in.filled(now) {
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
	case "service":
		return r.reconfigure(*c.svc)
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
		return r.setProfile(c.profile)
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
	if pl := r.playing(); pl != nil {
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
	if r.active >= 0 && r.inputs[r.active].old {
		st.ActiveInput = -1 // neither is the one that was replaced
	}
	for i, in := range r.inputs {
		if in.hidden() {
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
