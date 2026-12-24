package engine

// Reconfigure changes what the booth sends without stopping what stays the same: an output whose settings did not
// change keeps its connection (its listeners hear no cut), a new or changed one starts, a removed one stops. A new
// input is opened at once, and every output then starts again from it; new station details (the ice-* headers,
// sent when connecting) start every output again too.
func (e *Engine) Reconfigure(cfg Config) error {
	if err := cfg.Check(); err != nil {
		return err
	}
	e.mu.Lock()
	sameStation := cfg.Station == e.cfg.Station
	old := make(map[string]*output, len(e.outputs))
	for _, o := range e.outputs {
		old[o.cfg.ID] = o
	}
	var next, start, stop []*output
	for _, c := range cfg.Outputs {
		o, had := old[c.ID]
		if had {
			delete(old, c.ID)
			if o.cfg == c && sameStation {
				next = append(next, o)
				continue
			}
			stop = append(stop, o)
		}
		n := newOutput(c)
		if had { // the same output, changed: it keeps its counters
			n.st.Bytes, n.st.Reconnects = o.st.Bytes, o.st.Reconnects
		}
		next = append(next, n)
		start = append(start, n)
	}
	for _, o := range old {
		stop = append(stop, o)
	}
	if cfg.Input != e.cfg.Input && e.src != nil {
		e.reopening = true
		src := e.src
		defer func() { go src.Close() }() // runInput notices, opens the new input and restarts the sessions
	}
	e.cfg = cfg
	e.proc.Set(cfg.Process)
	e.outputs = next
	e.mu.Unlock()
	for _, o := range stop {
		if o.stop != nil {
			o.stop()
			<-o.done
		}
	}
	for _, o := range start {
		e.startOutput(o)
	}
	return nil
}
