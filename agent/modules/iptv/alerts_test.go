package iptv

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"nodo/agent/internal/notify"
)

func TestAlertsTellTheOperatorOnce(t *testing.T) {
	m, _ := newModule(t)
	var mu sync.Mutex
	var got []string // "path text"
	fail := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		mu.Lock()
		defer mu.Unlock()
		if fail {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = io.WriteString(w, `{"ok":false,"description":"Unauthorized"}`)
			return
		}
		got = append(got, r.URL.Path+" "+fmt.Sprint(body["text"]))
	}))
	defer srv.Close()
	old := notify.TelegramAPI
	notify.TelegramAPI = srv.URL
	defer func() { notify.TelegramAPI = old }()
	sent := func() []string {
		mu.Lock()
		defer mu.Unlock()
		out := got
		got = nil
		return out
	}

	// A TV waiting before alerts are turned on is not news.
	if _, _, err := m.store.Register(Registration{InstallID: "tv-antes-0001"}, "10.0.0.5"); err != nil {
		t.Fatal(err)
	}
	m.checkAlerts(context.Background(), time.Now())
	if _, err := m.setConfig(Config{Alerts: AlertsConfig{TelegramToken: "no-colon", TelegramChat: "1"}}); err == nil {
		t.Fatal("a token without its id is refused")
	}
	cfg := m.config()
	cfg.ServerName = "Nodo Norte"
	cfg.Alerts = AlertsConfig{TelegramToken: "123:abc", TelegramChat: "-100200", Webhook: srv.URL + "/hook", Zones: true, Devices: true}
	if _, err := m.setConfig(cfg); err != nil {
		t.Fatal(err)
	}
	if h := hidden(m.config()); h.Alerts.TelegramToken != "set" {
		t.Fatalf("the panel never sees the bot token: %q", h.Alerts.TelegramToken)
	}

	d, _, err := m.store.Register(Registration{InstallID: "tv-nueva-0002", Model: "X96"}, "10.0.0.6")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	m.checkAlerts(context.Background(), now)
	out := sent()
	if len(out) != 2 || !strings.HasPrefix(out[0], "/bot123:abc/sendMessage Nodo Norte · 📺 Una TV espera") || !strings.Contains(out[0], d.Code) ||
		strings.Contains(strings.Join(out, " "), "tv-antes") || !strings.HasPrefix(out[1], "/hook ") {
		t.Fatalf("%q", out)
	}
	m.checkAlerts(context.Background(), now)
	if out := sent(); len(out) != 0 {
		t.Fatalf("told twice: %q", out)
	}

	// A failure shows in the panel without the token, and the TV is told again on the next round.
	mu.Lock()
	fail = true
	mu.Unlock()
	if _, _, err := m.store.Register(Registration{InstallID: "tv-nueva-0003"}, "10.0.0.7"); err != nil {
		t.Fatal(err)
	}
	m.checkAlerts(context.Background(), now)
	if st := m.alerts.state; !strings.Contains(st.LastError, "Unauthorized") || strings.Contains(st.LastError, "123:abc") {
		t.Fatalf("error %q", st.LastError)
	}
	mu.Lock()
	fail = false
	mu.Unlock()
	m.checkAlerts(context.Background(), now)
	if out := sent(); len(out) != 2 {
		t.Fatalf("the failed alert should go again: %q", out)
	}

	// Telegram down, webhook fine: told once, through the webhook, and the error stays in sight.
	notify.TelegramAPI = "http://127.0.0.1:1"
	if _, _, err := m.store.Register(Registration{InstallID: "tv-nueva-0004"}, "10.0.0.8"); err != nil {
		t.Fatal(err)
	}
	m.checkAlerts(context.Background(), now)
	m.checkAlerts(context.Background(), now)
	if out := sent(); len(out) != 1 || !strings.HasPrefix(out[0], "/hook ") || !strings.Contains(m.alerts.state.LastError, "Telegram") {
		t.Fatalf("%q %q", out, m.alerts.state.LastError)
	}
	notify.TelegramAPI = srv.URL

	// The test message goes everywhere.
	w := httptest.NewRecorder()
	m.testAlert(w, httptest.NewRequest(http.MethodPost, "/api/v1/iptv/alerts/test", nil))
	if out := sent(); w.Code != http.StatusNoContent || len(out) != 2 || !strings.Contains(out[0], "Prueba de avisos") {
		t.Fatalf("%d %q", w.Code, out)
	}

	// "set" keeps the token, "-" takes it away.
	keep := hidden(m.config())
	put := func(c Config) {
		body, _ := json.Marshal(c)
		w := httptest.NewRecorder()
		m.putConfig(w, httptest.NewRequest(http.MethodPut, "/api/v1/iptv/config", strings.NewReader(string(body))))
		if w.Code != http.StatusOK {
			t.Fatalf("put: %d %s", w.Code, w.Body.String())
		}
	}
	put(keep)
	if m.config().Alerts.TelegramToken != "123:abc" {
		t.Fatal(`"set" should keep the token`)
	}
	keep.Alerts.TelegramToken = "-"
	put(keep)
	if m.config().Alerts.TelegramToken != "" {
		t.Fatal(`"-" should take the token away`)
	}
}

func TestZoneAlertGoesOnceEveryFewDays(t *testing.T) {
	m, _ := newModule(t)
	var mu sync.Mutex
	var got []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		mu.Lock()
		got = append(got, fmt.Sprint(body["text"]))
		mu.Unlock()
	}))
	defer srv.Close()
	today := time.Now()
	sub, err := m.store.CreateSubscriber(Subscriber{Username: "z-norte", Password: "clave-segura", Zone: "Norte", Screens: 10}, true)
	if err != nil {
		t.Fatal(err)
	}
	var ids []int64
	for i := range 4 {
		d, _, err := m.store.Register(Registration{InstallID: fmt.Sprintf("tv-norte-%04d", i)}, "10.0.0.5")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := m.store.EnableFor(d.ID, sub); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, d.ID)
	}
	for day := 0; day <= 8; day++ {
		for i, id := range ids {
			r := NetReport{DownMbps: 50, JitterMs: 5}
			if day <= 1 && i < 3 {
				r.JitterMs = 120
			}
			r.At = today.AddDate(0, 0, -day).Unix()
			if err := m.store.SetDeviceNet(id, r); err != nil {
				t.Fatal(err)
			}
		}
	}
	cfg := m.config()
	cfg.Alerts = AlertsConfig{Webhook: srv.URL, Zones: true}
	if _, err := m.setConfig(cfg); err != nil {
		t.Fatal(err)
	}
	m.checkAlerts(context.Background(), today)
	m.checkAlerts(context.Background(), today.Add(time.Hour))
	mu.Lock()
	n, text := len(got), strings.Join(got, "|")
	mu.Unlock()
	if n != 1 || !strings.Contains(text, "Norte: 3 de 4 TVs") {
		t.Fatalf("%d %q", n, text)
	}
	if at := m.alerts.state.Zones["Norte"]; at != today.Unix() {
		t.Fatalf("the zone is remembered as told: %d", at)
	}
}

func TestChannelAlertsTellDownAndBack(t *testing.T) {
	m, f := newModule(t)
	var mu sync.Mutex
	var got []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		mu.Lock()
		got = append(got, fmt.Sprint(body["event"], " ", body["text"]))
		mu.Unlock()
	}))
	defer srv.Close()
	sent := func() []string {
		mu.Lock()
		defer mu.Unlock()
		out := got
		got = nil
		return out
	}
	set := func(s map[string]bool) {
		f.mu.Lock()
		f.signals = s
		f.mu.Unlock()
	}
	cfg := m.config()
	cfg.Alerts = AlertsConfig{Webhook: srv.URL, Channels: true}
	if _, err := m.setConfig(cfg); err != nil {
		t.Fatal(err)
	}
	t0 := time.Date(2026, 12, 18, 20, 0, 0, 0, time.Local)
	at := func(min int) time.Time { return t0.Add(time.Duration(min) * time.Minute) }
	check := func(min int) { m.checkAlerts(context.Background(), at(min)) }

	set(map[string]bool{"canal-local": true, "noticias": false, "oculto": false})
	check(0)
	check(2)
	if out := sent(); len(out) != 0 {
		t.Fatalf("a short cut is no news: %q", out)
	}
	check(3)
	out := sent()
	if len(out) != 1 || !strings.HasPrefix(out[0], "canal_sin_senal 🔴 Un canal se quedó sin señal:\n• Noticias 24 (desde las 20:00)") || strings.Contains(out[0], "Prueba") {
		t.Fatalf("%q", out)
	}
	check(4)
	check(10)
	if out := sent(); len(out) != 0 {
		t.Fatalf("told once: %q", out)
	}

	// Back, but only once its signal held a minute.
	set(map[string]bool{"canal-local": true, "noticias": true})
	check(40)
	if out := sent(); len(out) != 0 {
		t.Fatalf("back too soon: %q", out)
	}
	check(42)
	if out := sent(); len(out) != 1 || !strings.Contains(out[0], "🟢 Volvió la señal:\n• Noticias 24 (estuvo sin señal 42 min)") {
		t.Fatalf("%q", out)
	}

	// A channel stopped on purpose is not a fault.
	set(map[string]bool{"canal-local": true})
	check(50)
	check(60)
	if out := sent(); len(out) != 0 {
		t.Fatalf("a stopped channel is no fault: %q", out)
	}
	if notify.Span(130*time.Minute) != "2 h 10 min" || notify.Span(20*time.Second) != "menos de 1 min" {
		t.Fatal("span")
	}
}
