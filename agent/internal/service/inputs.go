package service

import (
	"context"
	"fmt"
	"reflect"
	"slices"
	"time"

	"nodo/agent/internal/addr"
	"nodo/agent/internal/media"
	"nodo/agent/internal/stabilizer"
	"nodo/agent/internal/ts"
)

// holdOld is how long an input that was replaced while on the air stays there waiting for the new one.
var holdOld = 15 * time.Second

func newInputRun(in Input, svc Service, cfg media.Config) (*inputRun, error) {
	a, err := addr.Parse(in.URL)
	if err != nil {
		return nil, err
	}
	src, err := media.NewInput(a, cfg)
	if err != nil {
		return nil, err
	}
	pnr, _ := a.Int("pnr", 0)
	run := &inputRun{addr: a, source: src, an: ts.NewAnalyzer(uint16(pnr)), done: make(chan struct{})}
	run.configure(in)
	if svc.Descramble && cfg.Descramble != nil {
		run.desc = cfg.Descramble.NewDescrambler(uint16(pnr), svc.Cam)
	}
	if svc.QualityFailover {
		run.qual = &qualityMonitor{}
	}
	if svc.BufferMs > 0 {
		run.play = newPlayout(time.Duration(svc.BufferMs) * time.Millisecond)
	}
	return run, nil
}

// configure takes everything of an input but its address, which is what it is connected to.
func (in *inputRun) configure(cfg Input) {
	in.cfg, in.timeout = cfg, cfg.InputTimeout(in.addr)
	in.liveFrom, in.liveTo, _ = cfg.Live.window() // validated when the service was saved
	in.compatFor = nil
}

// hidden is an input that is not one of the service's: the waiting screen, or the one that was on the air and stays
// until the one that replaces it arrives. They go after the others in the list.
func (in *inputRun) hidden() bool { return in.isSlate || in.old }

// startInput reads an input once the ones in after are gone.
func (r *Runtime) startInput(in *inputRun, after []<-chan struct{}) {
	ctx, cancel := context.WithCancel(r.ctx)
	in.stop = cancel
	go func() {
		defer close(in.done)
		defer cancel()
		defer r.guard("input")
		if waitGone(ctx, after) {
			r.readInput(ctx, in)
		}
	}()
}

// waitGone waits until all are closed, for no longer than leaveWait. It is false when ctx ended.
func waitGone(ctx context.Context, all []<-chan struct{}) bool {
	if len(all) == 0 {
		return true
	}
	limit := time.NewTimer(leaveWait)
	defer limit.Stop()
	for _, gone := range all {
		select {
		case <-gone:
		case <-ctx.Done():
			return false
		case <-limit.C:
			return true
		}
	}
	return true
}

// closing keeps the ones that are not closed yet.
func closing(all []<-chan struct{}) (out []<-chan struct{}) {
	for _, gone := range all {
		select {
		case <-gone:
		default:
			out = append(out, gone)
		}
	}
	return out
}

func (r *Runtime) readInput(ctx context.Context, in *inputRun) {
	for ctx.Err() == nil {
		began := time.Now()
		err := in.source.Run(ctx, func(data []byte) {
			c := chunk{in: in, data: getChunk(data), at: time.Now()}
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
		case r.errs <- inputErr{in, err}:
		default:
		}
		// One that was working opens again at once: a sender that connects anew finds its port there.
		wait := restartBackoff
		if time.Since(began) > 2*restartBackoff {
			wait = reopenDelay
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
	}
}

// Reconfigure applies a new definition of the service while it runs: everything but turning it on or off, passthrough
// and descrambling. What is the same goes on without noticing. If something in it is not valid nothing changes.
func (r *Runtime) Reconfigure(svc Service) error {
	return r.command(command{kind: "service", svc: &svc})
}

func (r *Runtime) reconfigure(svc Service) error {
	ins, err := r.planInputs(svc)
	if err != nil {
		return err
	}
	outs, err := r.planOutputs(svc.Outputs)
	if err != nil {
		return err
	}
	if !reflect.DeepEqual(r.svc.Profile, svc.Profile) {
		if err := r.setProfile(svc.Profile); err != nil {
			return err
		}
	}
	old := r.svc
	r.svc.Name, r.svc.Inputs, r.svc.Outputs, r.svc.Backup = svc.Name, svc.Inputs, svc.Outputs, svc.Backup
	r.svc.BufferMs, r.svc.QualityFailover = svc.BufferMs, svc.QualityFailover
	r.saved.Store(&svc)
	now := time.Now()
	if old.QualityFailover != svc.QualityFailover {
		r.setQuality(svc.QualityFailover, now)
	}
	if old.BufferMs != svc.BufferMs {
		r.setBuffer(time.Duration(svc.BufferMs) * time.Millisecond)
	}
	if old.Backup != svc.Backup {
		r.note("info", "Respaldo actualizado en caliente")
	}
	r.setOutputs(outs)
	r.setInputs(ins)
	r.checkHealth(now)
	return nil
}

// setQuality turns the quality check of every input on or off.
func (r *Runtime) setQuality(on bool, now time.Time) {
	for _, in := range r.inputs {
		if in.isSlate {
			continue
		}
		in.qual, in.cleanSince = nil, time.Time{}
		if on {
			in.qual = &qualityMonitor{}
			in.qual.reset(now)
			in.qual.lastCC = in.an.Stats.CCErrors // those of before do not count
			in.qual.setProgram(in.an.Current(), now)
		}
	}
}

// setBuffer changes how much of each input is kept. The one on the air goes on as it was until the new buffer is full, so
// the output never stops: a longer delay shows the last seconds again, a shorter one skips some.
func (r *Runtime) setBuffer(d time.Duration) {
	for i, in := range r.inputs {
		if in.isSlate {
			continue
		}
		in.next = nil
		switch {
		case d > 0 && i == r.active && in.up:
			in.next = newPlayout(d)
			continue
		case d > 0:
			in.play = newPlayout(d)
		default:
			in.play = nil
		}
		if i == r.active && !r.svc.Passthrough {
			r.stab.SetProgram(in.an.Current(), true)
		}
	}
	r.setDrain(d > 0)
	r.note("info", fmt.Sprintf("Búfer cambiado a %d ms", d.Milliseconds()))
}

// adoptBuffer begins to play an input from its new buffer.
func (r *Runtime) adoptBuffer(in *inputRun, playing bool) {
	if in.play != nil {
		in.play.reset()
	}
	in.play, in.next = in.next, nil
	if playing && !r.svc.Passthrough {
		r.stab.SetProgram(in.an.Current(), true)
	}
}

// playing is the buffer of the input on the air, the one that is filling first; nil without one.
func (r *Runtime) playing() *playout {
	if r.active < 0 {
		return nil
	}
	in := r.inputs[r.active]
	if in.next != nil {
		return in.next
	}
	return in.play
}

func (r *Runtime) setDrain(on bool) {
	if r.drainer != nil {
		r.drainer.Stop()
		r.drainer, r.drainC = nil, nil
	}
	if on {
		r.drainer = time.NewTicker(drainTick)
		r.drainC = r.drainer.C
	}
}

// planInputs pairs the new list with what runs: the same address keeps its connection. It changes nothing.
func (r *Runtime) planInputs(svc Service) ([]*inputRun, error) {
	have := make([]*inputRun, 0, len(r.inputs))
	for _, in := range r.inputs {
		if !in.isSlate {
			have = append(have, in)
		}
	}
	next := make([]*inputRun, len(svc.Inputs))
	pair := func(same func(a, b Input) bool) {
		for i, cfg := range svc.Inputs {
			if next[i] != nil {
				continue
			}
			if j := slices.IndexFunc(have, func(in *inputRun) bool { return same(in.cfg, cfg) }); j >= 0 {
				next[i] = have[j]
				have = slices.Delete(have, j, j+1)
			}
		}
	}
	pair(func(a, b Input) bool { return reflect.DeepEqual(a, b) })
	pair(func(a, b Input) bool { return a.URL == b.URL })
	for i, cfg := range svc.Inputs {
		if next[i] == nil {
			in, err := newInputRun(cfg, svc, r.media)
			if err != nil {
				return nil, fmt.Errorf("input %d: %w", i+1, err)
			}
			next[i] = in
		}
	}
	return next, nil
}

// setInputs puts the list planInputs made in place. r.svc.Inputs already is the new one.
func (r *Runtime) setInputs(next []*inputRun) {
	var playing, slate *inputRun
	if r.active >= 0 {
		playing = r.inputs[r.active]
	}
	if r.slateIdx >= 0 {
		slate = r.inputs[r.slateIdx]
	}
	before := r.inputs
	kept, fresh := 0, []*inputRun{}
	for i, in := range next {
		in.old = false
		if in.stop == nil {
			fresh = append(fresh, in)
			continue
		}
		kept++
		if cfg := r.svc.Inputs[i]; !reflect.DeepEqual(in.cfg, cfg) {
			rules := !reflect.DeepEqual(in.cfg.Map, cfg.Map)
			in.configure(cfg)
			if rules && in == playing && !r.svc.Passthrough {
				r.stab.SetRules(cfg.Map)
				r.stab.SetProgram(in.an.Current(), false)
			}
		}
	}
	r.inputs = slices.Clone(next)
	if slate != nil {
		r.slateIdx = len(r.inputs)
		r.inputs = append(r.inputs, slate)
	}
	r.leavingIn = closing(r.leavingIn)
	for i, in := range before {
		if in.isSlate || slices.Contains(next, in) {
			continue
		}
		if in == playing && r.stays(in, i, before, next, fresh) {
			r.inputs = append(r.inputs, in)
			continue
		}
		r.release(in, in == playing)
	}
	r.active = slices.Index(r.inputs, playing) // -1 when there is none, or it was let go
	if r.active < 0 || r.inputs[r.active].old {
		r.pinned = false
	}
	for _, in := range fresh {
		r.startInput(in, r.leavingIn)
	}
	if gone := len(before) - len(r.inputs) + len(fresh); len(fresh) > 0 || gone > 0 {
		r.note("info", "Entradas cambiadas sin reiniciar el canal")
	}
}

// stays says whether the input on the air, taken out of the list, goes on until another is ready. It was at i of before.
func (r *Runtime) stays(in *inputRun, i int, before, next, fresh []*inputRun) bool {
	if !in.up || slices.ContainsFunc(fresh, func(x *inputRun) bool { return media.Clash(in.addr, x.addr) }) {
		return false
	}
	var heir *inputRun // the one that takes its place in the list
	switch {
	case in.old && in.pos >= 0:
		heir = before[in.pos]
	case !in.old && i < len(next) && next[i].stop == nil:
		heir = next[i]
	}
	in.pos = slices.Index(next, heir)
	now := time.Now()
	if best := r.firstUsable(now); in.pos < 0 && best >= 0 && r.inputs[best].filled(now) {
		return false
	}
	if !in.old {
		in.old, in.until = true, now.Add(holdOld+time.Duration(r.svc.BufferMs)*time.Millisecond)
	}
	return true
}

// release ends an input for good. playing says that it was on the air: the output goes on from it as from one that fell.
func (r *Runtime) release(in *inputRun, playing bool) {
	in.gone = true
	in.stop()
	r.leavingIn = append(r.leavingIn, in.done)
	if in.desc != nil {
		in.desc.Close()
	}
	if playing {
		r.orphan = true
		if p := in.an.Current(); r.svc.Passthrough && p != nil {
			r.passTarget = p
		}
	}
}

// retire lets go of the input that was replaced while on the air: as soon as the new one is ready, when it stops itself,
// or when it has waited enough. It is true while it stays.
func (r *Runtime) retire(now time.Time) bool {
	i := slices.IndexFunc(r.inputs, func(in *inputRun) bool { return in.old })
	if i < 0 {
		return false
	}
	in := r.inputs[i]
	if i == r.active {
		heir := in.pos
		if live := r.liveWanted(now); live >= 0 {
			heir = live
		} else if heir < 0 {
			heir = r.firstUsable(now)
		}
		if heir >= 0 && r.eligible(heir, now) && !r.inputs[heir].degraded() && r.inputs[heir].filled(now) {
			r.switchTo(heir, "reemplaza a la anterior")
		} else if in.up && now.Before(in.until) {
			return true
		}
	}
	playing := i == r.active
	if playing {
		r.active = -1
	}
	r.inputs = slices.Delete(r.inputs, i, i+1) // the last one: no other moves
	r.release(in, playing)
	return false
}

// filled says that the continuity buffer of the input has enough to be played without a pause.
func (in *inputRun) filled(now time.Time) bool {
	return in.play == nil || in.play.ready(now, in.play.target*9/10)
}

func (r *Runtime) setProfile(p stabilizer.Profile) error {
	if err := r.stab.SetProfile(p); err != nil {
		return err
	}
	r.svc.Profile = p
	for _, in := range r.inputs {
		in.compatFor = nil // the output structure changed: every input is checked again
	}
	if p.CBRAuto {
		r.stab.SetCBR(r.auto.cur) // the profile carries no rate of its own; keep the one already assigned
	}
	r.note("info", "Perfil de salida actualizado en caliente")
	return nil
}
