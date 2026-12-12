package service

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"nodo/agent/internal/addr"
	"nodo/agent/internal/media"
	"nodo/agent/internal/ts"
)

// ProbeResult is the program found in an input, so a new channel can copy its structure.
type ProbeResult struct {
	Program *ts.Program `json:"program"`
	// Programs lists every program number in the PAT (several in an MPTS); empty when the input was not opened.
	Programs []uint16 `json:"programs,omitempty"`
	// Source is "running" when a channel already reads this input (nothing was opened) or "read" when it was read now.
	Source string `json:"source"`
}

var (
	// ErrProbeBusy is returned while another detection runs: one at a time, whoever asks.
	ErrProbeBusy = errors.New("another detection is running; try again in a moment")
	// ErrProbeUnsupported is returned for inputs that cannot be opened just to look at them.
	ErrProbeUnsupported = errors.New("this input type cannot be detected before the channel runs")
	// ErrProbeInvalid is returned for an address that does not parse.
	ErrProbeInvalid = errors.New("invalid input address")
)

// probeWait bounds a detection: it stops as soon as the PMT arrives, and never reads longer than this.
var probeWait = 5 * time.Second

// probing makes detections one at a time across the agent.
var probing atomic.Bool

// Probe returns the program of an input. When a running channel already reads the same address its analysis is
// reused and nothing is opened. Otherwise the input is opened once, read until its PMT arrives (at most probeWait)
// and closed: no decoding, nothing left running.
func (m *Manager) Probe(ctx context.Context, url string) (*ProbeResult, error) {
	url = strings.TrimSpace(url)
	a, err := addr.Parse(url)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrProbeInvalid, err)
	}
	if p := m.runningProgram(url); p != nil {
		return &ProbeResult{Program: p, Source: "running"}, nil
	}
	if a.Scheme == "dvb" {
		// Tuning a receiver could take it from another channel.
		return nil, ErrProbeUnsupported
	}
	if !probing.CompareAndSwap(false, true) {
		return nil, ErrProbeBusy
	}
	defer probing.Store(false)

	in, err := media.NewInput(a, m.cfg)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrProbeInvalid, err)
	}
	pnr, _ := a.Int("pnr", 0)
	return probeInput(ctx, in, uint16(pnr))
}

// runningProgram is the program a running channel already found at this address, or nil.
func (m *Manager) runningProgram(url string) *ts.Program {
	type candidate struct {
		rt    *Runtime
		index int
	}
	var found []candidate
	m.mu.Lock()
	for _, it := range m.items {
		if it.rt == nil {
			continue
		}
		for i, in := range it.svc.Inputs {
			if strings.TrimSpace(in.URL) == url {
				found = append(found, candidate{it.rt, i})
			}
		}
	}
	m.mu.Unlock()
	for _, c := range found {
		st := c.rt.Status()
		if c.index < len(st.Inputs) && st.Inputs[c.index].Program != nil {
			return st.Inputs[c.index].Program
		}
	}
	return nil
}

// probeInput reads in until its PMT arrives, then stops it.
func probeInput(parent context.Context, in media.Input, pnr uint16) (*ProbeResult, error) {
	ctx, cancel := context.WithTimeout(parent, probeWait)
	defer cancel()

	// Touched only by the input's goroutine until Run returns.
	an := ts.NewAnalyzer(pnr)
	var pat ts.Assembler
	programs := map[uint16]bool{}
	emit := func(chunk []byte) {
		for i := 0; i+ts.PacketSize <= len(chunk); i += ts.PacketSize {
			p := chunk[i : i+ts.PacketSize]
			if p[0] != 0x47 {
				continue
			}
			if ts.PID(p) == ts.PIDPAT {
				for _, sec := range pat.Push(p) {
					if t, err := ts.ParsePAT(sec); err == nil {
						for n := range t.Programs {
							if n != 0 { // 0 points at the network information table
								programs[n] = true
							}
						}
					}
				}
			}
			an.Feed(p)
			if an.Current() != nil {
				cancel()
				return
			}
		}
	}

	done := make(chan error, 1)
	go func() {
		defer func() {
			if v := recover(); v != nil {
				done <- fmt.Errorf("input failed: %v", v)
			}
		}()
		done <- in.Run(ctx, emit)
	}()
	var runErr error
	select {
	case runErr = <-done:
	case <-time.After(probeWait + 3*time.Second):
		// The input did not stop in time; its goroutine ends on its own, but its state cannot be read safely.
		return nil, errors.New("the input did not answer in time")
	}

	if p := an.Current(); p != nil {
		res := &ProbeResult{Program: p, Source: "read"}
		for n := range programs {
			res.Programs = append(res.Programs, n)
		}
		slices.Sort(res.Programs)
		return res, nil
	}
	switch {
	case parent.Err() != nil:
		return nil, parent.Err()
	case runErr != nil && !errors.Is(runErr, context.Canceled) && !errors.Is(runErr, context.DeadlineExceeded):
		return nil, runErr
	case an.Stats.Packets == 0:
		return nil, fmt.Errorf("no data arrived in %d s", int(probeWait.Seconds()))
	case pnr != 0 && len(programs) > 0 && !programs[pnr]:
		return nil, fmt.Errorf("program %d is not in this input", pnr)
	default:
		return nil, fmt.Errorf("data arrived but no program table (PAT/PMT) in %d s", int(probeWait.Seconds()))
	}
}
