package radio

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestAlerts(t *testing.T) {
	s := newSuite(t)
	var mu sync.Mutex
	var got []string
	broken := false
	hook := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var b struct{ Event, Text string }
		_ = json.NewDecoder(r.Body).Decode(&b)
		mu.Lock()
		defer mu.Unlock()
		if broken {
			w.WriteHeader(500)
			return
		}
		got = append(got, b.Event+" "+b.Text)
	}))
	defer hook.Close()
	sent := func() string {
		mu.Lock()
		defer mu.Unlock()
		out := strings.Join(got, "\n--\n")
		got = nil
		return out
	}

	var view map[string]any
	if code := s.call("GET", "/api/v1/radio/alerts", nil, &view); code != 200 || view["afterSec"] != 120.0 || view["down"] != true {
		t.Fatalf("defaults: %d %v", code, view)
	}
	if code := s.call("POST", "/api/v1/radio/alerts/test", nil, nil); code != 400 {
		t.Fatalf("test with nowhere to send: %d", code)
	}
	cfg := AlertsConfig{Webhook: hook.URL, AfterSec: 120, Down: true, Silence: true}
	if code := s.call("PUT", "/api/v1/radio/alerts", AlertsConfig{Webhook: "ftp://x", AfterSec: 120}, nil); code != 400 {
		t.Fatalf("a bad webhook: %d", code)
	}
	cfg.TelegramToken = "1:secret"
	if code := s.call("PUT", "/api/v1/radio/alerts", cfg, &view); code != 200 || view["telegramToken"] != "set" {
		t.Fatalf("save: %d %v", code, view)
	}
	cfg.TelegramToken = "set"
	if s.call("PUT", "/api/v1/radio/alerts", cfg, nil); s.m.alertsConfig().TelegramToken != "1:secret" {
		t.Fatal("the token was lost")
	}
	if code := s.call("POST", "/api/v1/radio/alerts/test", nil, nil); code != 204 || !strings.HasPrefix(sent(), "prueba ") {
		t.Fatalf("test message: %d", code)
	}

	// The clock of the checks is the test's; what is connected is real.
	now := time.Now()
	check := func(after time.Duration) {
		now = now.Add(after)
		s.m.checkAlerts(context.Background(), now)
	}
	st := s.station("live", Input{ID: "main", Name: "Estudio", Password: "password-1", Watch: true}, Input{ID: "alt", Name: "Relevo", Password: "password-2"})
	s.station("nueva")
	for range 10 {
		check(time.Minute)
	}
	if out := sent(); out != "" {
		t.Fatalf("stations that never worked: %s", out)
	}
	addr, _ := s.addrs()
	// alive looks at the wall clock, so the checks with a booth connected use fakes of the time already past.
	work := func() {
		s.m.alerts.mu.Lock()
		for k := range s.m.alerts.since {
			if strings.HasSuffix(k, "+") {
				s.m.alerts.since[k] = time.Now().Add(-time.Minute)
			}
		}
		s.m.alerts.mu.Unlock()
	}
	onAir := func(input string) {
		t.Helper()
		waitFor(t, input+" on the air", func() bool { return s.live("live").Input == input })
		now = time.Now()
		check(0)
		work()
		check(0)
	}
	src := startSource(t, addr, "live", "password-1", 1)
	onAir("main")
	src.close()
	waitFor(t, "off the air", func() bool { return !s.live("live").OnAir })
	check(5 * time.Second)
	check(110 * time.Second)
	if out := sent(); out != "" {
		t.Fatalf("a short cut: %s", out)
	}
	mu.Lock()
	broken = true
	mu.Unlock()
	check(20 * time.Second)
	mu.Lock()
	broken = false
	mu.Unlock()
	check(5 * time.Second) // waits before trying again
	if out := sent(); out != "" || s.m.alerts.state.LastError == "" {
		t.Fatalf("after a failed sending: %q", out)
	}
	check(time.Minute)
	if out := sent(); !strings.Contains(out, "radio_falla 🔴 Radio live\nNadie transmite desde las ") || strings.Contains(out, "Estudio") {
		t.Fatalf("down: %q", out)
	}
	check(time.Hour)
	if out := sent(); out != "" {
		t.Fatalf("told twice: %s", out)
	}

	// Another booth covers: the station is back, the watched one is not.
	alt := startSource(t, addr, "live", "password-2", 2)
	defer alt.close()
	onAir("alt")
	if out := sent(); !strings.Contains(out, "radio_vuelve 🟢 Radio live\nAl aire otra vez con «Relevo».") || strings.Contains(out, "Estudio") {
		t.Fatalf("back: %q", out)
	}
	src = startSource(t, addr, "live", "password-1", 1)
	waitFor(t, "both", func() bool {
		v := s.live("live").Sources
		return len(v) == 2 && v[0].Alive && v[1].Alive
	})
	now = time.Now()
	check(0)
	work()
	check(0)
	if out := sent(); !strings.Contains(out, "Volvió «Estudio».") {
		t.Fatalf("the watched one is back: %q", out)
	}
	src.close()
	waitFor(t, "one", func() bool { return len(s.live("live").Sources) == 1 })
	s.m.alerts.mu.Lock()
	s.m.alerts.since["live/main-"] = time.Now().Add(-3 * time.Minute)
	s.m.alerts.mu.Unlock()
	now = time.Now()
	check(0)
	if out := sent(); !strings.Contains(out, "«Estudio» se desconectó a las ") || !strings.Contains(out, "sale al aire «Relevo».") {
		t.Fatalf("the watched one is gone: %q", out)
	}

	// A station left out is forgotten.
	st.NoAlerts = true
	if code := s.call("PUT", "/api/v1/radio/stations/live", st, nil); code != 200 {
		t.Fatal(code)
	}
	check(time.Second)
	if len(s.m.alerts.state.Known) != 0 {
		t.Fatalf("still known: %v", s.m.alerts.state.Known)
	}
}

func TestAlertsBackText(t *testing.T) {
	at := time.Now()
	w := watched{key: "live", input: "Estudio", since: at, until: at.Add(4 * time.Minute)}
	if s := backText(w); s != "Al aire otra vez con «Estudio». La falla duró 4 min." {
		t.Fatal(s)
	}
}

// What a silent booth looks like, with and without someone to take its place.
func TestAlertsSilence(t *testing.T) {
	mt, f, write := newTestMount()
	f.input, f.name = "main", "Estudio"
	st := Station{ID: "live", Name: "Radio", Inputs: []Input{{ID: "main", Name: "Estudio", Watch: true}}}
	write(mp3Frames(1, 5))
	now := time.Now()
	if w := watchStation(st, mt, now); len(w) != 2 || w[0].fault != "" || w[1].fault != "" {
		t.Fatalf("sound: %+v", w)
	}
	f.silent, f.soundAt = true, now.Add(-time.Minute)
	w := watchStation(st, mt, now)
	if w[0].fault != faultMute || !w[0].since.Equal(f.soundAt) || w[1].fault != faultQuiet {
		t.Fatalf("silence on the air: %+v", w)
	}
	mt.active = &feeder{hold: true}
	if w := watchStation(st, mt, now); w[0].fault != faultQuiet || w[0].input != "Estudio" {
		t.Fatalf("silence covered: %+v", w)
	}
}
