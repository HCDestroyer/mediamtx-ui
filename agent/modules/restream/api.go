package restream

import (
	"cmp"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"
	"time"

	"nodo/agent/internal/httpx"
	"nodo/agent/internal/module"
)

const bodyMax = 64 << 10

// Routes adds the API. Every route is for operators, also to read: a stream key is money to whoever finds it.
func (m *Module) Routes(r module.Router) {
	const base = "/api/v1/restream"
	r.Mux.HandleFunc("GET "+base, r.Operator(m.overview))
	r.Mux.HandleFunc("GET "+base+"/sources", r.Operator(m.sources))
	r.Mux.HandleFunc("POST "+base+"/check", r.Operator(m.postCheck))
	r.Mux.HandleFunc("GET "+base+"/history", r.Operator(m.getHistory))
	r.Mux.HandleFunc("POST "+base+"/destinations", r.Operator(m.postDestination))
	r.Mux.HandleFunc("PUT "+base+"/destinations/{id}", r.Operator(m.putDestination))
	r.Mux.HandleFunc("DELETE "+base+"/destinations/{id}", r.Operator(m.deleteDestination))
	r.Mux.HandleFunc("PUT "+base+"/destinations/{id}/people", r.Operator(m.putPeople))
	r.Mux.HandleFunc("POST "+base+"/broadcasts", r.Operator(m.postBroadcast))
	r.Mux.HandleFunc("PUT "+base+"/broadcasts/{id}", r.Operator(m.putBroadcast))
	r.Mux.HandleFunc("DELETE "+base+"/broadcasts/{id}", r.Operator(m.deleteBroadcast))
	r.Mux.HandleFunc("POST "+base+"/broadcasts/{id}/start", r.Operator(m.startBroadcast))
	r.Mux.HandleFunc("POST "+base+"/broadcasts/{id}/stop", r.Operator(m.stopBroadcast))
	r.Mux.HandleFunc("PUT "+base+"/broadcasts/{id}/targets/{dest}", r.Operator(m.putTarget))
	r.Mux.HandleFunc("GET "+base+"/broadcasts/{id}/picture", r.Operator(m.getPicture))
	r.Mux.HandleFunc("GET "+base+"/broadcasts/{id}/stats", r.Operator(m.getStats))
	m.accountRoutes(r, base)
	m.licenseRoutes(r, base)
	m.studioRoutes(r, base)
}

func fail(w http.ResponseWriter, err error) {
	var f fault
	switch {
	case errors.Is(err, ErrInvalid):
		httpx.WriteError(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, errNobody):
		httpx.WriteError(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, ErrNotFound):
		httpx.WriteError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, ErrInUse):
		httpx.WriteError(w, http.StatusConflict, err.Error())
	case errors.As(err, &f):
		httpx.WriteJSON(w, http.StatusBadGateway, map[string]string{"error": f.Error(), "code": f.code})
	default:
		httpx.WriteError(w, http.StatusInternalServerError, err.Error())
	}
}

// ---- views ----

// DestinationView is a destination without its secrets.
type DestinationView struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Platform string `json:"platform"`
	URL      string `json:"url"`
	// HasKey says whether a key is stored; KeyHint is its end, to tell two apart.
	HasKey  bool   `json:"hasKey"`
	KeyHint string `json:"keyHint,omitempty"`
	// UsedBy are the broadcasts that have it in their list, of those the reader may see; Others, how many more.
	UsedBy []string `json:"usedBy"`
	Others int      `json:"others,omitempty"`
	// Owner is whose it is, when it is lent to the reader; Shared, for its owner, who else may use it.
	Owner  string   `json:"owner,omitempty"`
	Shared []string `json:"shared,omitempty"`
	// Account is the connected account it publishes with, and Crosspost the other pages that show it.
	Account   string      `json:"account,omitempty"`
	Crosspost []CrossPage `json:"crosspost,omitempty"`
}

// BroadcastView is a broadcast and how it is doing.
type BroadcastView struct {
	Broadcast
	Status Status `json:"status"`
}

// Status is how a broadcast is doing.
type Status struct {
	State string     `json:"state"`
	By    string     `json:"by,omitempty"`    // manual or schedule
	Since *time.Time `json:"since,omitempty"` // on since
	Until *time.Time `json:"until,omitempty"` // when the schedule ends it
	Next  *time.Time `json:"next,omitempty"`  // when the schedule starts it
	// Skipped says the operator stopped the slot in progress.
	Skipped bool `json:"skipped,omitempty"`
	// From is what is playing: main, spare or clip.
	From  string `json:"from,omitempty"`
	Media *Media `json:"media,omitempty"`
	Error string `json:"error,omitempty"` // of the channel
	// Detail is the technical reason, for whoever gives support.
	Detail  string                `json:"detail,omitempty"`
	Outputs []OutputView          `json:"outputs"`
	Targets map[string]TargetView `json:"targets"`
}

// OutputView is one of the qualities a broadcast is prepared in.
type OutputView struct {
	Plan     Plan     `json:"plan"`
	Live     bool     `json:"live"`
	Kbps     int      `json:"kbps,omitempty"`
	Keyframe float64  `json:"keyframe,omitempty"` // seconds between keyframes
	Slow     bool     `json:"slow,omitempty"`     // the server cannot convert it in time
	NoGPU    bool     `json:"noGpu,omitempty"`    // the card failed: the processor converts
	Error    string   `json:"error,omitempty"`
	Detail   string   `json:"detail,omitempty"`
	Targets  []string `json:"targets"`
}

// TargetView is how a destination is doing: the connection, and what the platform says when its account is connected.
type TargetView struct {
	PushView
	Look *Look `json:"look,omitempty"`
}

// view is a destination as a person sees it: of one that is lent to them, not where it sends.
func (st *state) view(d Destination, who person) DestinationView {
	v := DestinationView{ID: d.ID, Name: d.Name, Platform: d.Platform, URL: d.publicURL(), HasKey: d.Key != "", UsedBy: []string{},
		Account: d.Account, Crosspost: d.Crosspost, Shared: d.Shared}
	if d.Owner != who.name {
		v.URL, v.Owner, v.Shared = "", d.Owner, nil
	} else if len(d.Key) >= 12 {
		v.KeyHint = d.Key[len(d.Key)-4:]
	}
	for _, b := range st.Broadcasts {
		switch {
		case !slices.ContainsFunc(b.Targets, func(t Target) bool { return t.ID == d.ID }):
		case st.handles(b, who.name):
			v.UsedBy = append(v.UsedBy, b.ID)
		default:
			v.Others++
		}
	}
	return v
}

func (m *Module) statusLocked(b Broadcast, now time.Time) Status {
	s := Status{State: stateOff, Outputs: []OutputView{}, Targets: map[string]TargetView{}}
	end, in := slotNow(b.Schedule, now)
	if next, ok := nextSlot(b.Schedule, now); ok {
		s.Next = &next
	}
	r := m.runners[b.ID]
	if r == nil {
		s.Skipped = in
		return s
	}
	if in && !b.Live {
		s.Until = &end
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	began, wall := r.began, time.Now()
	s.State, s.By, s.Since, s.From, s.Media = stateStarting, r.by, &began, r.from, r.media
	s.Error, s.Detail = r.fault.code, r.fault.detail
	for _, q := range slices.SortedFunc(maps.Keys(r.quals), func(a, b Quality) int { return cmp.Compare(fmt.Sprint(a), fmt.Sprint(b)) }) {
		rd := r.quals[q]
		o := OutputView{Targets: []string{}}
		rd.mu.Lock()
		if rd.plan != nil {
			o.Plan = *rd.plan
		}
		o.Live, o.Slow, o.NoGPU = rd.live(), wall.Sub(rd.slowAt) < time.Minute, rd.noGPU
		o.Error, o.Detail = rd.fault.code, rd.fault.detail
		rd.mu.Unlock()
		if o.Live {
			o.Kbps, o.Keyframe = rd.fan.state(wall)
			s.State = stateLive
		}
		for _, t := range b.Targets {
			if p := r.pushers[t.ID]; p != nil && p.fan == rd.fan {
				o.Targets = append(o.Targets, t.ID)
			}
		}
		s.Outputs = append(s.Outputs, o)
	}
	switch broken := slices.ContainsFunc(s.Outputs, func(o OutputView) bool { return o.Error != "" }); {
	case s.State == stateLive && (r.from == fromSpare || r.from == fromClip):
		s.State = stateBackup
	case s.State != stateLive && (s.Error != "" || broken), s.Error != "":
		s.State = stateFailing
	}
	for id, p := range r.pushers {
		t := TargetView{PushView: p.snapshot(wall)}
		if l, ok := r.looks[id]; ok {
			t.Look = &l
		}
		s.Targets[id] = t
	}
	return s
}

// viewLocked is a broadcast as a person sees it: with its owner, when it is another.
func (m *Module) viewLocked(b Broadcast, who person) BroadcastView {
	v := BroadcastView{Broadcast: b, Status: m.statusLocked(b, m.now())}
	if b.Owner == who.name {
		v.Owner = ""
	}
	return v
}

func (m *Module) broadcastView(id string) (BroadcastView, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	i, err := m.st.broadcast(id)
	if err != nil {
		return BroadcastView{}, err
	}
	b := m.st.Broadcasts[i]
	return BroadcastView{Broadcast: b, Status: m.statusLocked(b, m.now())}, nil
}

func (m *Module) overview(w http.ResponseWriter, r *http.Request) {
	gpu, who := m.gpu(), m.me(r)
	m.mu.Lock()
	now := m.now()
	bs, ds := make([]BroadcastView, 0, len(m.st.Broadcasts)), make([]DestinationView, 0, len(m.st.Destinations))
	for _, b := range m.st.Broadcasts {
		if m.st.handles(b, who.name) {
			bs = append(bs, m.viewLocked(b, who))
		}
	}
	for _, d := range m.st.Destinations {
		if d.usableBy(who.name) {
			ds = append(ds, m.st.view(d, who))
		}
	}
	foreign := m.foreignLocked(who)
	m.mu.Unlock()
	accounts := m.accountsView(who)
	_, offset := now.Zone()
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"broadcasts": bs, "destinations": ds, "accounts": accounts, "foreign": foreign, "gpu": gpu, "now": now, "utcOffset": offset})
}

// sources lists the channels of Nodo that can be sent.
func (m *Module) sources(w http.ResponseWriter, _ *http.Request) {
	type item struct {
		ID      string `json:"id"`
		Name    string `json:"name"`
		Running bool   `json:"running"`
		Signal  bool   `json:"signal"`
	}
	m.mu.Lock()
	s := m.streams
	m.mu.Unlock()
	out := []item{}
	if s != nil {
		up := map[string]bool{}
		if g, ok := s.(module.SignalSource); ok {
			up = g.Signals()
		}
		for _, c := range s.Channels() {
			out = append(out, item{c.ID, c.Name, c.Running, up[c.ID]})
		}
	}
	clips := []string{}
	if m.slates != nil {
		clips = append(clips, m.slates.Images()...)
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"clips": clips, "services": out, "paths": m.cfg.MediaMTXRTSP != ""})
}

func (m *Module) postCheck(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Source  Source  `json:"source"`
		Quality Quality `json:"quality"`
	}
	if !httpx.DecodeBodyMax(w, r, &in, bodyMax) {
		return
	}
	b := Broadcast{Name: "check", Source: in.Source, Quality: in.Quality}
	if err := b.clean(nil); err != nil {
		fail(w, err)
		return
	}
	c, err := m.check(r.Context(), b.Source, b.Quality)
	if err != nil {
		fail(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, c)
}

// getHistory gives the sessions of whoever asks, and those that only went to destinations they may use.
func (m *Module) getHistory(w http.ResponseWriter, r *http.Request) {
	list, who := []Session{}, m.me(r)
	m.mu.Lock()
	for _, r := range m.runners {
		s := r.session(m.now(), &m.st)
		s.On = true
		list = append(list, s)
	}
	may := m.st.usable(who.name)
	hidden := func(s Session) bool {
		return s.Owner != who.name && (len(s.Targets) == 0 || slices.ContainsFunc(s.Targets, func(t SessionTarget) bool { return !may(t.Dest) }))
	}
	list, old := slices.DeleteFunc(list, hidden), slices.DeleteFunc(slices.Clone(m.history), hidden)
	m.mu.Unlock()
	slices.SortFunc(list, func(a, b Session) int { return b.From.Compare(a.From) })
	slices.Reverse(old)
	list = append(list, old...)
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"sessions": list})
}

// getStats gives the last two hours of a broadcast that is on.
func (m *Module) getStats(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if err := m.runs(m.me(r), id); err != nil {
		fail(w, err)
		return
	}
	m.mu.Lock()
	run := m.runners[id]
	m.mu.Unlock()
	points := []Point{}
	if run != nil {
		run.mu.Lock()
		points = append(points, run.stats.recent...)
		run.mu.Unlock()
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"points": points, "every": int(statsEvery.Seconds())})
}

func (m *Module) getPicture(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if err := m.runs(m.me(r), id); err != nil {
		fail(w, err)
		return
	}
	data := m.picture(r.Context(), id)
	w.Header().Set("Cache-Control", "no-store")
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"contentType": "image/jpeg", "data": data}) // in base64: the panel asks with its token
}

// ---- destinations ----

func (m *Module) postDestination(w http.ResponseWriter, r *http.Request) {
	var d Destination
	if !httpx.DecodeBodyMax(w, r, &d, bodyMax) {
		return
	}
	who := m.me(r)
	d.ID, d.Stream, d.Owner, d.Shared = randomID(), "", who.name, nil
	err := d.clean()
	if err == nil {
		err = m.change(func(st *state) error {
			if err := st.linked(&d); err != nil {
				return err
			}
			if len(st.Destinations) >= maxDestinations {
				return invalid("there are already %d destinations", maxDestinations)
			}
			st.Destinations = append(st.Destinations, d)
			return nil
		})
	}
	m.answerDestination(w, http.StatusCreated, d.ID, who, err)
}

// putDestination changes a destination. What is hidden from the panel and comes back as it was shown stays as it is.
func (m *Module) putDestination(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Destination
		Key *string `json:"key"`
	}
	if !httpx.DecodeBodyMax(w, r, &in, bodyMax) {
		return
	}
	id, who := r.PathValue("id"), m.me(r)
	err := m.change(func(st *state) error {
		i, err := st.destinationOf(id, who)
		if err != nil {
			return err
		}
		old := st.Destinations[i]
		d, err := old.with(in.Destination, in.Key)
		if err != nil {
			return err
		}
		if err := st.linked(&d); err != nil {
			return err
		}
		st.Destinations[i] = d
		return nil
	})
	m.answerDestination(w, http.StatusOK, id, who, err)
}

// with is the destination changed: what is hidden and comes back as it was shown, or no key, stays as it is.
func (d Destination) with(n Destination, key *string) (Destination, error) {
	n.ID, n.Key, n.Stream, n.Owner, n.Shared = d.ID, d.Key, "", d.Owner, d.Shared
	if n.Account != "" && n.Account == d.Account {
		n.Stream = d.Stream
	}
	if key != nil {
		n.Key = *key
	}
	if strings.TrimSpace(n.URL) == d.publicURL() {
		n.URL = d.URL
	} else if strings.Contains(n.URL, "="+hidden) || strings.Contains(n.URL, hidden+"@") {
		return n, invalid("write the whole address: its hidden part is not kept when the rest changes")
	}
	return n, n.clean()
}

// linked checks the account of a destination, of the same person, whose platform is the account's.
func (st *state) linked(d *Destination) error {
	if d.Account == "" {
		return nil
	}
	a, ok := st.account(d.Account)
	if !ok || a.Owner != d.Owner {
		return invalid("that account is no longer connected")
	}
	d.Platform = a.Platform
	if a.Platform != platformFacebook {
		d.Crosspost = nil
	}
	return nil
}

func (m *Module) answerDestination(w http.ResponseWriter, code int, id string, who person, err error) {
	if err != nil {
		fail(w, err)
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	i, err := m.st.destination(id)
	if err != nil {
		fail(w, err)
		return
	}
	httpx.WriteJSON(w, code, m.st.view(m.st.Destinations[i], who))
}

func (m *Module) deleteDestination(w http.ResponseWriter, r *http.Request) {
	id, who := r.PathValue("id"), m.me(r)
	err := m.change(func(st *state) error {
		i, err := st.destination(id)
		if err == nil && st.Destinations[i].Owner != who.name && !who.admin {
			err = ErrNotFound
		}
		if err == nil {
			err = m.dropDestination(st, id, who)
		}
		return err
	})
	if err != nil {
		fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// dropDestination takes a destination out of everywhere. One that is on the air stays until it is turned off, unless
// whoever asks cannot do that because the broadcast is of another. It is called by change, that holds m.mu.
func (m *Module) dropDestination(st *state, id string, who person) error {
	i, err := st.destination(id)
	if err != nil {
		return err
	}
	if h, on := m.holders[id]; on {
		if _, err := st.broadcastOf(h.id, who); err == nil {
			return ErrInUse
		}
	}
	st.Destinations = slices.Delete(st.Destinations, i, i+1) // settle takes it out of the broadcasts
	return nil
}

// ---- broadcasts ----

func (st *state) known(id string) bool {
	_, err := st.destination(id)
	return err == nil
}

func (m *Module) answerBroadcast(w http.ResponseWriter, code int, id string, who person, err error) {
	if err != nil {
		fail(w, err)
		return
	}
	m.mu.Lock()
	i, err := m.st.broadcastOf(id, who)
	var v BroadcastView
	if err == nil {
		v = m.viewLocked(m.st.Broadcasts[i], who)
	}
	m.mu.Unlock()
	if err != nil {
		fail(w, err)
		return
	}
	httpx.WriteJSON(w, code, v)
}

func (m *Module) postBroadcast(w http.ResponseWriter, r *http.Request) {
	var b Broadcast
	if !httpx.DecodeBodyMax(w, r, &b, bodyMax) {
		return
	}
	who := m.me(r)
	b.ID, b.Owner, b.SkipUntil = randomID(), who.name, nil // Live may come on: «crear y emitir»
	err := m.change(func(st *state) error {
		if len(st.Broadcasts) >= maxBroadcasts {
			return invalid("there are already %d broadcasts", maxBroadcasts)
		}
		if err := b.clean(st.usable(who.name)); err != nil {
			return err
		}
		st.Broadcasts = append(st.Broadcasts, b)
		return nil
	})
	m.answerBroadcast(w, http.StatusCreated, b.ID, who, err)
}

func (m *Module) putBroadcast(w http.ResponseWriter, r *http.Request) {
	var b Broadcast
	if !httpx.DecodeBodyMax(w, r, &b, bodyMax) {
		return
	}
	id, who := r.PathValue("id"), m.me(r)
	err := m.change(func(st *state) error {
		i, err := st.broadcastOf(id, who)
		if err != nil {
			return err
		}
		old := st.Broadcasts[i]
		b.ID, b.Owner, b.Live, b.SkipUntil = id, old.Owner, old.Live, old.SkipUntil // start and stop have their own requests
		if err := b.clean(st.usable(who.name, old.Owner)); err != nil {
			return err
		}
		st.Broadcasts[i] = b
		return nil
	})
	m.askNow(id) // a new title goes to the platforms now
	m.answerBroadcast(w, http.StatusOK, id, who, err)
}

func (m *Module) deleteBroadcast(w http.ResponseWriter, r *http.Request) {
	id, who := r.PathValue("id"), m.me(r)
	err := m.change(func(st *state) error {
		i, err := st.broadcast(id)
		if err == nil && !who.admin {
			i, err = st.broadcastOf(id, who)
		}
		if err == nil {
			st.Broadcasts = slices.Delete(st.Broadcasts, i, i+1) // settle disconnects its studios
		}
		return err
	})
	if err != nil {
		fail(w, err)
		return
	}
	m.frames.forget(id)
	w.WriteHeader(http.StatusNoContent)
}

func (m *Module) startBroadcast(w http.ResponseWriter, r *http.Request) {
	id, who := r.PathValue("id"), m.me(r)
	err := m.runs(who, id)
	if err == nil {
		err = m.goLive(id)
	}
	m.answerBroadcast(w, http.StatusOK, id, who, err)
}

// stopBroadcast also lets an administrator stop the broadcast of another: the server and its connection are theirs.
func (m *Module) stopBroadcast(w http.ResponseWriter, r *http.Request) {
	id, who := r.PathValue("id"), m.me(r)
	err := m.runs(who, id)
	foreign := err != nil && who.admin
	if err == nil || foreign {
		err = m.goOff(id)
	}
	if foreign && err == nil {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	m.answerBroadcast(w, http.StatusOK, id, who, err)
}

func (m *Module) goLive(id string) error {
	return m.change(func(st *state) error {
		i, err := st.broadcast(id)
		if err != nil {
			return err
		}
		b := &st.Broadcasts[i]
		if !slices.ContainsFunc(b.Targets, func(t Target) bool { return !t.Off }) {
			return invalid("turn on at least one destination")
		}
		now := m.now()
		if _, in := slotNow(b.Schedule, now); in && b.SkipUntil != nil && now.Before(*b.SkipUntil) {
			b.SkipUntil = nil // back to its schedule, which will end it
			return nil
		}
		b.Live, b.SkipUntil = true, nil
		return nil
	})
}

func (m *Module) goOff(id string) error {
	return m.change(func(st *state) error {
		i, err := st.broadcast(id)
		if err != nil {
			return err
		}
		b := &st.Broadcasts[i]
		b.Live, b.SkipUntil = false, nil
		if end, in := slotNow(b.Schedule, m.now()); in {
			b.SkipUntil = &end
		}
		return nil
	})
}

// putTarget turns one destination of a broadcast on or off, also while it is on the air.
func (m *Module) putTarget(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Off bool `json:"off"`
	}
	if !httpx.DecodeBodyMax(w, r, &in, bodyMax) {
		return
	}
	id, dest, who := r.PathValue("id"), r.PathValue("dest"), m.me(r)
	err := m.change(func(st *state) error {
		i, err := st.broadcastOf(id, who)
		if err != nil {
			return err
		}
		j := slices.IndexFunc(st.Broadcasts[i].Targets, func(t Target) bool { return t.ID == dest })
		if j < 0 {
			return ErrNotFound
		}
		st.Broadcasts[i].Targets[j].Off = in.Off
		return nil
	})
	m.answerBroadcast(w, http.StatusOK, id, who, err)
}
