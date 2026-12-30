package restream

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"nodo/agent/internal/addr"
	"nodo/agent/internal/audit"
	"nodo/agent/internal/auth"
	"nodo/agent/internal/httpx"
	"nodo/agent/internal/module"
)

// A studio (Nodo Estudio, on the computer of whoever makes the program) handles one broadcast from there: its title, which
// destinations are on, starting and stopping it. The panel gives a code that lasts ten minutes and works once; the studio
// changes it for a key of its own that opens nothing else, and that the panel can take away. It never gets the keys of
// the platforms. It may also add places of its own to the broadcast, by their address and their key. Whoever signs in
// from the studio with their account of the panel gets a key for all of their broadcasts (studio_whole.go).

// Studio is a program that handles a broadcast.
type Studio struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Broadcast string    `json:"broadcast"`
	Hash      string    `json:"hash"` // SHA-256 of its key
	Since     time.Time `json:"since"`
	By        string    `json:"by,omitempty"` // the person of the panel who connected it: it can do what they can
	// Whole is a studio whose person signed in from it: it goes from one of their broadcasts to another.
	Whole bool `json:"whole,omitempty"`
}

const (
	codeFor     = 10 * time.Minute
	codeLetters = "ABCDEFGHJKMNPQRSTUVWXYZ23456789" // 31: none is taken for another
	codeLength  = 8
	maxStudios  = 50
	maxTries    = 10 // wrong codes or keys an address may try in a minute
	allTries    = 60 // and all of them together
)

type pairing struct {
	broadcast string
	by        string
	until     time.Time
}

// studios is what is not kept on disk.
type studios struct {
	mu    sync.Mutex
	codes map[string]pairing
	seen  map[string]time.Time
	tries map[string]int
	from  time.Time // of the minute being counted
}

func newCode() string {
	out := make([]byte, 0, codeLength)
	b := make([]byte, 1)
	for len(out) < codeLength {
		_, _ = rand.Read(b)
		if n := len(codeLetters); int(b[0]) < 256/n*n {
			out = append(out, codeLetters[int(b[0])%n])
		}
	}
	return string(out)
}

func hashOf(key string) string {
	h := sha256.Sum256([]byte(key))
	return hex.EncodeToString(h[:])
}

func who(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	return auth.NetKey(host)
}

// blocked says whether an address has to wait; wrong counts one more failure of it.
func (s *studios) blocked(ip string, now time.Time) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if now.Sub(s.from) >= time.Minute || now.Before(s.from) {
		s.from, s.tries = now, map[string]int{}
	}
	return s.tries[ip] >= maxTries || s.tries[""] >= allTries
}

func (s *studios) wrong(ip string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.tries == nil {
		s.tries = map[string]int{}
	}
	s.tries[ip]++
	s.tries[""]++
}

func (m *Module) studioRoutes(r module.Router, base string) {
	r.Mux.HandleFunc("GET "+base+"/studios", r.Operator(m.getStudios))
	r.Mux.HandleFunc("POST "+base+"/studios", r.Operator(m.postStudio))
	r.Mux.HandleFunc("POST "+base+"/broadcasts/{id}/studios", r.Operator(m.postStudioCode))
	r.Mux.HandleFunc("DELETE "+base+"/studios/{id}", r.Operator(m.deleteStudio))
	// These are for the studio itself, which has no account of the panel.
	const own = "/api/v1/studio"
	r.Mux.HandleFunc("POST "+own+"/pair", m.pairStudio)
	r.Mux.HandleFunc("GET "+own, m.asStudio(func(w http.ResponseWriter, _ *http.Request, s Studio) { m.answerStudio(w, s, nil) }))
	r.Mux.HandleFunc("PUT "+own, m.asStudio(m.putStudio))
	r.Mux.HandleFunc("POST "+own+"/targets", m.asStudio(m.postStudioTarget))
	r.Mux.HandleFunc("PUT "+own+"/targets/{id}", m.asStudio(m.putStudioTarget))
	r.Mux.HandleFunc("DELETE "+own+"/targets/{id}", m.asStudio(m.deleteStudioTarget))
	r.Mux.HandleFunc("POST "+own+"/clip", m.asStudio(m.postStudioClip))
	r.Mux.HandleFunc("POST "+own+"/use", m.asWhole(m.useBroadcast))
	r.Mux.HandleFunc("POST "+own+"/broadcasts", m.asWhole(m.addBroadcast))
	r.Mux.HandleFunc("DELETE "+own, m.asStudio(func(w http.ResponseWriter, _ *http.Request, s Studio) {
		if err := m.dropStudio(s.ID); err != nil {
			fail(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	r.Mux.HandleFunc("POST "+own+"/start", m.asStudio(func(w http.ResponseWriter, r *http.Request, s Studio) {
		err := m.goLive(s.Broadcast)
		m.studioDid(r, s, "restream.studio.start", "started the broadcast", err)
		m.answerStudio(w, s, err)
	}))
	r.Mux.HandleFunc("POST "+own+"/stop", m.asStudio(func(w http.ResponseWriter, r *http.Request, s Studio) {
		err := m.goOff(s.Broadcast)
		m.studioDid(r, s, "restream.studio.stop", "stopped the broadcast", err)
		m.answerStudio(w, s, err)
	}))
}

// studioDid writes in the history what a studio did, as what is done in the panel.
func (m *Module) studioDid(r *http.Request, s Studio, action, what string, err error) {
	if err == nil {
		m.audit.Add(audit.Entry{Kind: audit.KindChange, Actor: "studio: " + s.Name, IP: who(r), Action: action, Message: "the studio " + s.Name + " " + what})
	}
}

// ---- the panel ----

type studioView struct {
	ID        string     `json:"id"`
	Name      string     `json:"name"`
	Broadcast string     `json:"broadcast"`
	Since     time.Time  `json:"since"`
	Seen      *time.Time `json:"seen,omitempty"`
	Whole     bool       `json:"whole,omitempty"`
}

func (m *Module) getStudios(w http.ResponseWriter, r *http.Request) {
	who := m.me(r)
	m.mu.Lock()
	list := slices.DeleteFunc(slices.Clone(m.st.Studios), func(s Studio) bool { return !m.st.seesStudio(s, who) })
	m.mu.Unlock()
	out := make([]studioView, 0, len(list))
	m.studios.mu.Lock()
	for _, s := range list {
		v := studioView{ID: s.ID, Name: s.Name, Broadcast: s.Broadcast, Since: s.Since, Whole: s.Whole}
		if at, ok := m.studios.seen[s.ID]; ok {
			v.Seen = &at
		}
		out = append(out, v)
	}
	m.studios.mu.Unlock()
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"studios": out})
}

// postStudioCode makes the code to connect a studio to a broadcast.
func (m *Module) postStudioCode(w http.ResponseWriter, r *http.Request) {
	id, who := r.PathValue("id"), m.me(r)
	if err := m.runs(who, id); err != nil {
		fail(w, err)
		return
	}
	now := time.Now()
	p := pairing{broadcast: id, by: who.name, until: now.Add(codeFor)}
	code := newCode()
	m.studios.mu.Lock()
	for c, old := range m.studios.codes { // a new code takes the place of the last one
		if old.broadcast == id || now.After(old.until) {
			delete(m.studios.codes, c)
		}
	}
	if m.studios.codes == nil {
		m.studios.codes = map[string]pairing{}
	}
	m.studios.codes[code] = p
	m.studios.mu.Unlock()
	httpx.WriteJSON(w, http.StatusCreated, map[string]any{"code": code, "until": p.until})
}

func (m *Module) dropStudio(id string) error {
	return m.change(func(st *state) error {
		n := len(st.Studios)
		if st.Studios = slices.DeleteFunc(st.Studios, func(s Studio) bool { return s.ID == id }); len(st.Studios) == n {
			return ErrNotFound
		}
		return nil
	})
}

func (m *Module) deleteStudio(w http.ResponseWriter, r *http.Request) {
	id, who := r.PathValue("id"), m.me(r)
	m.mu.Lock()
	i := slices.IndexFunc(m.st.Studios, func(s Studio) bool { return s.ID == id })
	var err error
	if i < 0 || !m.st.seesStudio(m.st.Studios[i], who) {
		err = ErrNotFound
	}
	m.mu.Unlock()
	if err == nil {
		err = m.dropStudio(id)
	}
	if err != nil {
		fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ---- the studio ----

// pairStudio changes a code for a key.
func (m *Module) pairStudio(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Code string `json:"code"`
		Name string `json:"name"`
	}
	if !httpx.DecodeBodyMax(w, r, &in, 4<<10) {
		return
	}
	now, ip := time.Now(), who(r)
	if m.studios.blocked(ip, now) {
		httpx.WriteError(w, http.StatusTooManyRequests, "too many wrong codes: wait a minute")
		return
	}
	name, err := cleanName(in.Name)
	if err != nil {
		name = "Nodo Estudio"
	}
	code := strings.ToUpper(strings.NewReplacer("-", "", " ", "").Replace(in.Code))
	m.studios.mu.Lock()
	p, ok := m.studios.codes[code]
	delete(m.studios.codes, code) // it works once
	m.studios.mu.Unlock()
	if !ok || now.After(p.until) {
		m.studios.wrong(ip)
		httpx.WriteError(w, http.StatusForbidden, "the code is not valid: it may have expired")
		return
	}
	m.newStudio(w, r, Studio{Name: name, Broadcast: p.broadcast, By: p.by})
}

// newStudio keeps a studio and gives its key, that is not seen again.
func (m *Module) newStudio(w http.ResponseWriter, r *http.Request, s Studio) {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	key := hex.EncodeToString(b)
	s.ID, s.Hash, s.Since = randomID(), hashOf(key), time.Now()
	err := m.change(func(st *state) error {
		if _, err := st.broadcastOf(s.Broadcast, person{name: s.By}); err != nil && (s.Broadcast != "" || !s.Whole) {
			return err
		}
		if s.Whole { // the same computer signs in again: the key it had is of no use
			st.Studios = slices.DeleteFunc(st.Studios, func(x Studio) bool { return x.Whole && x.By == s.By && x.Name == s.Name })
		}
		if len(st.Studios) >= maxStudios {
			return invalid("there are already %d studios", maxStudios)
		}
		st.Studios = append(st.Studios, s)
		return nil
	})
	if err != nil {
		fail(w, err)
		return
	}
	m.studioDid(r, s, "restream.studio.pair", "was connected", nil)
	v, err := m.studioState(s)
	if err != nil {
		fail(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, map[string]any{"key": key, "studio": v})
}

// asStudio lets in whoever has the key of a studio.
func (m *Module) asStudio(next func(http.ResponseWriter, *http.Request, Studio)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		now, ip := time.Now(), who(r)
		if m.studios.blocked(ip, now) {
			httpx.WriteError(w, http.StatusTooManyRequests, "too many wrong keys: wait a minute")
			return
		}
		key, _ := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		hash := hashOf(key)
		var s Studio
		m.mu.Lock()
		for _, x := range m.st.Studios {
			if subtle.ConstantTimeCompare([]byte(x.Hash), []byte(hash)) == 1 {
				s = x
			}
		}
		m.mu.Unlock()
		if s.ID != "" && !m.mayRun(s.By) { // the account was disabled, or its role is another now
			httpx.WriteError(w, http.StatusUnauthorized, "whoever connected this studio can no longer run broadcasts")
			return
		}
		if s.ID == "" {
			m.studios.wrong(ip)
			httpx.WriteError(w, http.StatusUnauthorized, "this studio is not connected")
			return
		}
		m.studios.mu.Lock()
		if m.studios.seen == nil {
			m.studios.seen = map[string]time.Time{}
		}
		m.studios.seen[s.ID] = now
		m.studios.mu.Unlock()
		next(w, r, s)
	}
}

// studioTarget is a destination as a studio sees it.
type studioTarget struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Platform string `json:"platform"`
	Off      bool   `json:"off,omitempty"`
	// Words says that the platform takes the title from here, because its account is connected.
	Words   bool     `json:"words,omitempty"`
	Title   string   `json:"title,omitempty"`   // its own, when it is not the broadcast's
	Quality *Quality `json:"quality,omitempty"` // the same
	State   string   `json:"state,omitempty"`
	Error   string   `json:"error,omitempty"`
	Viewers int      `json:"viewers,omitempty"`
	Counted bool     `json:"counted,omitempty"` // the platform says how many watch
	Watch   string   `json:"watch,omitempty"`
	// Own says that the studio may change it; then it also sees its address, without what is secret in it.
	Own    bool   `json:"own,omitempty"`
	URL    string `json:"url,omitempty"`
	HasKey bool   `json:"hasKey,omitempty"`
}

// studioState is everything a studio knows of its broadcast.
type studioState struct {
	Name        string         `json:"name"`
	Title       string         `json:"title"`
	Description string         `json:"description"`
	State       string         `json:"state"`
	Since       *time.Time     `json:"since,omitempty"`
	From        string         `json:"from,omitempty"` // main, spare or clip
	Error       string         `json:"error,omitempty"`
	Targets     []studioTarget `json:"targets"`
	// Receive are the addresses where the channel of the broadcast waits for a sender, with {host} in the place of the
	// server's, the ones for several links first.
	Receive []string `json:"receive"`
	// Links says whether another stream may come in by several links now.
	Links bool `json:"links"`
	// Edit says that this server lets a studio change what follows: the first ones did not.
	Edit    bool    `json:"edit"`
	ID      string  `json:"id"` // "" while a whole studio has not chosen a broadcast
	Quality Quality `json:"quality"`
	Privacy string  `json:"privacy,omitempty"`
	Clip    string  `json:"clip,omitempty"` // what plays without a signal, as in Backup
	Text    string  `json:"text,omitempty"`
	// What a whole studio may choose from.
	Whole      bool           `json:"whole,omitempty"`
	Broadcasts []studioOther  `json:"broadcasts,omitempty"`
	Saved      []studioTarget `json:"saved,omitempty"`    // destinations of its person that are not in this broadcast
	Channels   []studioOther  `json:"channels,omitempty"` // the ones that wait for a sender
}

func (m *Module) studioState(s Studio) (studioState, error) {
	if s.Whole && s.Broadcast == "" {
		out := studioState{Targets: []studioTarget{}, Receive: []string{}, State: stateOff, Edit: true}
		m.wholeState(s, &out)
		return out, nil
	}
	v, err := m.broadcastView(s.Broadcast)
	if err != nil {
		return studioState{}, err
	}
	out := studioState{Edit: true, ID: v.ID, Quality: v.Quality, Privacy: v.Privacy, Clip: v.Backup.Clip, Text: v.Backup.Text,
		Name: v.Name, Title: v.Title, Description: v.Description, State: v.Status.State, Since: v.Status.Since,
		From: v.Status.From, Error: v.Status.Error, Targets: []studioTarget{}, Receive: []string{}}
	m.mu.Lock()
	streams := m.streams
	for _, t := range v.Targets {
		i, err := m.st.destination(t.ID)
		if err != nil {
			continue
		}
		d := m.st.Destinations[i]
		x := studioTarget{ID: t.ID, Name: d.Name, Platform: d.Platform, Off: t.Off, Words: d.Account != "", Title: t.Title, Quality: t.Quality}
		if m.st.studioOwns(s, d) {
			x.Own, x.URL, x.HasKey = true, d.publicURL(), d.Key != ""
		}
		if tv, ok := v.Status.Targets[t.ID]; ok {
			x.State, x.Error = tv.State, tv.Error
			if tv.Look != nil {
				x.Viewers, x.Counted, x.Watch = tv.Look.Viewers, tv.Look.Error == "", tv.Look.Watch
			}
		}
		out.Targets = append(out.Targets, x)
	}
	m.mu.Unlock()
	if v.Source.Kind == "service" {
		out.Receive = receives(streams, v.Source.ID)
	}
	used, _ := m.gate.Use()
	limit := m.lic.limit()
	out.Links = limit < 0 || used < limit
	if s.Whole {
		m.wholeState(s, &out)
	}
	return out, nil
}

// receives are the addresses where a channel waits for a sender.
func receives(streams module.Streams, id string) []string {
	out := []string{}
	in, ok := streams.(module.InputSource)
	if !ok {
		return out
	}
	for _, u := range in.Inputs(id) {
		if a := senderAddress(u); a != "" {
			out = append(out, a)
		}
	}
	slices.SortStableFunc(out, func(a, b string) int { return rank(a) - rank(b) })
	return out
}

func rank(u string) int {
	return slices.Index([]string{"srtla", "srt", "rtmp"}, u[:strings.Index(u, ":")])
}

// senderAddress is where a sender goes to reach an input that waits for one; "" for any other input.
func senderAddress(input string) string {
	a, err := addr.Parse(input)
	if err != nil {
		return ""
	}
	host, path, _ := strings.Cut(a.Rest, "/")
	at, port, err := net.SplitHostPort(host)
	if err != nil {
		return ""
	}
	o := a.Options
	waits := o["mode"] == "listener" || o["mode"] != "caller" && (at == "" || at == "@" || at == "0.0.0.0")
	q := url.Values{}
	for _, k := range []string{"streamid", "passphrase"} {
		if o[k] != "" {
			q.Set(k, o[k])
		}
	}
	latency, _ := strconv.Atoi(o["latency"])
	switch {
	case a.Scheme == "srtla":
		if latency == 0 {
			latency = 2000
		}
	case a.Scheme == "srt" && waits:
		if latency == 0 {
			latency = 120
		}
	case a.Scheme == "rtmp" && waits && strings.Contains(path, "/"):
		return "rtmp://{host}:" + port + "/" + path
	default:
		return ""
	}
	q.Set("latency", strconv.Itoa(latency))
	return a.Scheme + "://{host}:" + port + "?" + q.Encode()
}

func (m *Module) answerStudio(w http.ResponseWriter, s Studio, err error) {
	var v studioState
	if err == nil {
		v, err = m.studioState(s)
	}
	if err != nil {
		fail(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, v)
}
