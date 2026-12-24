package radio

import (
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"nodo/agent/internal/httpx"
	"nodo/agent/internal/module"
)

// reserved are paths of the radio port that cannot be a station.
var reserved = map[string]bool{"admin": true, "admin.cgi": true, "status-json.xsl": true, "status.json": true, "escuchar": true}

func (m *Module) routes(r module.Router) {
	const base = "/api/v1/radio"
	r.Mux.HandleFunc("GET "+base+"/settings", r.Operator(m.getSettings))
	r.Mux.HandleFunc("PUT "+base+"/settings", r.Admin(m.putSettings))
	r.Mux.HandleFunc("GET "+base+"/stations", r.Operator(m.listStations))
	r.Mux.HandleFunc("POST "+base+"/stations", r.Operator(m.postStation))
	r.Mux.HandleFunc("PUT "+base+"/stations/{id}", r.Operator(m.putStation))
	r.Mux.HandleFunc("DELETE "+base+"/stations/{id}", r.Operator(m.deleteStation))
	r.Mux.HandleFunc("POST "+base+"/stations/{id}/kick", r.Operator(m.kickSource))
	r.Mux.HandleFunc("POST "+base+"/stations/{id}/rekey", r.Operator(m.rekeyStation))
	r.Mux.HandleFunc("GET "+base+"/stations/{id}/listeners", r.Operator(m.listListeners))
	r.Mux.HandleFunc("PUT "+base+"/stations/{id}/hold", r.Operator(m.putHold))
	r.Mux.HandleFunc("DELETE "+base+"/stations/{id}/hold", r.Operator(m.deleteHold))
	m.recordRoutes(r, base)
	m.statsRoutes(r, base)
	m.pageRoutes(r, base)
	m.licenseRoutes(r, base)
}

func fail(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, ErrInvalid):
		httpx.WriteError(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, ErrNotFound):
		httpx.WriteError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, ErrLicense):
		httpx.WriteError(w, http.StatusForbidden, err.Error())
	default:
		httpx.WriteError(w, http.StatusInternalServerError, err.Error())
	}
}

// ---- settings ----

type settingsView struct {
	Settings
	// Listening is the radio port's addresses; Error why it could not open.
	Listening []string `json:"listening"`
	// SRT is the SRT port's address (UDP); empty when it is off or could not open.
	SRT   string `json:"srt,omitempty"`
	Error string `json:"error,omitempty"`
	// Transcode says whether FFmpeg is there for the outputs.
	Transcode bool `json:"transcode"`
}

func (m *Module) settingsViewLocked() settingsView {
	_, ffErr := exec.LookPath(m.ffmpeg)
	v := settingsView{Settings: m.st.Settings, Listening: []string{}, Error: m.srvErr, Transcode: ffErr == nil}
	if m.srv != nil {
		a, sc := m.srv.addrs()
		v.Listening = append(v.Listening, a)
		if sc != "" {
			v.Listening = append(v.Listening, sc)
		}
		v.SRT = m.srv.srtAddr()
	}
	return v
}

func (m *Module) getSettings(w http.ResponseWriter, _ *http.Request) {
	m.mu.Lock()
	defer m.mu.Unlock()
	httpx.WriteJSON(w, http.StatusOK, m.settingsViewLocked())
}

func (m *Module) putSettings(w http.ResponseWriter, r *http.Request) {
	s := defaultSettings()
	if !httpx.DecodeBodyMax(w, r, &s, 4<<10) {
		return
	}
	if err := cleanSettings(&s); err != nil {
		fail(w, err)
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	ports := s.Port != m.st.Settings.Port || s.shoutcastPort() != m.st.Settings.shoutcastPort()
	m.st.Settings = s
	if err := m.save(); err != nil {
		fail(w, err)
		return
	}
	if ports || m.srv == nil {
		m.restartLocked()
	}
	httpx.WriteJSON(w, http.StatusOK, m.settingsViewLocked())
}

func cleanSettings(s *Settings) error {
	if s.Port < 1 || s.Port > 65535 {
		return fmt.Errorf("%w: the radio port is 1 to 65535", ErrInvalid)
	}
	if s.ShoutcastPort < -1 || s.ShoutcastPort > 65535 || (s.ShoutcastPort > 0 && s.ShoutcastPort == s.Port) ||
		s.shoutcastPort() > 65535 {
		return fmt.Errorf("%w: the SHOUTcast port is another port, 0 (the radio port + 1) or -1 (off)", ErrInvalid)
	}
	if s.BurstMs < 0 || s.BurstMs > 30000 {
		return fmt.Errorf("%w: the burst is 0 to 30000 ms", ErrInvalid)
	}
	if s.MetaInt != 0 && (s.MetaInt < 1024 || s.MetaInt > 65536) {
		return fmt.Errorf("%w: the title interval is 1024 to 65536 bytes, or 0 for none", ErrInvalid)
	}
	if s.MaxListeners < 0 {
		return fmt.Errorf("%w: the listener limit is 0 (none) or more", ErrInvalid)
	}
	if s.SRTPort < 0 || s.SRTPort > 65535 {
		return fmt.Errorf("%w: the SRT port is 1 to 65535, or 0 (off)", ErrInvalid)
	}
	s.PublicURL = strings.TrimRight(strings.TrimSpace(s.PublicURL), "/")
	if s.PublicURL != "" && !strings.HasPrefix(s.PublicURL, "http://") && !strings.HasPrefix(s.PublicURL, "https://") {
		return fmt.Errorf("%w: the public address is http(s)://<host>[:port]", ErrInvalid)
	}
	return nil
}

// ---- stations ----

// sourceView is a connected source of a station.
type sourceView struct {
	Input    string    `json:"input"`
	Name     string    `json:"name"`
	Addr     string    `json:"addr,omitempty"`
	Agent    string    `json:"agent,omitempty"`
	Since    time.Time `json:"since"`
	Bytes    uint64    `json:"bytes"`
	Alive    bool      `json:"alive"` // sending audio now
	OnAir    bool      `json:"onAir"`
	Hold     bool      `json:"hold,omitempty"`
	Format   Format    `json:"format,omitempty"`
	Kbps     int       `json:"kbps,omitempty"`
	Title    string    `json:"title,omitempty"`
	Priority int       `json:"priority"`
	// Silent: quiet for longer than the station allows, since SilentSince. Checked: its format is read for silence.
	Silent      bool      `json:"silent,omitempty"`
	SilentSince time.Time `json:"silentSince,omitzero"`
	Checked     bool      `json:"checked,omitempty"`
}

// liveView is the live state of a station.
type liveView struct {
	OnAir       bool         `json:"onAir"`
	Input       string       `json:"input,omitempty"` // input on the air; "hold" for the waiting audio
	Since       time.Time    `json:"since,omitempty"`
	Title       string       `json:"title,omitempty"`
	Format      Format       `json:"format,omitempty"`
	ContentType string       `json:"contentType,omitempty"`
	Kbps        int          `json:"kbps,omitempty"`
	Rate        int          `json:"rate,omitempty"`
	Listeners   int          `json:"listeners"`
	Peak        int          `json:"peak"`
	Sessions    uint64       `json:"sessions"`
	BytesOut    uint64       `json:"bytesOut"`
	Switches    uint64       `json:"switches"`
	Sources     []sourceView `json:"sources"`
}

func (m *mount) view() liveView {
	now := time.Now()
	m.mu.RLock()
	defer m.mu.RUnlock()
	v := liveView{OnAir: m.active != nil, Title: m.title, Format: m.format, ContentType: m.ctype, Kbps: m.kbps, Rate: m.rate,
		Listeners: len(m.listeners), Peak: m.peak, Sessions: m.sessions, BytesOut: m.bytesOut.Load(), Switches: m.switches,
		Sources: []sourceView{}}
	if m.active != nil {
		v.Since = m.onAirAt
		v.Input = m.active.input
		if m.active.hold {
			v.Input = "hold"
		}
	}
	for _, f := range m.feeders {
		v.Sources = append(v.Sources, sourceView{Input: f.input, Name: f.name, Addr: f.addr, Agent: f.agent, Since: f.since,
			Bytes: f.bytes.Load(), Alive: f.alive(now), OnAir: f == m.active, Hold: f.hold, Format: f.format, Kbps: f.kbps,
			Title: f.title, Priority: f.priority, Silent: f.silent, Checked: f.checked})
		if f.silent {
			v.Sources[len(v.Sources)-1].SilentSince = f.soundAt
		}
	}
	return v
}

type stationView struct {
	Station
	Live liveView `json:"live"`
	// Links is how the relays ("in/<input>"), forwards ("fw/<forward>") and outputs ("out/<output>") are doing.
	Links map[string]linkState `json:"links,omitempty"`
	// OutputsLive is what each running output serves, by its mount point.
	OutputsLive map[string]liveView `json:"outputsLive,omitempty"`
	// ListenPath is where listeners play the station on the radio port; OutputPaths the same for each output.
	ListenPath  string            `json:"listenPath"`
	OutputPaths map[string]string `json:"outputPaths,omitempty"`
	// PagePath is the station's public page on the radio port; empty when it is off.
	PagePath string `json:"pagePath,omitempty"`
	// Recording is how the recording of the air is doing; absent when it is off.
	Recording *recordState `json:"recording,omitempty"`
}

// viewOf is a station with its live state and its listeners' addresses.
func (m *Module) viewOf(s Station) stationView {
	v := stationView{Station: s, Live: liveView{Sources: []sourceView{}}, ListenPath: listenPath(s)}
	if _, mt, ok := m.lookup(s.ID); ok {
		v.Live = mt.view()
	}
	if s.Page.On && !s.Disabled {
		v.PagePath = pagePrefix + s.ID
	}
	v.Links = m.linkStates(s.ID)
	v.Recording = m.recordState(s.ID)
	for _, o := range s.Outputs {
		if v.OutputPaths == nil {
			v.OutputPaths = map[string]string{}
		}
		v.OutputPaths[o.ID] = outputPath(s, o)
		if _, mt, ok := m.lookup(o.ID); ok {
			if v.OutputsLive == nil {
				v.OutputsLive = map[string]liveView{}
			}
			v.OutputsLive[o.ID] = mt.view()
		}
	}
	return v
}

func (m *Module) listStations(w http.ResponseWriter, _ *http.Request) {
	out := []stationView{}
	for _, s := range m.stationsSorted() {
		out = append(out, m.viewOf(s))
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

// newPassword is a source password that is easy to type into an encoder.
func newPassword() string {
	const alphabet = "abcdefghijkmnpqrstuvwxyzACDEFGHJKLMNPQRTUVWXY34679"
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	for i := range b {
		b[i] = alphabet[int(b[i])%len(alphabet)]
	}
	return string(b)
}

// cleanStationLocked checks a station and fills what the operator may leave out (input ids and passwords).
func (m *Module) cleanStationLocked(s *Station) error {
	s.ID = strings.TrimSpace(s.ID)
	low := strings.ToLower(s.ID)
	if !mountRe.MatchString(s.ID) || reserved[low] || strings.HasSuffix(low, ".m3u") || strings.HasSuffix(low, ".pls") || strings.HasSuffix(low, ".m3u8") {
		return fmt.Errorf("%w: the mount point is letters, digits, '.', '_' or '-' (up to 64), e.g. live or stream.mp3", ErrInvalid)
	}
	s.Name = strings.TrimSpace(s.Name)
	if s.Name == "" || len(s.Name) > 100 {
		return fmt.Errorf("%w: the station needs a name (up to 100 characters)", ErrInvalid)
	}
	if len(s.Description) > 500 || len(s.Genre) > 100 || len(s.URL) > 300 || len(s.HoldTitle) > 200 {
		return fmt.Errorf("%w: a text is too long", ErrInvalid)
	}
	if s.MaxListeners < 0 {
		return fmt.Errorf("%w: the listener limit is 0 (none) or more", ErrInvalid)
	}
	if s.SilenceSec != 0 && (s.SilenceSec < silenceMin || s.SilenceSec > silenceMax) {
		return fmt.Errorf("%w: the silence wait is 0 (off) or %d to %d seconds", ErrInvalid, silenceMin, silenceMax)
	}
	if len(s.Inputs) == 0 {
		s.Inputs = []Input{{ID: "main", Name: "Estudio", Priority: 0}}
	}
	if len(s.Inputs) > 20 {
		return fmt.Errorf("%w: a station has up to 20 inputs", ErrInvalid)
	}
	ids := map[string]bool{}
	for i := range s.Inputs {
		in := &s.Inputs[i]
		in.ID, in.Name = strings.TrimSpace(in.ID), strings.TrimSpace(in.Name)
		if in.ID == "" {
			in.ID = fmt.Sprintf("in%d", i+1)
		}
		if !inputRe.MatchString(in.ID) || ids[in.ID] || in.ID == "hold" {
			return fmt.Errorf("%w: input ids are unique letters, digits, '_' or '-'", ErrInvalid)
		}
		ids[in.ID] = true
		if len(in.Name) > 100 {
			return fmt.Errorf("%w: an input name is up to 100 characters", ErrInvalid)
		}
		if in.Priority < -1000 || in.Priority > 1000 {
			return fmt.Errorf("%w: a priority is -1000 to 1000", ErrInvalid)
		}
		in.URL = strings.TrimSpace(in.URL)
		if in.URL != "" {
			if !validLinkURL(in.URL, false) {
				return fmt.Errorf("%w: a relay is an http(s):// stream address", ErrInvalid)
			}
			in.Password = ""
			continue
		}
		if in.Password == "" {
			in.Password = newPassword()
		}
		if len(in.Password) < 8 || len(in.Password) > 100 || strings.ContainsAny(in.Password, ":\r\n") {
			return fmt.Errorf("%w: a source password is 8 to 100 characters, without ':'", ErrInvalid)
		}
	}
	if err := errors.Join(cleanForwards(s.Forwards), cleanRecording(&s.Record), cleanPage(&s.Page)); err != nil {
		return err
	}
	if err := m.cleanOutputsLocked(s); err != nil {
		return err
	}
	// SHOUTcast v1 sources send only a password, so every password is unique on the server.
	seen := map[string]bool{}
	for _, in := range s.Inputs {
		if in.URL != "" {
			continue
		}
		if seen[in.Password] {
			return fmt.Errorf("%w: two inputs have the same password", ErrInvalid)
		}
		seen[in.Password] = true
	}
	for _, o := range m.st.Stations {
		if o.ID == s.ID {
			continue
		}
		for _, in := range o.Inputs {
			if in.URL == "" && seen[in.Password] {
				return fmt.Errorf("%w: another station uses that password", ErrInvalid)
			}
		}
	}
	return nil
}

func (m *Module) postStation(w http.ResponseWriter, r *http.Request) {
	var s Station
	if !httpx.DecodeBody(w, r, &s) {
		return
	}
	s.Hold, s.Page.Logo = "", ""
	freshKeys(&s)
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.cleanStationLocked(&s); err != nil {
		fail(w, err)
		return
	}
	for _, o := range m.st.Stations {
		if strings.EqualFold(o.ID, s.ID) {
			fail(w, fmt.Errorf("%w: that mount point exists", ErrInvalid))
			return
		}
	}
	if err := errors.Join(m.allowStationLocked(), m.allowOutputsLocked(s)); err != nil {
		fail(w, err)
		return
	}
	m.st.Stations = append(m.st.Stations, s)
	if err := m.save(); err != nil {
		fail(w, err)
		return
	}
	m.openLocked(s)
	httpx.WriteJSON(w, http.StatusCreated, s)
}

func (m *Module) putStation(w http.ResponseWriter, r *http.Request) {
	var s Station
	if !httpx.DecodeBody(w, r, &s) {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	i, old := m.stationLocked(r.PathValue("id"))
	if old == nil {
		fail(w, ErrNotFound)
		return
	}
	s.ID, s.Hold, s.Page.Logo = old.ID, old.Hold, old.Page.Logo
	keepKeys(&s, *old)
	if err := m.cleanStationLocked(&s); err != nil {
		fail(w, err)
		return
	}
	if err := m.allowOutputsLocked(s); err != nil {
		fail(w, err)
		return
	}
	prev := *old
	m.st.Stations[i] = s
	if err := m.save(); err != nil {
		m.st.Stations[i] = prev
		fail(w, err)
		return
	}
	mt := m.mounts[s.ID]
	switch {
	case s.Disabled:
		m.closeLocked(s.ID)
	case mt == nil:
		m.openLocked(s)
	default:
		mt.setDefaultTitle(holdTitle(s))
		mt.updateInputs(s.Inputs)
		mt.setSilence(time.Duration(s.SilenceSec) * time.Second)
		m.syncLinksLocked(s, mt)
		m.syncOutputsLocked(s, mt)
		m.syncRecordLocked(s, mt)
	}
	httpx.WriteJSON(w, http.StatusOK, s)
}

// updateInputs applies edited inputs to the connected sources: a removed input or a new password disconnects them,
// a new priority applies at once.
func (m *mount) updateInputs(inputs []Input) {
	byID := map[string]Input{}
	for _, in := range inputs {
		byID[in.ID] = in
	}
	m.mu.Lock()
	var kicks []func()
	for _, f := range m.feeders {
		if f.hold {
			continue
		}
		in, ok := byID[f.input]
		if !ok || in.Password != f.password {
			if f.kick != nil {
				kicks = append(kicks, f.kick)
			}
			continue
		}
		f.priority = in.Priority
		if in.Name != "" {
			f.name = in.Name
		}
	}
	m.pickLocked(time.Now())
	m.mu.Unlock()
	for _, k := range kicks {
		k()
	}
}

func (m *Module) deleteStation(w http.ResponseWriter, r *http.Request) {
	m.mu.Lock()
	defer m.mu.Unlock()
	i, s := m.stationLocked(r.PathValue("id"))
	if s == nil {
		fail(w, ErrNotFound)
		return
	}
	id := s.ID
	m.st.Stations = append(m.st.Stations[:i], m.st.Stations[i+1:]...)
	if err := m.save(); err != nil {
		fail(w, err)
		return
	}
	m.closeLocked(id)
	_ = os.Remove(m.holdPath(id))
	_ = os.Remove(m.logoPath(id))
	if err := os.RemoveAll(m.recordPath(id)); err != nil {
		m.log.Warn("cannot delete the station's recordings", "station", id, "err", err)
	}
	m.forgetStats(id)
	w.WriteHeader(http.StatusNoContent)
}

func (m *Module) kickSource(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Input string `json:"input"`
	}
	if r.ContentLength != 0 && !httpx.DecodeBody(w, r, &body) {
		return
	}
	_, mt, ok := m.lookup(r.PathValue("id"))
	if !ok {
		fail(w, ErrNotFound)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]int{"kicked": mt.kick(body.Input)})
}

type listenerView struct {
	Addr  string    `json:"addr"`
	Agent string    `json:"agent,omitempty"`
	Since time.Time `json:"since"`
	Bytes uint64    `json:"bytes"`
	Skips int64     `json:"skips,omitempty"`
}

func (m *Module) listListeners(w http.ResponseWriter, r *http.Request) {
	_, mt, ok := m.lookup(r.PathValue("id"))
	if !ok {
		fail(w, ErrNotFound)
		return
	}
	mt.mu.RLock()
	out := make([]listenerView, 0, len(mt.listeners))
	for l := range mt.listeners {
		out = append(out, listenerView{Addr: l.addr, Agent: l.agent, Since: l.since, Bytes: l.bytes.Load(), Skips: l.skips.Load()})
	}
	mt.mu.RUnlock()
	httpx.WriteJSON(w, http.StatusOK, out)
}

// putHold takes the waiting audio as {"name": "espera.mp3", "data": "<base64>"}, like the panel's other uploads.
func (m *Module) putHold(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name string `json:"name"`
		Data string `json:"data"`
	}
	if !httpx.DecodeBodyMax(w, r, &body, holdMax/3*4+4096) {
		return
	}
	data, err := base64.StdEncoding.DecodeString(body.Data)
	if err != nil {
		fail(w, fmt.Errorf("%w: the file is not base64", ErrInvalid))
		return
	}
	if len(data) > holdMax {
		fail(w, fmt.Errorf("%w: the waiting audio is up to %d MiB", ErrInvalid, holdMax>>20))
		return
	}
	tr, err := parseTrack(data)
	if err != nil {
		fail(w, err)
		return
	}
	name := strings.TrimSpace(body.Name)
	if name == "" || len(name) > 200 {
		name = "audio"
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	i, s := m.stationLocked(r.PathValue("id"))
	if s == nil {
		fail(w, ErrNotFound)
		return
	}
	if err := os.MkdirAll(filepath.Join(m.dir, holdDir), 0o755); err != nil {
		fail(w, err)
		return
	}
	p := m.holdPath(s.ID)
	if err := os.WriteFile(p+".tmp", data, 0o644); err != nil {
		fail(w, err)
		return
	}
	if err := os.Rename(p+".tmp", p); err != nil {
		fail(w, err)
		return
	}
	m.st.Stations[i].Hold = name
	if err := m.save(); err != nil {
		fail(w, err)
		return
	}
	if mt := m.mounts[s.ID]; mt != nil {
		m.startHoldLocked(m.st.Stations[i], mt)
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"hold": name, "seconds": tr.total.Seconds(), "format": tr.b.format})
}

func (m *Module) deleteHold(w http.ResponseWriter, r *http.Request) {
	m.mu.Lock()
	defer m.mu.Unlock()
	i, s := m.stationLocked(r.PathValue("id"))
	if s == nil {
		fail(w, ErrNotFound)
		return
	}
	m.st.Stations[i].Hold = ""
	if err := m.save(); err != nil {
		fail(w, err)
		return
	}
	if cancel := m.holds[s.ID]; cancel != nil {
		cancel()
		delete(m.holds, s.ID)
	}
	_ = os.Remove(m.holdPath(s.ID))
	w.WriteHeader(http.StatusNoContent)
}

// validLinkURL checks a relay's or a forward's address: http(s)://host[:port]/path; a forward needs the mount's path.
func validLinkURL(raw string, needPath bool) bool {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || len(raw) > 500 {
		return false
	}
	return !needPath || (u.Path != "" && u.Path != "/")
}

func cleanForwards(fws []Forward) error {
	if len(fws) > maxForwards {
		return fmt.Errorf("%w: up to %d forwards", ErrInvalid, maxForwards)
	}
	ids := map[string]bool{}
	for i := range fws {
		fw := &fws[i]
		fw.ID, fw.Name, fw.URL, fw.User = strings.TrimSpace(fw.ID), strings.TrimSpace(fw.Name), strings.TrimSpace(fw.URL), strings.TrimSpace(fw.User)
		if fw.ID == "" {
			fw.ID = fmt.Sprintf("fw%d", i+1)
		}
		if !inputRe.MatchString(fw.ID) || ids[fw.ID] {
			return fmt.Errorf("%w: forward ids are unique letters, digits, '_' or '-'", ErrInvalid)
		}
		ids[fw.ID] = true
		if !validLinkURL(fw.URL, true) {
			return fmt.Errorf("%w: a forward goes to http(s)://host:port/mount", ErrInvalid)
		}
		if fw.Password == "" || len(fw.Password) > 200 || strings.ContainsAny(fw.Password, "\r\n") || len(fw.Name) > 100 ||
			len(fw.User) > 100 || strings.ContainsAny(fw.User, ":\r\n") {
			return fmt.Errorf("%w: a forward needs the destination's password (and a user without ':')", ErrInvalid)
		}
	}
	return nil
}
