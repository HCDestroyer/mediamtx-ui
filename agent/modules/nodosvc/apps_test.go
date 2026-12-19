package nodosvc

import (
	"encoding/json"
	"net/http"
	"net/url"
	"testing"
)

func (s *svc) apps(path string) (int, map[string]any, http.Header) {
	s.t.Helper()
	resp, err := http.Get(s.srv.URL + path)
	if err != nil {
		s.t.Fatal(err)
	}
	defer resp.Body.Close()
	var out map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&out)
	return resp.StatusCode, out, resp.Header
}

func TestAppsCheckTheAddressTyped(t *testing.T) {
	s := newSvc(t, t.TempDir())
	s.admin("POST", "/catalog", map[string]any{"id": "mt", "name": "Montaña TV", "server": "http://tv.example:8080", "apps": true}, nil)
	s.admin("POST", "/catalog", map[string]any{"id": "web", "name": "Web TV", "server": "https://web.example", "apps": true}, nil)
	s.admin("POST", "/catalog", map[string]any{"id": "hidden", "name": "Solo Nodo", "server": "http://10.0.0.1:8080"}, nil)
	s.admin("POST", "/catalog", map[string]any{"id": "vet", "name": "Vetado", "server": "http://10.0.0.2:8080", "apps": true, "blocked": true}, nil)

	for typed, want := range map[string]string{
		"tv.example:8080":                    "http://tv.example:8080",
		"http://TV.example:8080/":            "http://tv.example:8080",
		"tv.example":                         "http://tv.example:8080", // the only enabled server on that host
		"https://web.example/player_api.php": "https://web.example",
		"web.example:443":                    "https://web.example",
	} {
		code, out, h := s.apps("/api/v1/apps/check?app=webos&server=" + url.QueryEscape(typed))
		if code != 200 || out["disponible"] != true || out["url"] != want || h.Get("Access-Control-Allow-Origin") != "*" {
			t.Fatalf("%s: %d %v", typed, code, out)
		}
	}
	for _, typed := range []string{"tv.example:9090", "10.0.0.1:8080", "10.0.0.2:8080", "otro.example", "", "a b"} {
		code, out, _ := s.apps("/api/v1/apps/check?app=tizen&server=" + url.QueryEscape(typed))
		if code != 200 || out["disponible"] != false || out["url"] != nil || out["nombre"] != nil || out["mensaje"] == nil {
			t.Fatalf("%q: %d %v", typed, code, out)
		}
	}

	var use []Usage
	s.admin("GET", "/usage", nil, &use)
	n := int64(0)
	for _, u := range use {
		if u.License != AppsLicense || u.Nodo != "webos" {
			t.Fatalf("use: %+v", use)
		}
		n += u.Sessions
	}
	if n != 5 {
		t.Fatalf("sessions: %d (%+v)", n, use)
	}
}

func TestOperatorChecksAnAddressWithoutCountingUse(t *testing.T) {
	s := newSvc(t, t.TempDir())
	s.admin("POST", "/catalog", map[string]any{"id": "mt", "name": "Montaña TV", "server": "http://tv.example:8080", "apps": true}, nil)
	var out map[string]any
	if code := s.admin("GET", "/apps/check?server=tv.example", nil, &out); code != 200 || out["disponible"] != true || out["id"] != "mt" {
		t.Fatalf("check: %d %v", code, out)
	}
	if s.admin("GET", "/apps/check?server=otro.example", nil, &out); out["disponible"] != false {
		t.Fatalf("not enabled: %v", out)
	}
	var use []Usage
	if s.admin("GET", "/usage", nil, &use); len(use) != 0 {
		t.Fatalf("the operator's check counted use: %+v", use)
	}
}

func TestAppsUseIsWrittenOnCloseAtTheLatest(t *testing.T) {
	dir := t.TempDir()
	s := newSvc(t, dir)
	s.admin("POST", "/catalog", map[string]any{"id": "mt", "name": "Montaña TV", "server": "http://tv.example:8080", "apps": true}, nil)
	for i := 0; i < 3; i++ {
		s.apps("/api/v1/apps/check?app=tizen&server=tv.example:8080")
	}
	s.m.Close()
	again := newSvc(t, dir)
	var use []Usage
	again.admin("GET", "/usage", nil, &use)
	if len(use) != 1 || use[0].Sessions != 3 || use[0].Nodo != "tizen" {
		t.Fatalf("use after a restart: %+v", use)
	}
}

func TestAppsAreRateLimitedPerAddress(t *testing.T) {
	s := newSvc(t, t.TempDir())
	for i := 0; i < appsPerMinute; i++ {
		if code, _, _ := s.apps("/api/v1/apps/check?server=x"); code != 200 {
			t.Fatalf("request %d: %d", i, code)
		}
	}
	if code, _, h := s.apps("/api/v1/apps/check?server=x"); code != 429 || h.Get("Retry-After") == "" {
		t.Fatalf("over the limit: %d", code)
	}
}
