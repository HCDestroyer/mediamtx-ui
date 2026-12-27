package service

import (
	"context"
	"fmt"
	"log/slog"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"sync"
	"time"

	"nodo/agent/internal/addr"
	"nodo/agent/internal/media"
	"nodo/agent/internal/slate"
	"nodo/agent/internal/stabilizer"
	"nodo/agent/internal/ts"
)

// Persister saves the list of definitions.
type Persister interface {
	Save([]Service) error
}

// View is a definition together with its live status.
type View struct {
	Service Service `json:"service"`
	Status  Status  `json:"status"`
}

type item struct {
	svc Service
	rt  *Runtime
	// Crash bookkeeping, so a service that keeps failing is retried more and more slowly.
	crashes   int
	startedAt time.Time
}

// crashBackoff is the first wait before a crashed service is restarted; it doubles up to a minute.
var crashBackoff = 2 * time.Second

// Manager owns every service of the agent: definitions, persistence and running instances.
type Manager struct {
	ctx   context.Context
	cfg   media.Config
	log   *slog.Logger
	store Persister

	mu    sync.Mutex
	items map[string]*item
	// slates builds the waiting screens; nil disables the feature.
	slates *slate.Store
}

// ErrNotFound is returned for an unknown service id.
var ErrNotFound = fmt.Errorf("service not found")

// ErrExists is returned when creating a service whose id is taken.
var ErrExists = fmt.Errorf("a service with that id already exists")

func NewManager(ctx context.Context, cfg media.Config, log *slog.Logger, store Persister) *Manager {
	return &Manager{ctx: ctx, cfg: cfg, log: log, store: store, items: map[string]*item{}}
}

// SetSlates enables the waiting screen. Call it before Restore.
func (m *Manager) SetSlates(s *slate.Store) { m.slates = s }

// slateSpecLocked is the waiting screen a service has now (nil when it has none).
func (m *Manager) slateSpecLocked(svc Service) *slate.Spec {
	if m.slates == nil {
		return nil
	}
	if sp, ok := slate.Resolve(svc.Slate, m.slates.Default(), svc.Name); ok {
		return &sp
	}
	return nil
}

// ReloadSlates applies a changed default (or a changed picture) to the running services, without restarting any.
func (m *Manager) ReloadSlates() {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, it := range m.items {
		if it.rt != nil {
			_ = it.rt.SetSlate(m.slateSpecLocked(it.svc))
		}
	}
}

// SlateInUse tells whether a picture is used by the slate of any service.
func (m *Manager) SlateInUse(image string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, it := range m.items {
		if it.svc.Slate != nil && it.svc.Slate.Image == image {
			return true
		}
	}
	return false
}

// FileInUse tells which service plays a file of this computer, if any does.
func (m *Manager) FileInUse(path string) (name string, used bool) {
	file := strings.TrimPrefix(filepath.ToSlash(path), "/")
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, it := range m.items {
		for _, in := range it.svc.Inputs {
			a, err := addr.Parse(in.URL)
			if err == nil && a.Scheme == "file" && filepath.ToSlash(filepath.Clean(strings.TrimPrefix(a.Rest, "/"))) == file {
				return it.svc.Name, true
			}
		}
	}
	return "", false
}

// Restore loads saved definitions and starts the enabled ones. A definition that no longer validates
// is kept (stopped) so the user can fix it instead of losing it.
func (m *Manager) Restore(saved []Service) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, svc := range saved {
		svc.Normalize()
		it := &item{svc: svc}
		m.items[svc.ID] = it
		if !svc.Enabled {
			continue
		}
		if err := svc.Validate(m.cfg); err != nil {
			m.log.Warn("saved service is not valid and stays stopped", "service", svc.ID, "error", err)
			continue
		}
		var feed *SlateFeed
		if m.slates != nil {
			feed = &SlateFeed{Store: m.slates, Spec: m.slateSpecLocked(svc)}
		}
		rt, err := StartWithSlate(m.ctx, svc, m.cfg, m.log, feed)
		if err != nil {
			m.log.Warn("cannot start saved service", "service", svc.ID, "error", err)
			continue
		}
		it.rt = rt
	}
}

func (m *Manager) viewLocked(it *item) View {
	st := stoppedStatus(it.svc)
	if it.rt != nil {
		st = it.rt.Status()
	}
	return View{Service: it.svc, Status: st}
}

// List returns every service, ordered by name. The statuses are asked outside the manager's lock and all at once: a
// busy service answers late (up to a second) and must neither hold up the others nor block every other operation.
func (m *Manager) List() []View {
	type snap struct {
		svc Service
		rt  *Runtime
	}
	m.mu.Lock()
	snaps := make([]snap, 0, len(m.items))
	for _, it := range m.items {
		snaps = append(snaps, snap{it.svc, it.rt})
	}
	m.mu.Unlock()
	out := make([]View, len(snaps))
	var wg sync.WaitGroup
	for i, sn := range snaps {
		out[i] = View{Service: sn.svc, Status: stoppedStatus(sn.svc)}
		if sn.rt == nil {
			continue
		}
		wg.Add(1)
		go func(i int, rt *Runtime) {
			defer wg.Done()
			out[i].Status = rt.Status()
		}(i, sn.rt)
	}
	wg.Wait()
	sort.Slice(out, func(i, j int) bool { return out[i].Service.Name < out[j].Service.Name })
	return out
}

func (m *Manager) Get(id string) (View, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	it, ok := m.items[id]
	if !ok {
		return View{}, ErrNotFound
	}
	return m.viewLocked(it), nil
}

// MediaConfig is the media configuration services are validated against.
func (m *Manager) MediaConfig() media.Config { return m.cfg }

// Exists reports whether a service id is in use.
func (m *Manager) Exists(id string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	_, ok := m.items[id]
	return ok
}

// numberTakenLocked returns the service that already uses a channel number, if any.
func (m *Manager) numberTakenLocked(number int, except string) (string, bool) {
	if number == 0 {
		return "", false
	}
	for id, it := range m.items {
		if id != except && it.svc.Number == number {
			return it.svc.Name, true
		}
	}
	return "", false
}

// Create adds a new service.
func (m *Manager) Create(svc Service) (View, error) {
	svc.Normalize()
	if err := svc.Validate(m.cfg); err != nil {
		return View{}, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.items[svc.ID]; ok {
		return View{}, ErrExists
	}
	if name, taken := m.numberTakenLocked(svc.Number, ""); taken {
		return View{}, fmt.Errorf("channel number %d is already used by %q", svc.Number, name)
	}
	if err := m.persistLocked(svc.ID, &svc); err != nil {
		return View{}, err
	}
	it := &item{svc: svc}
	m.items[svc.ID] = it
	if svc.Enabled {
		if err := m.startLocked(it); err != nil {
			return View{}, err
		}
	}
	return m.viewLocked(it), nil
}

// Update replaces a service. Almost any change is applied to the running service without restarting it (see
// reconfigureLocked).
func (m *Manager) Update(svc Service) (View, error) {
	svc.Normalize()
	if err := svc.Validate(m.cfg); err != nil {
		return View{}, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	it, ok := m.items[svc.ID]
	if !ok {
		return View{}, ErrNotFound
	}
	if name, taken := m.numberTakenLocked(svc.Number, svc.ID); taken {
		return View{}, fmt.Errorf("channel number %d is already used by %q", svc.Number, name)
	}
	if err := m.persistLocked(svc.ID, &svc); err != nil {
		return View{}, err
	}
	return m.reconfigureLocked(it, svc)
}

// reconfigureLocked applies a saved definition to an existing item. The running service takes it as it goes, and only the
// inputs and outputs that changed connect again; turning it on or off, passthrough and descrambling restart it. The caller
// has persisted svc.
func (m *Manager) reconfigureLocked(it *item, svc Service) (View, error) {
	old := it.svc
	it.svc = svc

	restart := old.Enabled != svc.Enabled || old.Passthrough != svc.Passthrough || old.Descramble != svc.Descramble || old.Cam != svc.Cam
	if it.rt != nil && !restart {
		restart = it.rt.Reconfigure(svc) != nil // it does not answer: from the beginning
	}
	switch {
	case it.rt != nil && !restart:
		if !reflect.DeepEqual(old.Slate, svc.Slate) || old.Name != svc.Name {
			_ = it.rt.SetSlate(m.slateSpecLocked(svc))
		}
	default:
		if it.rt != nil {
			it.rt.Stop()
			it.rt = nil
		}
		if svc.Enabled {
			if err := m.startLocked(it); err != nil {
				return View{}, err
			}
		}
	}
	return m.viewLocked(it), nil
}

// SetEnabled starts or stops a service and remembers the choice.
func (m *Manager) SetEnabled(id string, enabled bool) (View, error) {
	m.mu.Lock()
	it, ok := m.items[id]
	if !ok {
		m.mu.Unlock()
		return View{}, ErrNotFound
	}
	svc := it.svc
	m.mu.Unlock()
	svc.Enabled = enabled
	return m.Update(svc)
}

// Delete stops and removes a service.
func (m *Manager) Delete(id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	it, ok := m.items[id]
	if !ok {
		return ErrNotFound
	}
	if err := m.persistLocked(id, nil); err != nil {
		return err
	}
	if it.rt != nil {
		it.rt.Stop()
	}
	delete(m.items, id)
	return nil
}

// Switch moves a running service to another input.
func (m *Manager) Switch(id string, input int) error {
	m.mu.Lock()
	it, ok := m.items[id]
	var rt *Runtime
	if ok {
		rt = it.rt
	}
	m.mu.Unlock()
	if !ok {
		return ErrNotFound
	}
	if rt == nil {
		return fmt.Errorf("service is not running")
	}
	return rt.SwitchTo(input)
}

// Release lets the backup policy move a service again after a manual choice of input.
func (m *Manager) Release(id string) error {
	m.mu.Lock()
	it, ok := m.items[id]
	var rt *Runtime
	if ok {
		rt = it.rt
	}
	m.mu.Unlock()
	if !ok {
		return ErrNotFound
	}
	if rt == nil {
		return fmt.Errorf("service is not running")
	}
	return rt.Release()
}

// StopAll ends every running service, for shutdown.
func (m *Manager) StopAll() {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, it := range m.items {
		if it.rt != nil {
			it.rt.Stop()
			it.rt = nil
		}
	}
}

func (m *Manager) startLocked(it *item) error {
	var feed *SlateFeed
	if m.slates != nil {
		feed = &SlateFeed{Store: m.slates, Spec: m.slateSpecLocked(it.svc)}
	}
	rt, err := StartWithSlate(m.ctx, it.svc, m.cfg, m.log, feed)
	if err != nil {
		return err
	}
	it.rt = rt
	it.startedAt = time.Now()
	go m.watch(it.svc.ID, rt)
	return nil
}

// watch restarts a service that stopped by itself because of an internal error. A service stopped on purpose
// (Stop, Update, Delete, shutdown) is left alone.
func (m *Manager) watch(id string, rt *Runtime) {
	<-rt.Done()
	if !rt.crashed.Load() {
		return
	}
	m.mu.Lock()
	it, ok := m.items[id]
	if !ok || it.rt != rt {
		m.mu.Unlock()
		return
	}
	if time.Since(it.startedAt) > time.Minute {
		it.crashes = 0 // it had been healthy: this is a new problem
	}
	delay := min(crashBackoff<<min(it.crashes, 6), time.Minute)
	it.crashes++
	m.mu.Unlock()

	m.log.Warn("restarting a service after an internal error", "service", id, "in", delay)
	select {
	case <-m.ctx.Done():
		return
	case <-time.After(delay):
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if it, ok := m.items[id]; ok && it.rt == rt && it.svc.Enabled {
		it.rt = nil
		if err := m.startLocked(it); err != nil {
			m.log.Error("could not restart the service", "service", id, "error", err)
		}
	}
}

// persistLocked saves the list as it would be after replacing (svc != nil) or removing (svc == nil) one entry.
func (m *Manager) persistLocked(id string, svc *Service) error {
	list := make([]Service, 0, len(m.items)+1)
	for key, it := range m.items {
		if key != id {
			list = append(list, it.svc)
		}
	}
	if svc != nil {
		list = append(list, *svc)
	}
	sort.Slice(list, func(i, j int) bool { return list[i].ID < list[j].ID })
	return m.store.Save(list)
}

// Subscribe attaches an HTTP viewer to a running service.
func (m *Manager) Subscribe(id string) (*Subscription, error) {
	return m.subscribe(id, (*Hub).Subscribe)
}

// SubscribeBacklog attaches an HLS segmenter: it starts with the few seconds the service kept (see Hub.SubscribeBacklog).
func (m *Manager) SubscribeBacklog(id string) (*Subscription, error) {
	return m.subscribe(id, (*Hub).SubscribeBacklog)
}

func (m *Manager) subscribe(id string, with func(*Hub) (*Subscription, bool)) (*Subscription, error) {
	m.mu.Lock()
	it, ok := m.items[id]
	var rt *Runtime
	if ok {
		rt = it.rt
	}
	m.mu.Unlock()
	switch {
	case !ok:
		return nil, ErrNotFound
	case rt == nil:
		return nil, ErrNotRunning
	}
	sub, ok := with(rt.hub)
	if !ok {
		return nil, ErrNotRunning
	}
	return sub, nil
}

// ErrNotRunning is returned when a viewer asks for a service that is stopped.
var ErrNotRunning = fmt.Errorf("the service is not running")

// PlayEntry is a service as HTTP play and its playlist see it.
type PlayEntry struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Running bool   `json:"running"`
	// Number is the channel number, 0 when none.
	Number int `json:"number,omitempty"`
	// Hidden services are excluded from play and from playlists.
	Hidden bool `json:"hidden"`
	// Audio and Subtitles are the languages the output announces, from the service's structure.
	Audio     []string `json:"audio,omitempty"`
	Subtitles []string `json:"subtitles,omitempty"`
}

// outLanguages are the languages of a profile's audio and subtitle streams: the output language when set, else the
// language the stream is chosen by. Streams with none are left out.
func outLanguages(p stabilizer.Profile) (audio, subs []string) {
	for _, s := range p.Streams {
		lang := s.OutLang
		if lang == "" {
			lang = s.Lang
		}
		if lang == "" || lang == stabilizer.LangNone {
			continue
		}
		switch s.Kind {
		case ts.KindAudio:
			audio = append(audio, lang)
		case ts.KindSubtitle:
			subs = append(subs, lang)
		}
	}
	return audio, subs
}

// Guide is what a running service shows now and next, from its source's EIT.
func (m *Manager) Guide(id string) ts.NowNext {
	m.mu.Lock()
	it, ok := m.items[id]
	m.mu.Unlock()
	if !ok || it.rt == nil {
		return ts.NowNext{}
	}
	return it.rt.Guide()
}

// Schedule is the days ahead of a running service, from its source's EIT schedule.
func (m *Manager) Schedule(id string) []ts.Event {
	m.mu.Lock()
	it, ok := m.items[id]
	m.mu.Unlock()
	if !ok || it.rt == nil {
		return nil
	}
	return it.rt.Schedule()
}

// PlayEntries lists the services: numbered ones first by number, then the rest by name.
func (m *Manager) PlayEntries() []PlayEntry {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]PlayEntry, 0, len(m.items))
	for _, it := range m.items {
		e := PlayEntry{ID: it.svc.ID, Name: it.svc.Name, Number: it.svc.Number, Running: it.rt != nil, Hidden: it.svc.NoPlay}
		e.Audio, e.Subtitles = outLanguages(it.svc.Profile)
		out = append(out, e)
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if (a.Number > 0) != (b.Number > 0) {
			return a.Number > 0
		}
		if a.Number != b.Number {
			return a.Number < b.Number
		}
		return a.Name < b.Name
	})
	return out
}
