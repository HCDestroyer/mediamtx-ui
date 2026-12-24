package landing

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"nodo/agent/internal/module"
)

// site is the module on a test server, with its clock in the test's hands.
type site struct {
	t   *testing.T
	m   *Module
	srv *httptest.Server
	dir string
	now time.Time
	ip  string // X-Forwarded-For of the public calls
}

func newSite(t *testing.T) *site {
	t.Helper()
	s := &site{t: t, dir: t.TempDir(), now: time.Unix(1797650000, 0), ip: "203.0.113.7"}
	s.m = &Module{now: func() time.Time { return s.now }}
	if err := s.m.Setup(&module.Host{Ctx: context.Background(), Log: slog.New(slog.NewTextHandler(io.Discard, nil)), DataDir: s.dir}); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	admin := func(h http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			h(w, r.WithContext(module.WithActor(r.Context(), "ana")))
		}
	}
	s.m.Routes(module.Router{Mux: mux, Auth: admin, Operator: admin, Admin: admin})
	mux.HandleFunc("/", func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "panel") })
	s.srv = httptest.NewServer(mux)
	t.Cleanup(s.srv.Close)
	return s
}

// call makes a request; body is JSON unless it is []byte. It decodes a JSON answer into out.
func (s *site) call(method, path string, body any, out any) (int, string) {
	s.t.Helper()
	var rd io.Reader
	if b, ok := body.([]byte); ok {
		rd = bytes.NewReader(b)
	} else if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, s.srv.URL+path, rd)
	req.Header.Set("X-Forwarded-For", s.ip)
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		s.t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if out != nil {
		_ = json.Unmarshal(raw, out)
	}
	if loc := resp.Header.Get("Location"); loc != "" {
		return resp.StatusCode, loc
	}
	return resp.StatusCode, string(raw)
}

func TestFirstStartSeedsTheFactoryContent(t *testing.T) {
	s := newSite(t)
	var plans []Plan
	if code, _ := s.call("GET", "/api/v1/landing/plans", nil, &plans); code != 200 || len(plans) != 8 || plans[0].ID != "tv-inicio" {
		t.Fatalf("plans %d: %+v", code, plans)
	}
	var c Content
	s.call("GET", "/api/v1/landing/content", nil, &c)
	if c.Brand.Name != "Nodo" || c.Pricing.YearlyDiscount != 15 || c.Footer.Links == nil || c.Sections == nil {
		t.Fatalf("content: %+v", c)
	}
	var st settingsView
	s.call("GET", "/api/v1/landing/settings", nil, &st)
	if !st.Enabled || !st.Payments.Transfer.Enabled || st.Payments.Link.Enabled || !st.Payments.Contact.Enabled {
		t.Fatalf("settings: %+v", st)
	}
	if _, err := os.Stat(filepath.Join(s.dir, stateFile)); err != nil {
		t.Fatal("the seeded state was not saved:", err)
	}
	// A second start keeps what was saved.
	s.call("PUT", "/api/v1/landing/plans", plans[:2], nil)
	m2 := &Module{}
	if err := m2.Setup(&module.Host{Log: slog.New(slog.NewTextHandler(io.Discard, nil)), DataDir: s.dir}); err != nil {
		t.Fatal(err)
	}
	if len(m2.st.Plans) != 2 {
		t.Fatalf("restart has %d plans", len(m2.st.Plans))
	}
}

func TestOrderTotal(t *testing.T) {
	for _, c := range []struct {
		p      Plan
		yearly bool
		disc   float64
		want   float64
	}{
		{Plan{Price: 990, Period: "month"}, false, 15, 990},
		{Plan{Price: 990, Period: "month"}, true, 15, 10098},
		{Plan{Price: 1200, Period: "month", Setup: 1500}, true, 15, 13740},
		{Plan{Price: 1200, Period: "month", Setup: 1500}, false, 15, 2700},
		{Plan{Price: 100, Period: "month"}, true, 150, 120}, // the discount stops at 90 %
		{Plan{Price: 100, Period: "month"}, true, -5, 1200},
		{Plan{Price: 500, Period: "year"}, true, 15, 500}, // only monthly plans get the yearly discount
		{Plan{Price: 33.333, Period: "once", Setup: 0.001}, false, 0, 33.33},
	} {
		if got := orderTotal(c.p, c.yearly, c.disc); got != c.want {
			t.Errorf("%+v yearly=%v disc=%v: %v, want %v", c.p, c.yearly, c.disc, got, c.want)
		}
	}
}

func TestAdminPlansValidation(t *testing.T) {
	s := newSite(t)
	good := Plan{ID: "a", Name: "A", Price: 10, Period: "month"}
	for name, plans := range map[string][]Plan{
		"bad id":      {{ID: "A B", Name: "A", Period: "month"}},
		"duplicate":   {good, good},
		"negative":    {{ID: "a", Name: "A", Price: -1, Period: "month"}},
		"period":      {{ID: "a", Name: "A", Period: "week"}},
		"no name":     {{ID: "a", Period: "month"}},
		"pay link":    {{ID: "a", Name: "A", Period: "month", PayLink: "javascript:alert(1)"}},
		"many plans":  make([]Plan, 41),
		"many points": {{ID: "a", Name: "A", Period: "month", Features: make([]string, 25)}},
	} {
		if code, body := s.call("PUT", "/api/v1/landing/plans", plans, nil); code != 400 {
			t.Errorf("%s: %d %s", name, code, body)
		}
	}
	var out []Plan
	if code, body := s.call("PUT", "/api/v1/landing/plans", []Plan{good}, &out); code != 200 || len(out) != 1 || out[0].Features == nil {
		t.Fatalf("%d %s", code, body)
	}
}

func TestAdminContentValidation(t *testing.T) {
	s := newSite(t)
	var c Content
	s.call("GET", "/api/v1/landing/content", nil, &c)
	for name, change := range map[string]func(*Content){
		"accent":   func(c *Content) { c.Brand.Accent = "red" },
		"discount": func(c *Content) { c.Pricing.YearlyDiscount = 95 },
		"section":  func(c *Content) { c.Sections = map[string]bool{"nope": false} },
		"link":     func(c *Content) { c.Footer.Links = []FooterLink{{Label: "x", URL: "javascript:alert(1)"}} },
		"logo":     func(c *Content) { c.Brand.Logo = "../landing.json" },
		"cards":    func(c *Content) { c.Features.Items = make([]Card, 25) },
	} {
		bad := c
		change(&bad)
		if code, body := s.call("PUT", "/api/v1/landing/content", bad, nil); code != 400 {
			t.Errorf("%s: %d %s", name, code, body)
		}
	}
	c.SEO.Title = "  Nodo   TV "
	c.Sections = map[string]bool{"radio": false}
	var out Content
	if code, body := s.call("PUT", "/api/v1/landing/content", c, &out); code != 200 || out.SEO.Title != "Nodo TV" || out.Sections["radio"] {
		t.Fatalf("%d %s", code, body)
	}
}

func TestSettingsKeepTheTelegramTokenSecret(t *testing.T) {
	s := newSite(t)
	in := map[string]any{"enabled": true, "payments": map[string]any{"transfer": map[string]any{"enabled": true, "details": "Banco 1"}},
		"notify": map[string]any{"telegramChat": "42", "telegramToken": "123:ABC", "webhook": ""}}
	var out map[string]any
	if code, body := s.call("PUT", "/api/v1/landing/settings", in, &out); code != 200 || strings.Contains(body, "123:ABC") {
		t.Fatalf("%d %s", code, body)
	}
	if out["notify"].(map[string]any)["telegramSet"] != true {
		t.Fatalf("telegramSet: %v", out)
	}
	// Sent back as GET answered it, with an empty token: the token stays.
	in["notify"] = map[string]any{"telegramChat": "42", "telegramSet": true, "telegramToken": "", "webhook": ""}
	s.call("PUT", "/api/v1/landing/settings", in, nil)
	if s.m.st.Settings.Notify.TelegramToken != "123:ABC" {
		t.Fatal("an empty token removed the saved one")
	}
	in["notify"] = map[string]any{"telegramChat": "42", "clearTelegram": true, "webhook": ""}
	s.call("PUT", "/api/v1/landing/settings", in, nil)
	if s.m.st.Settings.Notify.TelegramToken != "" {
		t.Fatal("clearTelegram kept the token")
	}
}

func TestNotificationsReachTelegramAndTheWebhook(t *testing.T) {
	got := make(chan string, 4)
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		got <- r.URL.Path + " " + string(b)
	}))
	defer fake.Close()
	old := telegramAPI
	telegramAPI = fake.URL
	defer func() { telegramAPI = old }()
	s := newSite(t)
	s.m.st.Settings.Notify = Notify{TelegramToken: "1:X", TelegramChat: "9", Webhook: fake.URL + "/hook"}
	if code, body := s.call("POST", "/api/v1/landing/settings/test", nil, nil); code != 204 {
		t.Fatalf("test: %d %s", code, body)
	}
	<-got
	<-got
	s.call("POST", "/api/sitio/leads", map[string]string{"name": "Ana", "company": "Hotel Sol", "interest": "Hoteles", "email": "ana@sol.gt"}, nil)
	seen := ""
	for range 2 {
		select {
		case m := <-got:
			seen += m + "\n"
		case <-time.After(5 * time.Second):
			t.Fatal("notice not sent")
		}
	}
	if !strings.Contains(seen, "/bot1:X/sendMessage") || !strings.Contains(seen, "Nueva solicitud: Ana (Hotel Sol) — Hoteles") ||
		!strings.Contains(seen, `"event":"lead.new"`) {
		t.Fatalf("notices: %s", seen)
	}
	s.m.st.Settings.Notify.Webhook = "http://127.0.0.1:1/nothing"
	s.m.st.Settings.Notify.TelegramToken = ""
	if code, _ := s.call("POST", "/api/v1/landing/settings/test", nil, nil); code != http.StatusBadGateway {
		t.Fatalf("a failed test answered %d", code)
	}
}

func TestRootServesTheLandingWithItsSEO(t *testing.T) {
	s := newSite(t)
	s.m.index = indexCache{loaded: true, fileFound: true,
		src: []byte(`<html><head><title>Vite</title><meta name="description" content="x"></head><body></body></html>`)}
	s.m.st.Content.SEO.Title = `Nodo <TV> & "radio"`
	s.m.st.Content.SEO.Description = "Canales & radio"
	code, body := s.call("GET", "/", nil, nil)
	if code != 200 || !strings.Contains(body, "<title>Nodo &lt;TV&gt; &amp; &#34;radio&#34;</title>") ||
		!strings.Contains(body, `<meta name="description" content="Canales &amp; radio" />`) {
		t.Fatalf("%d %s", code, body)
	}
	if code, loc := s.call("GET", "/panel/", nil, nil); code != 302 || loc != "/panel" {
		t.Fatalf("/panel/: %d %s", code, loc)
	}
	if code, body := s.call("GET", "/panel", nil, nil); code != 200 || !strings.Contains(strings.ToLower(body), "<html") {
		t.Fatalf("/panel: %d %s", code, body)
	}
	if code, _ := s.call("GET", "/sitio/assets/missing.js", nil, nil); code != 404 {
		t.Fatalf("missing asset: %d", code)
	}
	if code, _ := s.call("GET", "/sitio/some/route", nil, nil); code != 404 {
		t.Fatalf("missing file: %d", code)
	}
	s.m.st.Settings.Enabled = false
	if code, loc := s.call("GET", "/", nil, nil); code != 302 || loc != "/panel" {
		t.Fatalf("site off: %d %s", code, loc)
	}
}
