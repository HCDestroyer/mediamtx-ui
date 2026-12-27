// Package restream sends a channel to several places at once: video platforms (with their stream keys) and any other
// RTMP or SRT server. The channel is prepared once, copied as it is when platforms take it and converted when they do
// not, and every destination has a connection of its own that starts, stops and recovers without touching the others.
package restream

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"sync"
	"time"

	"nodo/agent/internal/audit"
	"nodo/agent/internal/bond"
	"nodo/agent/internal/media"
	"nodo/agent/internal/module"
	"nodo/agent/internal/slate"
)

func init() { module.Register(&Module{}) }

const (
	stateFile   = "restream.json"
	historyFile = "restream-history.json"
	historyKept = 300
)

// Module is the restream part of the agent.
type Module struct {
	log    *slog.Logger
	dir    string
	cfg    *media.Config
	audit  *audit.Log
	ctx    context.Context
	cancel context.CancelFunc
	now    func() time.Time

	mu       sync.Mutex
	st       state
	streams  module.Streams
	runners  map[string]*runner       // broadcasts on the air
	closing  map[string]chan struct{} // broadcasts whose connections are still closing
	holders  map[string]*runner       // who is using each destination
	history  []Session
	people   module.People        // the panel's accounts; nil without them
	flows    map[string]*flow     // accounts being connected
	asked    map[string]time.Time // when each platform is asked again
	started  bool
	checking chan struct{} // looks at a channel, two at a time
	frames   frames
	gpu      func() bool
	web      *web
	slates   *slate.Store
	studios  studios
	lic      licensing
	gate     *bond.Gate // streams by several links

	wg     sync.WaitGroup // the clock
	closed sync.WaitGroup // broadcasts closing
}

// Session is a time a broadcast was on, for the history.
type Session struct {
	ID        string    `json:"id"`
	Broadcast string    `json:"broadcast"`
	Owner     string    `json:"owner,omitempty"`
	Name      string    `json:"name"`
	Source    Source    `json:"source"`
	By        string    `json:"by"` // manual or schedule
	From      time.Time `json:"from"`
	To        time.Time `json:"to"`
	// Backup and Lost are the seconds with the backup and with nothing to send; Switches, the times it changed to it.
	Backup   int64 `json:"backup"`
	Lost     int64 `json:"lost"`
	Switches int   `json:"switches"`
	// Peak is the most people that watched at once, all the platforms together.
	Peak    int             `json:"peak"`
	Points  []Point         `json:"points"`
	Targets []SessionTarget `json:"targets"`
	// On says it has not ended.
	On bool `json:"on,omitempty"`
}

// SessionTarget is what a destination got in a session.
type SessionTarget struct {
	Dest     string `json:"dest"`
	Name     string `json:"name"`
	Platform string `json:"platform"`
	Peak     int    `json:"peak"`
	tally
}

func (*Module) Name() string { return "restream" }

// Setup reads the broadcasts and destinations.
func (m *Module) Setup(h *module.Host) error {
	m.log, m.dir, m.cfg, m.audit = h.Log, h.DataDir, h.Media, h.Audit
	m.slates, m.people = h.Slates, h.People
	if m.web == nil {
		m.web = newWeb()
	}
	m.flows, m.asked = map[string]*flow{}, map[string]time.Time{}
	if m.cfg == nil {
		m.cfg = &media.Config{}
	}
	if m.now == nil {
		m.now = time.Now
	}
	m.ctx, m.cancel = context.WithCancel(h.Ctx)
	m.runners, m.closing, m.holders = map[string]*runner{}, map[string]chan struct{}{}, map[string]*runner{}
	m.checking = make(chan struct{}, 2)
	m.st = state{Destinations: []Destination{}, Broadcasts: []Broadcast{}}
	m.history = nil
	m.gpu = sync.OnceValue(m.findGPU)
	m.loadLicense()
	m.gate = &bond.Gate{Limit: m.lic.limit}
	m.cfg.Bonding = m.gate
	if err := m.load(); err != nil {
		return fmt.Errorf("the restream broadcasts cannot be read: %w", err)
	}
	m.adopt()
	if m.people != nil {
		m.people.OnRemove(m.removed)
	}
	return nil
}

// Start puts on the air what was on it, and follows the schedules.
func (m *Module) Start(s module.Streams) error {
	m.mu.Lock()
	m.streams, m.started = s, true
	m.mu.Unlock()
	m.reconcile()
	m.wg.Go(m.tidy)
	m.wg.Go(m.runLicense)
	m.wg.Go(func() { m.each(5*time.Second, m.reconcile) })
	m.wg.Go(func() { m.each(5*time.Second, m.follow) })
	m.wg.Go(func() { m.each(statsEvery, m.sample) })
	return nil
}

// each repeats a task until the module closes.
func (m *Module) each(d time.Duration, task func()) {
	t := time.NewTicker(d)
	defer t.Stop()
	for {
		select {
		case <-t.C:
			task()
		case <-m.ctx.Done():
			return
		}
	}
}

func (m *Module) sample() {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, r := range m.runners {
		r.sample(time.Now())
	}
}

// Close ends every broadcast, telling the platforms. What the operator left on starts again with the agent.
func (m *Module) Close() {
	m.mu.Lock()
	m.started = false
	for id, r := range m.runners {
		r.mu.Lock()
		r.keep = true
		r.mu.Unlock()
		m.stopLocked(id)
	}
	m.mu.Unlock()
	time.AfterFunc(5*time.Second, m.cancel) // whatever is stuck by then is cut
	done := make(chan struct{})
	go func() {
		m.closed.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(6 * time.Second):
	}
	m.cancel()
	m.wg.Wait()
}

func (m *Module) ffmpeg() string {
	if m.cfg.FFmpeg != "" {
		return m.cfg.FFmpeg
	}
	return "ffmpeg"
}

// ---- state ----

func (m *Module) load() error {
	if data, err := os.ReadFile(filepath.Join(m.dir, historyFile)); err == nil {
		_ = json.Unmarshal(data, &m.history) // a broken history is only that
	}
	p := filepath.Join(m.dir, stateFile)
	data, err := os.ReadFile(p)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	st := m.st
	if err := json.Unmarshal(data, &st); err != nil {
		data, berr := os.ReadFile(p + ".bak")
		st = m.st
		if berr != nil || json.Unmarshal(data, &st) != nil {
			return err
		}
		m.log.Warn("the restream file was damaged: the copy of the last start is used", "err", err)
	} else if err := writeFile(p+".bak", data); err != nil {
		m.log.Warn("cannot copy the restream file", "err", err)
	}
	if st.Destinations == nil {
		st.Destinations = []Destination{}
	}
	if st.Broadcasts == nil {
		st.Broadcasts = []Broadcast{}
	}
	if slices.ContainsFunc(st.Destinations, func(d Destination) bool { return len(d.Crosspost) > 0 }) {
		st.Apps.Facebook.Crosspost = true // it was always asked for in the first versions
	}
	m.st = st
	return nil
}

func (m *Module) saveLocked(st state) error {
	data, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	if err := writeFile(filepath.Join(m.dir, stateFile), data); err != nil {
		return err
	}
	m.st = st
	return nil
}

// change edits a copy of the state and keeps it only once it is on disk; then what is on the air follows.
func (m *Module) change(edit func(st *state) error) error {
	m.mu.Lock()
	st := m.st.clone()
	err := edit(&st)
	if err == nil {
		st.settle()
		err = m.saveLocked(st)
	}
	m.mu.Unlock()
	if err == nil {
		m.reconcile()
	}
	return err
}

func (st *state) clone() state {
	out := *st
	out.Destinations, out.Accounts, out.Posts = slices.Clone(st.Destinations), slices.Clone(st.Accounts), slices.Clone(st.Posts)
	out.Studios = slices.Clone(st.Studios)
	out.Broadcasts = make([]Broadcast, len(st.Broadcasts))
	for i, b := range st.Broadcasts {
		b.Targets, b.Schedule = slices.Clone(b.Targets), slices.Clone(b.Schedule)
		out.Broadcasts[i] = b
	}
	return out
}

func (st *state) broadcast(id string) (int, error) {
	i := slices.IndexFunc(st.Broadcasts, func(b Broadcast) bool { return b.ID == id })
	if i < 0 {
		return i, ErrNotFound
	}
	return i, nil
}

func (st *state) destination(id string) (int, error) {
	i := slices.IndexFunc(st.Destinations, func(d Destination) bool { return d.ID == id })
	if i < 0 {
		return i, ErrNotFound
	}
	return i, nil
}

// ---- what is on the air ----

// reconcile starts and stops broadcasts so what goes out is what the operator and the schedules want.
func (m *Module) reconcile() {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.started {
		return
	}
	now := m.now()
	dests := map[string]Destination{}
	for _, d := range m.st.Destinations {
		dests[d.ID] = d
	}
	want := map[string]bool{}
	for _, b := range m.st.Broadcasts {
		if !b.wanted(now) {
			continue
		}
		want[b.ID] = true
		if r := m.runners[b.ID]; r != nil {
			r.update(b, dests)
			continue
		}
		m.startLocked(b, dests)
	}
	for id := range m.runners {
		if !want[id] {
			m.stopLocked(id)
		}
	}
}

func (m *Module) startLocked(b Broadcast, dests map[string]Destination) {
	r := newRunner(b.ID, m.ffmpeg(), m, b, m.now())
	r.ctx, r.cancel = context.WithCancel(m.ctx)
	m.runners[b.ID] = r
	r.update(b, dests)
	var after <-chan struct{}
	if c := m.closing[b.ID]; c != nil {
		after = c
	}
	r.start(after)
	m.note("info", "restream.on", fmt.Sprintf("restream of %s is on (%s)", whose(b.Owner, b.Name), r.by))
}

func (m *Module) stopLocked(id string) {
	r := m.runners[id]
	if r == nil {
		return
	}
	delete(m.runners, id)
	closed := make(chan struct{})
	m.closing[id] = closed
	session := r.session(m.now(), &m.st)
	r.cancel()
	m.closed.Go(func() {
		<-r.done
		m.mu.Lock()
		if m.closing[id] == closed {
			delete(m.closing, id)
		}
		m.mu.Unlock()
		close(closed)
	})
	m.history = append(m.history, session)
	if n := len(m.history) - historyKept; n > 0 {
		m.history = slices.Clone(m.history[n:])
	}
	m.saveHistoryLocked()
	m.note("info", "restream.off", fmt.Sprintf("restream of %s is off", whose(session.Owner, session.Name)))
}

func (m *Module) saveHistoryLocked() {
	data, err := json.Marshal(m.history)
	if err == nil {
		err = writeFile(filepath.Join(m.dir, historyFile), data)
	}
	if err != nil {
		m.log.Warn("cannot save the restream history", "err", err)
	}
}

// whose names a broadcast in the server's history, which every operator reads: by its owner, not by what it is.
func whose(owner, name string) string {
	if owner == "" {
		return strconv.Quote(name)
	}
	return owner
}

func (m *Module) note(level, action, msg string) {
	m.audit.Add(audit.Entry{Kind: audit.KindService, Level: level, Action: action, Message: msg})
}

// hold gives a destination to a broadcast: a platform takes one video per key, and two would throw each other out.
func (m *Module) hold(dest string, who *runner) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if h := m.holders[dest]; h != nil && h != who {
		return false
	}
	m.holders[dest] = who
	return true
}

func (m *Module) free(dest string, who *runner) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.holders[dest] == who {
		delete(m.holders, dest)
	}
}

// open reads a channel of Nodo, or a MediaMTX path.
func (m *Module) open(ctx context.Context, s Source, emit func([]byte)) error {
	if s.Kind == "path" {
		return openPath(ctx, *m.cfg, s.ID, emit)
	}
	m.mu.Lock()
	raw, _ := m.streams.(module.RawStreams)
	m.mu.Unlock()
	if raw == nil {
		return fault{code: codeStopped}
	}
	data, stop, err := raw.OpenTS(s.ID)
	if err != nil {
		return fault{code: codeStopped, detail: err.Error()}
	}
	defer stop()
	for {
		select {
		case b, ok := <-data:
			if !ok {
				return fault{code: codeStopped}
			}
			emit(b)
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

var (
	_ module.Module  = (*Module)(nil)
	_ module.Starter = (*Module)(nil)
	_ module.Closer  = (*Module)(nil)
)
