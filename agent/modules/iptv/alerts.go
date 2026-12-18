package iptv

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"nodo/agent/internal/httpx"
)

// Alerts tell the operator, outside the panel, what needs someone: a zone whose TVs got worse, a TV waiting to be
// enabled. They go to a Telegram chat (the operator's bot) and/or a webhook of its own (a JSON POST).

// AlertsConfig is where alerts go and which ones.
type AlertsConfig struct {
	// TelegramToken is the bot's token; the panel sees "set". TelegramChat is the chat or group id.
	TelegramToken string `json:"telegramToken,omitempty"`
	TelegramChat  string `json:"telegramChat,omitempty"`
	// Webhook gets {"event", "text", "at", "server", "data"} as JSON.
	Webhook string `json:"webhook,omitempty"`
	Zones   bool   `json:"zones"`   // a zone got worse (Calidad)
	Devices bool   `json:"devices"` // a TV is waiting to be enabled
}

func (a AlertsConfig) any() bool {
	return (a.TelegramToken != "" && a.TelegramChat != "") || a.Webhook != ""
}

const (
	alertsEvery     = 5 * time.Minute
	alertsStateFile = "alerts-state.json"
	zoneAlertGap    = 3 * 24 * time.Hour // a zone is told again only after this
)

// telegramAPI is Telegram's Bot API; tests point it elsewhere.
var telegramAPI = "https://api.telegram.org"

var alertClient = &http.Client{Timeout: 10 * time.Second}

// AlertsState is what was told and how the last sending went, kept between restarts.
type AlertsState struct {
	Zones      map[string]int64 `json:"zones"`      // zone → when it was told
	LastDevice int64            `json:"lastDevice"` // the newest waiting TV already told
	LastSent   int64            `json:"lastSent,omitempty"`
	LastError  string           `json:"lastError,omitempty"`
	ErrorAt    int64            `json:"errorAt,omitempty"`
}

type alerter struct {
	mu    sync.Mutex
	state AlertsState
	ready bool
}

func (m *Module) alertsPath() string { return filepath.Join(m.dir, alertsStateFile) }

func (m *Module) loadAlerts() {
	m.alerts.mu.Lock()
	defer m.alerts.mu.Unlock()
	if m.alerts.ready {
		return
	}
	m.alerts.ready = true
	if b, err := os.ReadFile(m.alertsPath()); err == nil {
		_ = json.Unmarshal(b, &m.alerts.state)
	}
	if m.alerts.state.Zones == nil {
		m.alerts.state.Zones = map[string]int64{}
	}
}

func (m *Module) saveAlerts() {
	b, err := json.Marshal(m.alerts.state)
	if err == nil {
		_ = os.WriteFile(m.alertsPath(), b, 0o640)
	}
}

// sendAlert delivers one alert everywhere it is set up. It says whether it reached at least one place (so it is
// not sent again, twice to the place that works) and returns the first error.
func (m *Module) sendAlert(ctx context.Context, cfg Config, event, text string, data any) (bool, error) {
	a := cfg.Alerts
	if cfg.ServerName != "" {
		text = cfg.ServerName + " · " + text
	}
	var first error
	reached := false
	if a.TelegramToken != "" && a.TelegramChat != "" {
		body, _ := json.Marshal(map[string]any{"chat_id": a.TelegramChat, "text": text, "disable_web_page_preview": true})
		if err := postJSON(ctx, telegramAPI+"/bot"+a.TelegramToken+"/sendMessage", body); err != nil {
			first = fmt.Errorf("Telegram: %w", err)
		} else {
			reached = true
		}
	}
	if a.Webhook != "" {
		body, _ := json.Marshal(map[string]any{"event": event, "text": text, "at": time.Now().Unix(), "server": cfg.ServerName, "data": data})
		if err := postJSON(ctx, a.Webhook, body); err != nil {
			if first == nil {
				first = fmt.Errorf("webhook: %w", err)
			}
		} else {
			reached = true
		}
	}
	m.alerts.mu.Lock()
	if reached {
		m.alerts.state.LastSent = time.Now().Unix()
	}
	if first != nil {
		m.alerts.state.LastError, m.alerts.state.ErrorAt = first.Error(), time.Now().Unix()
	} else {
		m.alerts.state.LastError = ""
	}
	m.saveAlerts()
	m.alerts.mu.Unlock()
	return reached, first
}

func postJSON(ctx context.Context, url string, body []byte) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "Nodo")
	resp, err := alertClient.Do(req)
	if err != nil {
		// The URL holds the bot token: never put it in an error the panel shows.
		return fmt.Errorf("no se pudo conectar")
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 300))
		var tg struct {
			Description string `json:"description"`
		}
		if json.Unmarshal(msg, &tg) == nil && tg.Description != "" {
			return fmt.Errorf("respondió %d: %s", resp.StatusCode, tg.Description)
		}
		return fmt.Errorf("respondió %d", resp.StatusCode)
	}
	return nil
}

// checkAlerts looks for what to tell and tells it once.
func (m *Module) checkAlerts(ctx context.Context, now time.Time) {
	cfg := m.config()
	m.loadAlerts()
	if !cfg.Alerts.any() || !cfg.Alerts.Devices {
		m.markDevicesSeen() // turning alerts on later tells only the TVs that come after
	}
	if !cfg.Alerts.any() {
		return
	}
	if cfg.Alerts.Devices {
		m.alertDevices(ctx, cfg)
	}
	if cfg.Alerts.Zones {
		m.alertZones(ctx, cfg, now)
	}
}

func (m *Module) alertDevices(ctx context.Context, cfg Config) {
	waiting, err := m.store.Devices(DeviceFilter{State: DevPending})
	if err != nil {
		return
	}
	m.alerts.mu.Lock()
	last := m.alerts.state.LastDevice
	m.alerts.mu.Unlock()
	var fresh []Device
	maxID := last
	for _, d := range waiting {
		if d.ID > last {
			fresh = append(fresh, d)
		}
		if d.ID > maxID {
			maxID = d.ID
		}
	}
	if len(fresh) == 0 {
		return
	}
	sort.Slice(fresh, func(i, j int) bool { return fresh[i].ID < fresh[j].ID })
	lines := make([]string, 0, len(fresh))
	codes := make([]string, 0, len(fresh))
	for i, d := range fresh {
		codes = append(codes, d.Code)
		if i < 5 {
			line := d.Code
			if model := []rune(d.Model); len(model) > 40 { // a web TV's model is the browser's whole user agent
				line += " · " + string(model[:40]) + "…"
			} else if d.Model != "" {
				line += " · " + d.Model
			}
			if d.MAC != "" {
				line += " · " + d.MAC
			}
			lines = append(lines, "• "+line)
		}
	}
	text := "📺 Una TV espera que la activen:"
	if len(fresh) > 1 {
		text = fmt.Sprintf("📺 %d TVs esperan que las activen:", len(fresh))
	}
	text += "\n" + strings.Join(lines, "\n")
	if len(fresh) > 5 {
		text += fmt.Sprintf("\n…y %d más", len(fresh)-5)
	}
	text += "\nPanel → Equipos de TV."
	if ok, _ := m.sendAlert(ctx, cfg, "tv_esperando", text, map[string]any{"codes": codes}); ok {
		m.alerts.mu.Lock()
		m.alerts.state.LastDevice = maxID
		m.saveAlerts()
		m.alerts.mu.Unlock()
	}
}

func (m *Module) alertZones(ctx context.Context, cfg Config, now time.Time) {
	worse, err := m.store.WorseZones(now)
	if err != nil || len(worse) == 0 {
		return
	}
	m.alerts.mu.Lock()
	var fresh []ZoneTrend
	for _, z := range worse {
		if now.Sub(time.Unix(m.alerts.state.Zones[z.Zone], 0)) >= zoneAlertGap {
			fresh = append(fresh, z)
		}
	}
	m.alerts.mu.Unlock()
	if len(fresh) == 0 {
		return
	}
	lines := make([]string, 0, len(fresh))
	for _, z := range fresh {
		lines = append(lines, fmt.Sprintf("• %s: %d de %d TVs con mala señal en los últimos 2 días (antes %.0f %%)", z.Zone, z.BadTVs, z.TVs, z.Before*100))
	}
	text := "⚠️ Empeoró la señal de una zona:"
	if len(fresh) > 1 {
		text = fmt.Sprintf("⚠️ Empeoró la señal de %d zonas:", len(fresh))
	}
	text += "\n" + strings.Join(lines, "\n") + "\nRevise la red de esa zona (OLT, enlace o antena). Panel → Equipos de TV → Calidad."
	if ok, _ := m.sendAlert(ctx, cfg, "zona_empeoro", text, fresh); ok {
		m.alerts.mu.Lock()
		for _, z := range fresh {
			m.alerts.state.Zones[z.Zone] = now.Unix()
		}
		m.saveAlerts()
		m.alerts.mu.Unlock()
	}
}

// markDevicesSeen takes the TVs waiting now as told.
func (m *Module) markDevicesSeen() {
	waiting, err := m.store.Devices(DeviceFilter{State: DevPending})
	if err != nil {
		return
	}
	m.alerts.mu.Lock()
	defer m.alerts.mu.Unlock()
	last := m.alerts.state.LastDevice
	for _, d := range waiting {
		last = max(last, d.ID)
	}
	if last != m.alerts.state.LastDevice {
		m.alerts.state.LastDevice = last
		m.saveAlerts()
	}
}

// runAlerts checks every few minutes, and once at start.
func (m *Module) runAlerts(ctx context.Context) {
	m.checkAlerts(ctx, time.Now())
	t := time.NewTicker(alertsEvery)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			m.checkAlerts(ctx, time.Now())
		}
	}
}

// getAlerts answers GET /api/v1/iptv/alerts: how the last sending went.
func (m *Module) getAlerts(w http.ResponseWriter, _ *http.Request) {
	m.loadAlerts()
	m.alerts.mu.Lock()
	st := m.alerts.state
	m.alerts.mu.Unlock()
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"lastSent": st.LastSent, "lastError": st.LastError, "errorAt": st.ErrorAt})
}

// testAlert answers POST /api/v1/iptv/alerts/test: a test message to every place set up.
func (m *Module) testAlert(w http.ResponseWriter, r *http.Request) {
	cfg := m.config()
	if !cfg.Alerts.any() {
		fail(w, fmt.Errorf("%w: set up Telegram (token and chat) or a webhook first, and save", ErrInvalid))
		return
	}
	m.loadAlerts()
	if _, err := m.sendAlert(r.Context(), cfg, "prueba", "✅ Prueba de avisos de Nodo: si lee esto, los avisos llegan aquí.", nil); err != nil {
		problem(w, http.StatusBadGateway, "aviso_fallido", err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// cleanAlerts checks the alert settings.
func cleanAlerts(a AlertsConfig) (AlertsConfig, error) {
	a.TelegramToken, a.TelegramChat, a.Webhook = strings.TrimSpace(a.TelegramToken), clean(a.TelegramChat, 40), strings.TrimSpace(a.Webhook)
	if a.TelegramToken != "" && (len(a.TelegramToken) > 100 || !strings.Contains(a.TelegramToken, ":") || strings.ContainsAny(a.TelegramToken, "/?# ")) {
		return a, fmt.Errorf("%w: the Telegram token looks like 123456:ABC… (from @BotFather)", ErrInvalid)
	}
	if a.Webhook != "" && !strings.HasPrefix(a.Webhook, "https://") && !strings.HasPrefix(a.Webhook, "http://") || len(a.Webhook) > 500 {
		return a, fmt.Errorf("%w: the webhook starts with https://", ErrInvalid)
	}
	return a, nil
}
