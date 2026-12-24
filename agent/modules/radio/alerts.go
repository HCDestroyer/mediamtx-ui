package radio

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"nodo/agent/internal/httpx"
	"nodo/agent/internal/module"
	"nodo/agent/internal/nodeinfo"
	"nodo/agent/internal/notify"
)

// Alerts tell the operator, outside the panel, that a station is left with no booth, that what goes out is silence, or
// that a booth they asked to watch is gone. Each fault is told once, and once more when it is over. Only what was seen
// working can fail: a new station, or one off the air since before the alerts were set up, is no news.

// AlertsConfig is where alerts go and which ones.
type AlertsConfig struct {
	// TelegramToken is the bot's token; the panel sees "set".
	TelegramToken string `json:"telegramToken,omitempty"`
	TelegramChat  string `json:"telegramChat,omitempty"`
	Webhook       string `json:"webhook,omitempty"`
	// AfterSec is how long a fault lasts before it is told: a short cut is no news.
	AfterSec int  `json:"afterSec"`
	Down     bool `json:"down"`    // no booth is broadcasting
	Silence  bool `json:"silence"` // the booth sends silence (stations with the silence detector)
}

func (a AlertsConfig) target() notify.Target {
	return notify.Target{TelegramToken: a.TelegramToken, TelegramChat: a.TelegramChat, Webhook: a.Webhook}
}

func defaultAlerts() AlertsConfig { return AlertsConfig{AfterSec: 120, Down: true, Silence: true} }

const (
	alertsFile  = "radio-alerts.json"
	alertsEvery = 5 * time.Second
	alertsRetry = time.Minute // after a sending that reached nobody
	// alertsHold is how long something must work to count as working.
	alertsHold = 30 * time.Second
	alertsMax  = 10 // stations in one message
)

// alertsState is what was told and how the last sending went, kept between restarts.
type alertsState struct {
	// Known is what was seen working, by station ("live") or watched input ("live/main"): 0 while it does, or since
	// when it does not, once told.
	Known     map[string]int64 `json:"known"`
	LastSent  int64            `json:"lastSent,omitempty"`
	LastError string           `json:"lastError,omitempty"`
	ErrorAt   int64            `json:"errorAt,omitempty"`
}

type alerter struct {
	mu    sync.Mutex
	state alertsState
	// since is when each one was first seen as it is now, by its name and "+" (works) or "-".
	since   map[string]time.Time
	retryAt time.Time
}

func (m *Module) alertsPath() string { return filepath.Join(m.dir, alertsFile) }

func (m *Module) loadAlerts() {
	a := &m.alerts
	a.since = map[string]time.Time{}
	if b, err := os.ReadFile(m.alertsPath()); err == nil {
		_ = json.Unmarshal(b, &a.state)
	}
	if a.state.Known == nil {
		a.state.Known = map[string]int64{}
	}
}

func (m *Module) saveAlertsLocked() {
	if b, err := json.Marshal(m.alerts.state); err == nil {
		if err := writeFile(m.alertsPath(), b, 0o600); err != nil {
			m.log.Warn("cannot save the alerts' state", "err", err)
		}
	}
}

// What can be wrong.
const (
	faultOff    = "off"    // off the air
	faultHold   = "hold"   // the waiting audio plays
	faultMute   = "mute"   // silence is on the air
	faultQuiet  = "quiet"  // an input sends silence, and something else took the air
	faultAbsent = "absent" // a watched input is not connected
)

// watched is a station, or an input of one, as a check sees it.
type watched struct {
	key           string
	station, name string // the station's id and name
	input         string // the input's name; for a station, the one on the air or the one that sends silence
	onAir         string // for an input, who is on the air meanwhile
	fault         string // "" when it works
	since         time.Time
	until         time.Time // for one that is back, when it came back
}

// watchStation looks at a station and its watched inputs.
func watchStation(s Station, mt *mount, now time.Time) []watched {
	mt.mu.RLock()
	defer mt.mu.RUnlock()
	st := watched{key: s.ID, station: s.ID, name: s.Name}
	var quiet *feeder
	inputs := map[string]*feeder{}
	for _, f := range mt.feeders {
		if f.hold || !f.alive(now) {
			continue
		}
		inputs[f.input] = f
		if f.silent && (quiet == nil || f.priority > quiet.priority) {
			quiet = f
		}
	}
	switch a := mt.active; {
	case a != nil && !a.hold && a.silent:
		st.fault, st.input, st.since = faultMute, a.name, a.soundAt
	case a != nil && !a.hold:
		st.input = a.name
	case quiet != nil:
		st.fault, st.input, st.since = faultQuiet, quiet.name, quiet.soundAt
	case a != nil:
		st.fault = faultHold
	default:
		st.fault = faultOff
	}
	out := []watched{st}
	for _, in := range s.Inputs {
		if !in.Watch {
			continue
		}
		w := watched{key: s.ID + "/" + in.ID, station: s.ID, name: s.Name, input: in.Name}
		if w.input == "" {
			w.input = in.ID
		}
		if st.fault == "" {
			w.onAir = st.input
		}
		if f := inputs[in.ID]; f == nil {
			w.fault = faultAbsent
		} else if f.silent {
			w.fault, w.since = faultQuiet, f.soundAt
		}
		out = append(out, w)
	}
	return out
}

// checkAlerts looks for what to tell and tells it.
func (m *Module) checkAlerts(ctx context.Context, now time.Time) {
	m.mu.Lock()
	cfg := m.st.Alerts
	var all []watched
	for _, s := range m.st.Stations {
		if mt := m.mounts[s.ID]; mt != nil && !s.NoAlerts && cfg.target().Any() {
			all = append(all, watchStation(s, mt, now)...)
		}
	}
	m.mu.Unlock()

	a := &m.alerts
	a.mu.Lock()
	var down, back []watched
	seen, since := map[string]bool{}, map[string]time.Time{}
	changed := false
	for _, w := range all {
		switch w.fault {
		case faultOff, faultHold:
			if !cfg.Down {
				continue
			}
		case faultMute, faultQuiet:
			if !cfg.Silence {
				w.fault = ""
			}
		}
		seen[w.key] = true
		told, known := a.state.Known[w.key]
		mark := w.key + "+"
		if w.fault != "" {
			mark = w.key + "-"
		}
		first, ok := a.since[mark]
		if !ok {
			first = now
			if !w.since.IsZero() {
				first = w.since
			}
		}
		since[mark] = first
		if w.fault == "" {
			w.since, w.until = time.Unix(told, 0), first
			switch {
			case now.Sub(first) < alertsHold:
				if t, ok := a.since[w.key+"-"]; ok { // a connection that comes and goes is still a fault
					since[w.key+"-"] = t
				}
			case !known:
				a.state.Known[w.key], changed = 0, true
			case told != 0:
				back = append(back, w)
			}
			continue
		}
		w.since = first
		if known && told == 0 && now.Sub(first) >= time.Duration(cfg.AfterSec)*time.Second {
			down = append(down, w)
		}
	}
	a.since = since
	for key := range a.state.Known {
		if !seen[key] { // deleted, disabled or no longer watched
			delete(a.state.Known, key)
			changed = true
		}
	}
	if changed {
		m.saveAlertsLocked()
	}
	wait := now.Before(a.retryAt)
	a.mu.Unlock()
	if wait {
		return
	}
	m.tell(ctx, cfg, now, "radio_falla", "🔴", down, faultText, func(w watched) int64 { return w.since.Unix() })
	m.tell(ctx, cfg, now, "radio_vuelve", "🟢", back, backText, func(watched) int64 { return 0 })
}

// tell sends one message with every station in list, and notes them as told.
func (m *Module) tell(ctx context.Context, cfg AlertsConfig, now time.Time, event, icon string, list []watched, line func(watched) string, mark func(watched) int64) {
	if len(list) == 0 {
		return
	}
	type item struct {
		Station string `json:"station"`
		Name    string `json:"name"`
		Input   string `json:"input,omitempty"`
		Fault   string `json:"fault,omitempty"`
		Since   int64  `json:"since"`
	}
	var parts []string
	var data []item
	var whole *watched // the station itself, when this message is about it too
	stations := 0
	for i, w := range list {
		data = append(data, item{w.station, w.name, w.input, w.fault, w.since.Unix()})
		if !strings.Contains(w.key, "/") {
			whole = &list[i]
		}
		first := i == 0 || list[i-1].station != w.station
		if first {
			stations++
		}
		if stations > alertsMax {
			continue
		}
		if first {
			parts = append(parts, icon+" "+w.name)
		}
		if whole != nil && whole.station == w.station && whole.key != w.key && (whole.input == w.input || (w.fault == faultAbsent && whole.fault != faultMute)) {
			continue // the station's line says it already
		}
		parts[len(parts)-1] += "\n" + line(w)
	}
	if stations > alertsMax {
		parts = append(parts, fmt.Sprintf("…y %d emisoras más.", stations-alertsMax))
	}
	reached := m.sendAlert(ctx, cfg, event, strings.Join(parts, "\n\n"), data)
	a := &m.alerts
	a.mu.Lock()
	defer a.mu.Unlock()
	if !reached {
		a.retryAt = now.Add(alertsRetry)
		return
	}
	a.retryAt = time.Time{}
	for _, w := range list {
		a.state.Known[w.key] = mark(w)
	}
	m.saveAlertsLocked()
}

// sendAlert sends a message and keeps how it went; it says whether it reached someone.
func (m *Module) sendAlert(ctx context.Context, cfg AlertsConfig, event, text string, data any) bool {
	reached, err := notify.Send(ctx, cfg.target(), nodeinfo.Name(m.dir), event, text, data)
	a := &m.alerts
	a.mu.Lock()
	defer a.mu.Unlock()
	if reached {
		a.state.LastSent = time.Now().Unix()
	}
	a.state.LastError = ""
	if err != nil {
		a.state.LastError, a.state.ErrorAt = err.Error(), time.Now().Unix()
		m.log.Warn("alert not sent", "err", err)
	}
	m.saveAlertsLocked()
	return reached
}

func faultText(w watched) string {
	from := w.since.Format("15:04")
	switch {
	case w.fault == faultOff:
		return "Nadie transmite desde las " + from + ": la emisora está fuera del aire."
	case w.fault == faultHold:
		return "Nadie transmite desde las " + from + ": suena el audio de espera."
	case w.fault == faultMute:
		return "«" + w.input + "» manda silencio desde las " + from + ", y eso es lo que sale al aire."
	case w.fault == faultQuiet:
		return "«" + w.input + "» manda silencio desde las " + from + "." + meanwhile(w)
	default:
		return "«" + w.input + "» se desconectó a las " + from + "." + meanwhile(w)
	}
}

func meanwhile(w watched) string {
	if w.onAir == "" {
		return ""
	}
	return " Mientras tanto sale al aire «" + w.onAir + "»."
}

func backText(w watched) string {
	took := notify.Span(w.until.Sub(w.since))
	if strings.Contains(w.key, "/") {
		return "Volvió «" + w.input + "». Faltó " + took + "."
	}
	return "Al aire otra vez con «" + w.input + "». La falla duró " + took + "."
}

func (m *Module) runAlerts(ctx context.Context) {
	defer close(m.alertsDone)
	t := time.NewTicker(alertsEvery)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if !m.Off() {
				m.checkAlerts(ctx, time.Now())
			}
		}
	}
}

// ---- API ----

func (m *Module) alertRoutes(r module.Router, base string) {
	r.Mux.HandleFunc("GET "+base+"/alerts", r.Admin(m.getAlerts))
	r.Mux.HandleFunc("PUT "+base+"/alerts", r.Admin(m.putAlerts))
	r.Mux.HandleFunc("POST "+base+"/alerts/test", r.Admin(m.testAlerts))
}

func (m *Module) alertsConfig() AlertsConfig {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.st.Alerts
}

func (m *Module) getAlerts(w http.ResponseWriter, _ *http.Request) {
	cfg := m.alertsConfig()
	if cfg.TelegramToken != "" {
		cfg.TelegramToken = "set"
	}
	m.alerts.mu.Lock()
	st := m.alerts.state
	m.alerts.mu.Unlock()
	httpx.WriteJSON(w, http.StatusOK, struct {
		AlertsConfig
		LastSent  int64  `json:"lastSent,omitempty"`
		LastError string `json:"lastError,omitempty"`
		ErrorAt   int64  `json:"errorAt,omitempty"`
	}{cfg, st.LastSent, st.LastError, st.ErrorAt})
}

// putAlerts saves the alerts; a token of "set" keeps the one there is.
func (m *Module) putAlerts(w http.ResponseWriter, r *http.Request) {
	cfg := defaultAlerts()
	if !httpx.DecodeBodyMax(w, r, &cfg, 4<<10) {
		return
	}
	if cfg.AfterSec < 30 || cfg.AfterSec > 3600 {
		fail(w, fmt.Errorf("%w: a fault is told after 30 to 3600 seconds", ErrInvalid))
		return
	}
	m.mu.Lock()
	if cfg.TelegramToken == "set" {
		cfg.TelegramToken = m.st.Alerts.TelegramToken
	}
	t, err := notify.Clean(cfg.target())
	if err != nil {
		m.mu.Unlock()
		fail(w, fmt.Errorf("%w: %w", ErrInvalid, err))
		return
	}
	cfg.TelegramToken, cfg.TelegramChat, cfg.Webhook = t.TelegramToken, t.TelegramChat, t.Webhook
	prev := m.st.Alerts
	m.st.Alerts = cfg
	err = m.save()
	if err != nil {
		m.st.Alerts = prev
	}
	m.mu.Unlock()
	if err != nil {
		fail(w, err)
		return
	}
	m.getAlerts(w, r)
}

// testAlerts sends a test message to every place set up.
func (m *Module) testAlerts(w http.ResponseWriter, r *http.Request) {
	cfg := m.alertsConfig()
	if !cfg.target().Any() {
		fail(w, fmt.Errorf("%w: set up Telegram (token and chat) or a webhook first, and save", ErrInvalid))
		return
	}
	m.sendAlert(r.Context(), cfg, "prueba", "✅ Prueba de avisos de Nodo Radio: si lees esto, los avisos llegan aquí.", nil)
	m.alerts.mu.Lock()
	failed := m.alerts.state.LastError
	m.alerts.mu.Unlock()
	if failed != "" {
		httpx.WriteError(w, http.StatusBadGateway, failed)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
