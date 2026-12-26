package service

import (
	"fmt"
	"strings"
	"time"

	"nodo/agent/internal/stabilizer"
)

// LiveStatus is the state of an event input's window.
type LiveStatus struct {
	// Signal is false while an enabled event input has no flow: that is its normal state, shown as "waiting for
	// signal", never as a fault.
	Signal bool `json:"signal"`
	// State is "open" (the window is open), "waiting" (it opens later), "closed" (it ended) or "hold" (it ended and the
	// input is still on air for its hold time).
	State string `json:"state"`
	// OnAir is set while the input is the active one because of its priority.
	OnAir bool `json:"onAir,omitempty"`
}

// compatOf returns how input i would map onto the output profile; it is cached per program.
func (r *Runtime) compatOf(i int) stabilizer.Compat {
	in := r.inputs[i]
	prog := in.an.Current()
	if r.svc.Passthrough || in.isSlate {
		return stabilizer.Compat{State: stabilizer.CompatUnknown}
	}
	if prog == nil {
		return stabilizer.Compat{State: stabilizer.CompatUnknown}
	}
	if in.compatFor != prog {
		in.compatFor, in.compat = prog, stabilizer.Check(r.svc.Profile, prog, in.cfg.Map)
	}
	return in.compat
}

// lacking is how many streams of the output input i does not carry (0 when it has them all). It is only a soft
// preference between inputs that are otherwise usable: it never makes an input unusable.
func (r *Runtime) lacking(i int) int {
	if r.svc.Passthrough {
		return 0
	}
	return len(r.compatOf(i).Missing)
}

// describeMissing names what an input would leave empty, without any address.
func describeMissing(c stabilizer.Compat) string {
	parts := make([]string, 0, len(c.Missing))
	for _, m := range c.Missing {
		name := string(m.Kind)
		if m.Lang != "" {
			name += " " + m.Lang
		}
		parts = append(parts, fmt.Sprintf("%s (PID %d)", name, m.OutPID))
	}
	return strings.Join(parts, ", ")
}

// liveOpen reports whether the window of input i is open at now. Inputs that are not live are never "open".
func (r *Runtime) liveOpen(i int, now time.Time) bool {
	in := r.inputs[i]
	if in.hidden() || in.cfg.Live == nil || !in.cfg.Live.Enabled {
		return false
	}
	return (in.liveFrom.IsZero() || !now.Before(in.liveFrom)) && (in.liveTo.IsZero() || now.Before(in.liveTo))
}

// isLive reports whether input i is an event input with its priority turned on.
func (r *Runtime) isLive(i int) bool {
	in := r.inputs[i]
	return !in.hidden() && in.cfg.Live != nil && in.cfg.Live.Enabled
}

// liveHolding reports whether input i is an event input whose window is closed but whose hold time is still running.
func (r *Runtime) liveHolding(i int, now time.Time) bool {
	in := r.inputs[i]
	if !r.isLive(i) || r.liveOpen(i, now) || in.liveTo.IsZero() || now.Before(in.liveTo) {
		return false
	}
	return now.Before(in.liveTo.Add(in.cfg.Live.hold()))
}

// liveOnAir is true while the active input holds the channel by its live priority.
func (r *Runtime) liveOnAir(now time.Time) bool {
	a := r.active
	if a < 0 || a >= len(r.inputs) || !r.isLive(a) {
		return false
	}
	return r.liveOpen(a, now) || r.liveHolding(a, now)
}

// liveWanted is the event input that should take the channel now: window open, up, clean, delivering a program, and
// with flow for at least its TakeAfterSec. What it lacks of the output is only reported, never a reason to wait.
func (r *Runtime) liveWanted(now time.Time) int {
	for i, in := range r.inputs {
		if !r.liveOpen(i, now) || !in.up || in.an.Current() == nil || in.degraded() {
			continue
		}
		stable := in.upSince
		if in.cleanSince.After(stable) {
			stable = in.cleanSince
		}
		if now.Sub(stable) >= in.cfg.Live.takeAfter() && in.filled(now) {
			return i
		}
	}
	return -1
}

// eligible reports whether the backup policy may choose input i by itself: an event input outside its window is
// kept standby.
func (r *Runtime) eligible(i int, now time.Time) bool {
	in := r.inputs[i]
	if in.hidden() || !in.up || in.an.Current() == nil {
		return false
	}
	if r.isLive(i) && !r.liveOpen(i, now) && !r.liveHolding(i, now) {
		return false
	}
	return true
}

// better reports whether candidate beats the current input: the one that lacks fewer streams of the output wins, then
// an open event input, then the lower position in the list.
func (r *Runtime) better(cand, cur int, now time.Time) bool {
	if cur < 0 {
		return true
	}
	if lc, lk := r.lacking(cand), r.lacking(cur); lc != lk {
		return lc < lk
	}
	if lc, lk := r.liveOpen(cand, now), r.liveOpen(cur, now); lc != lk {
		return lc
	}
	return cand < cur
}

// pickBest chooses among the inputs that deliver a program and are clean (or any with a program when clean is false).
func (r *Runtime) pickBest(now time.Time, clean bool) int {
	best := -1
	for i, in := range r.inputs {
		if !r.eligible(i, now) || (clean && in.degraded()) {
			continue
		}
		if r.better(i, best, now) {
			best = i
		}
	}
	return best
}

// noteCompat records, when the input just chosen lacks streams of the output, which ones.
func (r *Runtime) noteCompat(idx int) {
	if r.svc.Passthrough || idx < 0 || idx >= len(r.inputs) || r.inputs[idx].isSlate {
		return
	}
	if c := r.compatOf(idx); c.State == stabilizer.CompatMissing || c.State == stabilizer.CompatEmpty {
		r.note("warn", fmt.Sprintf("A la entrada %d le faltan pistas: %s. Esos PIDs de salida quedan vacíos.", idx+1, describeMissing(c)))
	}
}

// liveStatus reports the window of input i, or nil for an ordinary input.
func (r *Runtime) liveStatus(i int, now time.Time) *LiveStatus {
	if !r.isLive(i) {
		return nil
	}
	in := r.inputs[i]
	st := &LiveStatus{State: "open", Signal: in.up}
	switch {
	case r.liveOpen(i, now):
	case !in.liveFrom.IsZero() && now.Before(in.liveFrom):
		st.State = "waiting"
	case r.liveHolding(i, now):
		st.State = "hold"
	default:
		st.State = "closed"
	}
	st.OnAir = i == r.active && r.liveOnAir(now)
	return st
}

// compatStatus is the compat block of an input for the status view.
func (r *Runtime) compatStatus(i int) *stabilizer.Compat {
	if r.svc.Passthrough || r.inputs[i].isSlate {
		return nil
	}
	c := r.compatOf(i)
	return &c
}
