// Package radio is Nodo Radio: stations that studios and booths broadcast to with the Icecast or SHOUTcast source
// protocols (ZaraRadio, BUTT, RadioBOSS, Mixxx, Nodo Radio Encoder) and that listeners, TuneIn and directories play
// as Icecast streams. Plan in .claude/plan/nodo-radio.md.
//
// A station has inputs, each with its own password and priority: the base studio, a booth that goes over it, a
// backup encoder. The live input with the highest priority is on the air; when it stops, the next one takes over
// without the listeners noticing, and with none the station plays its waiting audio in a loop. Audio is never
// decoded: the stream is cut into frames (MP3, AAC ADTS, Ogg pages) so every listener starts on a whole frame and
// the play time of the ring is known.
//
// The radio port (default 8000, SHOUTcast v1 sources on the next one) is separate from the panel's; the panel's API
// is under /api/v1/radio.
package radio

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"sync"
	"time"

	"nodo/agent/internal/audit"
	"nodo/agent/internal/module"
)

func init() { module.Register(&Module{}) }

const (
	stateFile = "radio.json"
	holdDir   = "radio-hold"
	holdMax   = 20 << 20
)

var (
	// mountRe is a station's mount point (its path on the radio port), e.g. "live" or "stream.mp3".
	mountRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)
	inputRe = regexp.MustCompile(`^[A-Za-z0-9_-]{1,40}$`)
	// ErrInvalid is a request the operator can fix.
	ErrInvalid = errors.New("invalid")
	// ErrNotFound is a station or input that does not exist.
	ErrNotFound = errors.New("not found")
)

// Settings are the radio port's.
type Settings struct {
	// Port is the radio port: Icecast sources, listeners, playlists and status.
	Port int `json:"port"`
	// ShoutcastPort takes SHOUTcast v1 sources; 0 means Port+1, -1 turns it off.
	ShoutcastPort int `json:"shoutcastPort"`
	// BurstMs is how much audio a new listener gets at once so the player starts at once; 0 is the lowest delay.
	BurstMs int `json:"burstMs"`
	// MetaInt is the bytes between ICY titles for listeners that ask for them.
	MetaInt int `json:"metaInt"`
	// MaxListeners on the whole server; 0 is no limit.
	MaxListeners int `json:"maxListeners"`
	// SRTPort takes booths that send MPEG-TS over SRT (UDP); 0 turns it off.
	SRTPort int `json:"srtPort"`
	// PublicURL is how listeners reach the radio port (http://radio.example:8000), for playlists and the status;
	// empty uses the address the request came to.
	PublicURL string `json:"publicUrl,omitempty"`
}

func defaultSettings() Settings {
	return Settings{Port: 8000, BurstMs: 2000, MetaInt: 16000, SRTPort: 8890}
}

func (s Settings) shoutcastPort() int {
	switch {
	case s.ShoutcastPort < 0:
		return 0
	case s.ShoutcastPort == 0:
		return s.Port + 1
	}
	return s.ShoutcastPort
}

// Input is a studio, booth or encoder that may broadcast to a station.
type Input struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Password string `json:"password"`
	// Priority: the live input with the highest one is on the air; a booth over the base studio has a higher one.
	Priority int `json:"priority"`
	// URL makes the input a relay: the station pulls this stream (http(s)) instead of waiting for a source. It has
	// no password.
	URL string `json:"url,omitempty"`
}

// Station is a radio station: one mount point.
type Station struct {
	ID          string `json:"id"` // the mount point
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Genre       string `json:"genre,omitempty"`
	URL         string `json:"url,omitempty"`
	Public      bool   `json:"public,omitempty"` // may be listed in directories, the status page and the index
	// Key makes the listeners' address /<name>-<key> (listenurl.go); the server makes it.
	Key string `json:"key,omitempty"`
	// ShortURL also takes listeners at /<mount point>, which anyone can guess.
	ShortURL bool    `json:"shortUrl,omitempty"`
	Disabled bool    `json:"disabled,omitempty"`
	Inputs   []Input `json:"inputs"`
	// MaxListeners of this station; 0 is no limit.
	MaxListeners int `json:"maxListeners,omitempty"`
	// Hold is the name of the uploaded waiting audio (radio-hold/<id>); empty when there is none.
	Hold string `json:"hold,omitempty"`
	// HoldTitle is the title listeners see while the waiting audio plays; empty uses the station's name.
	HoldTitle string `json:"holdTitle,omitempty"`
	// SilenceSec is how long an input may send silence (MP3 under about −60 dBFS, AAC with nothing coded) before
	// the next one in priority, or the waiting audio, takes the air; 0 is off.
	SilenceSec int `json:"silenceSec,omitempty"`
	// Forwards push what is on the air to other Icecast servers.
	Forwards []Forward `json:"forwards,omitempty"`
	// Outputs are transcoded versions of the station, each on its own mount point.
	Outputs []Output `json:"outputs,omitempty"`
	// Record writes what is on the air to files of one hour.
	Record Recording `json:"record,omitzero"`
	// Page is the station's public page (page.go).
	Page Page `json:"page,omitzero"`
}

// Limits of SilenceSec.
const (
	silenceMin = 5
	silenceMax = 3600
)

type state struct {
	Settings Settings  `json:"settings"`
	Stations []Station `json:"stations"`
}

// Module is the radio module.
type Module struct {
	log *slog.Logger
	dir string
	ctx context.Context

	mu     sync.Mutex
	st     state
	mounts map[string]*mount
	holds  map[string]context.CancelFunc
	srv    *server
	srvErr string
	// addr builds the listen address of a port; tests listen on 127.0.0.1:0.
	addr func(port int) string

	fails   map[string]*authFail
	failsMu sync.Mutex

	cancel     context.CancelFunc
	tickerDone chan struct{}
	audit      *audit.Log       // the agent's history: inputs that go silent
	links      map[string]*link // relays, forwards and outputs, by relayKey, forwardKey and outputKey; guarded by mu
	// outputs is the station of each running output, by the output's mount point; guarded by mu.
	outputs map[string]string
	ffmpeg  string // FFmpeg's binary, for the outputs
	lic     licenseState

	stats     statsKeeper
	statsDone chan struct{}

	recs map[string]*recorder // by station; guarded by mu
	// recBlock is the clock block of a recording's file, one hour, recRetry the wait after a failed write and
	// recFree the free space of a path's disk; tests change them.
	recBlock time.Duration
	recRetry time.Duration
	recFree  func(path string) (uint64, bool)
	recKey   []byte // signs the recordings' addresses, for as long as the agent runs
}

// Name is the module's id.
func (*Module) Name() string { return "radio" }

// Setup reads the stations and opens the radio port. A busy port is reported in the status, not fatal: the panel
// can move it.
func (m *Module) Setup(h *module.Host) error {
	m.log, m.dir, m.audit = h.Log.With("module", "radio"), h.DataDir, h.Audit
	ctx, cancel := context.WithCancel(h.Ctx)
	m.ctx, m.cancel = ctx, cancel
	m.st.Settings = defaultSettings()
	data, err := os.ReadFile(filepath.Join(m.dir, stateFile))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if len(data) > 0 {
		if err := json.Unmarshal(data, &m.st); err != nil {
			return fmt.Errorf("%s: %w", stateFile, err)
		}
	}
	if m.addr == nil {
		m.addr = func(port int) string { return fmt.Sprintf(":%d", port) }
	}
	m.loadLicense()
	m.mounts, m.holds, m.fails = map[string]*mount{}, map[string]context.CancelFunc{}, map[string]*authFail{}
	m.links, m.outputs, m.ffmpeg = map[string]*link{}, map[string]string{}, "ffmpeg"
	if h.Media != nil && h.Media.FFmpeg != "" {
		m.ffmpeg = h.Media.FFmpeg
	}
	m.setupRecordings()
	m.stats = statsKeeper{dir: filepath.Join(m.dir, statsDir), days: map[string]*statDay{}}
	m.statsDone = make(chan struct{})
	m.mu.Lock()
	if m.ensureKeysLocked() {
		if err := m.save(); err != nil {
			m.log.Warn("cannot save the listener keys", "err", err)
		}
	}
	for _, s := range m.st.Stations {
		m.openLocked(s)
	}
	m.restartLocked()
	m.mu.Unlock()
	m.tickerDone = make(chan struct{})
	go m.tick(ctx)
	go m.runLicense(ctx)
	go m.runJanitor(ctx)
	go m.runStats(ctx)
	m.log.Info("radio ready", "stations", len(m.st.Stations), "port", m.st.Settings.Port)
	return nil
}

// Routes adds the panel's API.
func (m *Module) Routes(r module.Router) { m.routes(r) }

// Close stops the radio port and ends every station.
func (m *Module) Close() {
	if m.cancel != nil {
		m.cancel()
		<-m.tickerDone
		<-m.statsDone
	}
	m.mu.Lock()
	links := m.links
	m.links = map[string]*link{}
	m.mu.Unlock()
	for _, l := range links {
		l.cancel()
		<-l.done
	}
	m.mu.Lock()
	for id := range m.recs {
		m.syncRecordLocked(Station{ID: id, Disabled: true}, nil)
	}
	srv := m.srv
	m.srv = nil
	mounts := m.mounts
	m.mounts = map[string]*mount{}
	m.mu.Unlock()
	if srv != nil {
		srv.close()
	}
	for _, mt := range mounts {
		mt.close()
	}
}

// tick lets a stalled input give the air to the next one.
func (m *Module) tick(ctx context.Context) {
	defer close(m.tickerDone)
	t := time.NewTicker(250 * time.Millisecond)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		m.mu.Lock()
		ms := make([]*mount, 0, len(m.mounts))
		for _, mt := range m.mounts {
			ms = append(ms, mt)
		}
		m.mu.Unlock()
		for _, mt := range ms {
			mt.pick()
		}
	}
}

// openLocked creates the live state of a station and starts its waiting audio.
func (m *Module) openLocked(s Station) {
	if s.Disabled {
		return
	}
	mt := newMount(s.ID, m.log)
	mt.notify = m.silenceNotice(s.ID)
	mt.setDefaultTitle(holdTitle(s))
	mt.setSilence(time.Duration(s.SilenceSec) * time.Second)
	m.mounts[s.ID] = mt
	m.syncLinksLocked(s, mt)
	m.syncOutputsLocked(s, mt)
	m.startHoldLocked(s, mt)
	m.syncRecordLocked(s, mt)
}

// silenceNotice writes to the log and the history when an input of a station goes silent or gets its sound back.
// It runs under the mount's lock.
func (m *Module) silenceNotice(station string) func(f *feeder, silent bool, quiet time.Duration) {
	return func(f *feeder, silent bool, quiet time.Duration) {
		quiet = quiet.Round(time.Second)
		if silent {
			m.log.Warn("input silent", "station", station, "input", f.name, "for", quiet)
			m.audit.Add(audit.Entry{Kind: audit.KindService, Level: "warn", Service: station, Action: "radio.silence",
				Target: f.name, Message: fmt.Sprintf("input %s silent for %s", f.name, quiet)})
			return
		}
		m.log.Info("input sound back", "station", station, "input", f.name)
		m.audit.Add(audit.Entry{Kind: audit.KindService, Level: "info", Service: station, Action: "radio.sound",
			Target: f.name, Message: fmt.Sprintf("input %s has sound again", f.name)})
	}
}

func holdTitle(s Station) string {
	if s.HoldTitle != "" {
		return s.HoldTitle
	}
	return s.Name
}

func (m *Module) closeLocked(id string) {
	m.stopLinksLocked(id)
	m.syncOutputsLocked(Station{ID: id, Disabled: true}, nil)
	m.syncRecordLocked(Station{ID: id, Disabled: true}, nil)
	if cancel := m.holds[id]; cancel != nil {
		cancel()
		delete(m.holds, id)
	}
	if mt := m.mounts[id]; mt != nil {
		mt.close()
		delete(m.mounts, id)
	}
}

func (m *Module) startHoldLocked(s Station, mt *mount) {
	if cancel := m.holds[s.ID]; cancel != nil {
		cancel()
		delete(m.holds, s.ID)
	}
	if s.Hold == "" {
		return
	}
	data, err := os.ReadFile(m.holdPath(s.ID))
	if err != nil {
		m.log.Warn("waiting audio", "station", s.ID, "err", err)
		return
	}
	tr, err := parseTrack(data)
	if err != nil {
		m.log.Warn("waiting audio", "station", s.ID, "err", err)
		return
	}
	ctx, cancel := context.WithCancel(m.ctx)
	m.holds[s.ID] = cancel
	go runHold(ctx, mt, tr)
}

func (m *Module) holdPath(id string) string { return filepath.Join(m.dir, holdDir, id) }

func (m *Module) save() error {
	data, err := json.MarshalIndent(m.st, "", "  ")
	if err != nil {
		return err
	}
	p := filepath.Join(m.dir, stateFile)
	if err := os.WriteFile(p+".tmp", data, 0o600); err != nil {
		return err
	}
	return os.Rename(p+".tmp", p)
}

// stationLocked finds a station by id.
func (m *Module) stationLocked(id string) (int, *Station) {
	for i := range m.st.Stations {
		if m.st.Stations[i].ID == id {
			return i, &m.st.Stations[i]
		}
	}
	return -1, nil
}

// lookup is a station and its live state, for the radio port.
func (m *Module) lookup(id string) (Station, *mount, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	_, s := m.stationLocked(id)
	if s == nil {
		// An output is served as its station under its own mount point.
		if _, s = m.stationLocked(m.outputs[id]); s == nil {
			return Station{}, nil, false
		}
		out := *s
		out.ID = id
		s = &out
	}
	mt := m.mounts[id]
	return *s, mt, mt != nil
}

// byPassword finds the input a password belongs to, on one station or (station "") on any: SHOUTcast v1 sources
// only send a password. An ambiguous password matches nothing.
func (m *Module) byPassword(station, pass string) (Station, Input, *mount, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var (
		fs    Station
		fi    Input
		found int
	)
	for _, s := range m.st.Stations {
		if s.Disabled || (station != "" && s.ID != station) {
			continue
		}
		for _, in := range s.Inputs {
			if in.URL == "" && equal(in.Password, pass) {
				fs, fi = s, in
				found++
			}
		}
	}
	if found != 1 {
		return Station{}, Input{}, nil, false
	}
	return fs, fi, m.mounts[fs.ID], m.mounts[fs.ID] != nil
}

func (m *Module) settings() Settings {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.st.Settings
}

// stationsSorted is a copy of the stations by name.
func (m *Module) stationsSorted() []Station {
	m.mu.Lock()
	out := append([]Station(nil), m.st.Stations...)
	m.mu.Unlock()
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}
