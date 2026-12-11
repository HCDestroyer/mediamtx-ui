package dvb

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"sort"
	"sync"
	"sync/atomic"
	"time"
)

// Device is one opened receiver. The Linux implementation talks to /dev/dvb; tests use a fake.
type Device interface {
	// Tune sends the plan and the tuning parameters to the frontend.
	Tune(a Adapter, p Plan) error
	// Status reads the lock state and the signal quality.
	Status() (Status, error)
	// Stream opens the transport stream of the whole transponder.
	Stream() (io.ReadCloser, error)
	Close() error
}

// Opener opens the device of an adapter.
type Opener func(a Adapter) (Device, error)

// Status is what the frontend reports.
type Status struct {
	Lock    bool `json:"lock"`
	Signal  int  `json:"signal"`  // 0-100
	Quality int  `json:"quality"` // 0-100 (signal to noise)
}

// State of a receiver.
const (
	StateIdle   = "idle"   // nobody reads it: the card is free
	StateTuning = "tuning" // waiting for the lock
	StateLocked = "locked"
	StateFailed = "failed" // will be retried
)

// View is what the API shows.
type View struct {
	Adapter     Adapter `json:"adapter"`
	State       string  `json:"state"`
	Status      Status  `json:"status"`
	Subscribers int     `json:"subscribers"`
	BitrateKbps int     `json:"bitrateKbps"`
	Error       string  `json:"error,omitempty"`
}

var (
	ErrNotFound = errors.New("dvb adapter not found")
	ErrExists   = errors.New("a dvb adapter with that id already exists")
)

const (
	lockTimeout   = 10 * time.Second
	chunkSize     = 188 * 348 // ~65 KB per read
	subscriberBuf = 512
)

// releaseGrace is how long a card stays tuned after its last reader left, so a restarting service does not retune.
var releaseGrace = 5 * time.Second

// Registry holds the configured adapters and shares each tuned one between its readers.
type Registry struct {
	open    Opener
	log     *slog.Logger
	persist func([]Adapter) error
	ctx     context.Context

	mu      sync.Mutex
	entries map[string]*entry
}

type entry struct {
	adapter Adapter
	subs    map[int]chan []byte
	nextSub int
	cancel  context.CancelFunc // stops the receiver goroutine
	gen     int

	state   string
	status  Status
	err     string
	bitrate int
	bytes   atomic.Int64
}

// NewRegistry builds a registry. persist is called after every change.
func NewRegistry(ctx context.Context, open Opener, log *slog.Logger, persist func([]Adapter) error) *Registry {
	return &Registry{open: open, log: log, persist: persist, ctx: ctx, entries: map[string]*entry{}}
}

// Restore loads saved adapters; invalid ones are skipped.
func (r *Registry) Restore(saved []Adapter) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, a := range saved {
		a.Normalize()
		if err := a.Validate(); err != nil {
			r.log.Warn("skipping saved dvb adapter", "id", a.ID, "error", err)
			continue
		}
		r.entries[a.ID] = &entry{adapter: a, subs: map[int]chan []byte{}, state: StateIdle}
	}
}

// Has reports whether an adapter id is configured.
func (r *Registry) Has(id string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	_, ok := r.entries[id]
	return ok
}

func (r *Registry) viewLocked(e *entry) View {
	return View{Adapter: e.adapter, State: e.state, Status: e.status, Subscribers: len(e.subs), BitrateKbps: e.bitrate, Error: e.err}
}

// List returns every adapter, sorted by id.
func (r *Registry) List() []View {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]View, 0, len(r.entries))
	for _, e := range r.entries {
		out = append(out, r.viewLocked(e))
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Adapter.ID < out[j].Adapter.ID })
	return out
}

func (r *Registry) saveLocked() error {
	if r.persist == nil {
		return nil
	}
	list := make([]Adapter, 0, len(r.entries))
	for _, e := range r.entries {
		list = append(list, e.adapter)
	}
	sort.Slice(list, func(i, j int) bool { return list[i].ID < list[j].ID })
	return r.persist(list)
}

// Create adds an adapter.
func (r *Registry) Create(a Adapter) (View, error) {
	a.Normalize()
	if err := a.Validate(); err != nil {
		return View{}, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.entries[a.ID]; ok {
		return View{}, ErrExists
	}
	e := &entry{adapter: a, subs: map[int]chan []byte{}, state: StateIdle}
	r.entries[a.ID] = e
	if err := r.saveLocked(); err != nil {
		delete(r.entries, a.ID)
		return View{}, err
	}
	return r.viewLocked(e), nil
}

// Update replaces an adapter; a running receiver retunes.
func (r *Registry) Update(a Adapter) (View, error) {
	a.Normalize()
	if err := a.Validate(); err != nil {
		return View{}, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	e, ok := r.entries[a.ID]
	if !ok {
		return View{}, ErrNotFound
	}
	prev := e.adapter
	e.adapter = a
	if err := r.saveLocked(); err != nil {
		e.adapter = prev
		return View{}, err
	}
	if e.cancel != nil { // restart with the new parameters
		e.cancel()
		r.startLocked(e)
	}
	return r.viewLocked(e), nil
}

// Delete removes an adapter and ends its readers.
func (r *Registry) Delete(id string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	e, ok := r.entries[id]
	if !ok {
		return ErrNotFound
	}
	if len(e.subs) > 0 {
		return fmt.Errorf("the adapter is in use by %d service(s)", len(e.subs))
	}
	if e.cancel != nil {
		e.cancel()
	}
	delete(r.entries, id)
	return r.saveLocked()
}

// Subscribe starts reading an adapter (tuning it if nobody else does) and returns the chunks of the transponder.
// release must be called when done. The channel closes only through release.
func (r *Registry) Subscribe(id string) (<-chan []byte, func(), error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	e, ok := r.entries[id]
	if !ok {
		return nil, nil, ErrNotFound
	}
	ch := make(chan []byte, subscriberBuf)
	n := e.nextSub
	e.nextSub++
	e.subs[n] = ch
	if e.cancel == nil {
		r.startLocked(e)
	}
	var once sync.Once
	release := func() {
		once.Do(func() {
			r.mu.Lock()
			defer r.mu.Unlock()
			delete(e.subs, n)
			close(ch)
			if len(e.subs) == 0 {
				gen := e.gen
				time.AfterFunc(releaseGrace, func() { r.idle(e, gen) })
			}
		})
	}
	return ch, release, nil
}

// idle frees the card when nobody came back during the grace period.
func (r *Registry) idle(e *entry, gen int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(e.subs) > 0 || e.gen != gen || e.cancel == nil {
		return
	}
	e.cancel()
	e.cancel = nil
	e.state, e.status, e.bitrate, e.err = StateIdle, Status{}, 0, ""
}

func (r *Registry) startLocked(e *entry) {
	e.gen++
	ctx, cancel := context.WithCancel(r.ctx)
	e.cancel = cancel
	e.state = StateTuning
	adapter := e.adapter
	go r.run(ctx, e, adapter)
}

func (r *Registry) setState(e *entry, state, msg string, st Status) {
	r.mu.Lock()
	defer r.mu.Unlock()
	e.state, e.err, e.status = state, msg, st
}

// run keeps the receiver working: open, tune, wait for lock, read; on any failure wait and start again.
func (r *Registry) run(ctx context.Context, e *entry, a Adapter) {
	backoff := 2 * time.Second
	for ctx.Err() == nil {
		started := time.Now()
		err := r.session(ctx, e, a)
		if ctx.Err() != nil {
			return
		}
		msg := "stream ended"
		if err != nil {
			msg = err.Error()
		}
		r.log.Warn("dvb receiver failed", "adapter", a.ID, "error", msg)
		r.setState(e, StateFailed, msg, Status{})
		if time.Since(started) > time.Minute {
			backoff = 2 * time.Second // it worked for a while: start over quickly
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(backoff):
		}
		if backoff < 30*time.Second {
			backoff *= 2
		}
	}
}

func (r *Registry) session(ctx context.Context, e *entry, a Adapter) error {
	dev, err := r.open(a)
	if err != nil {
		return err
	}
	defer dev.Close()
	plan, err := a.Plan()
	if err != nil {
		return err
	}
	if err := dev.Tune(a, plan); err != nil {
		return fmt.Errorf("tuning: %w", err)
	}
	r.setState(e, StateTuning, "", Status{})
	deadline := time.Now().Add(lockTimeout)
	for {
		st, err := dev.Status()
		if err != nil {
			return fmt.Errorf("reading the status: %w", err)
		}
		if st.Lock {
			r.setState(e, StateLocked, "", st)
			break
		}
		r.setState(e, StateTuning, "", st)
		if time.Now().After(deadline) {
			return fmt.Errorf("no lock after %s: check the frequency, polarization, symbol rate and the dish", lockTimeout)
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(250 * time.Millisecond):
		}
	}
	stream, err := dev.Stream()
	if err != nil {
		return fmt.Errorf("opening the stream: %w", err)
	}
	defer stream.Close()

	// Closing the stream unblocks a pending read.
	done := make(chan struct{})
	defer close(done)
	go func() {
		select {
		case <-ctx.Done():
		case <-done:
		}
		stream.Close()
	}()
	go r.watchStatus(ctx, e, dev, done)

	buf := make([]byte, chunkSize)
	carry := 0
	for {
		n, err := stream.Read(buf[carry:])
		if n > 0 {
			total := carry + n
			// Keep whole packets only; the DVB API delivers aligned data, the rest is a safeguard.
			start := resync(buf[:total])
			whole := (total - start) / 188 * 188
			if whole > 0 {
				chunk := make([]byte, whole)
				copy(chunk, buf[start:start+whole])
				e.bytes.Add(int64(whole))
				r.broadcast(e, chunk)
			}
			carry = copy(buf, buf[start+whole:total])
		}
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return fmt.Errorf("reading the stream: %w", err)
		}
	}
}

// resync returns the offset of the first byte that starts a packet (a 0x47 repeated at 188).
func resync(b []byte) int {
	for i := 0; i < len(b) && i < 188; i++ {
		if b[i] != 0x47 {
			continue
		}
		if i+188 >= len(b) || b[i+188] == 0x47 {
			return i
		}
	}
	return 0
}

func (r *Registry) broadcast(e *entry, chunk []byte) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, ch := range e.subs {
		select {
		case ch <- chunk: // shared, read-only
		default: // a slow reader loses data instead of stalling the others
		}
	}
}

// watchStatus refreshes the signal figures and the bitrate once a second.
func (r *Registry) watchStatus(ctx context.Context, e *entry, dev Device, done <-chan struct{}) {
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	last := e.bytes.Load()
	for {
		select {
		case <-ctx.Done():
			return
		case <-done:
			return
		case <-tick.C:
		}
		st, err := dev.Status()
		now := e.bytes.Load()
		r.mu.Lock()
		e.bitrate = int((now - last) * 8 / 1000)
		if err == nil {
			e.status = st
			if !st.Lock && e.state == StateLocked {
				e.state = StateTuning // lost the lock: the frontend retunes by itself
			} else if st.Lock && e.state == StateTuning {
				e.state = StateLocked
			}
		}
		r.mu.Unlock()
		last = now
	}
}
