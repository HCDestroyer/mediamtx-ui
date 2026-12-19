package nodosvc

import (
	"encoding/json"
	"net/http"
	"strings"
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

func TestAppsSeeOnlyTheServersMarkedForThem(t *testing.T) {
	s := newSvc(t, t.TempDir())
	s.admin("POST", "/catalog", map[string]any{"id": "mt", "name": "Montaña TV", "server": "http://tv.example:8080", "apps": true}, nil)
	s.admin("POST", "/catalog", map[string]any{"id": "hidden", "name": "Solo Nodo", "server": "http://10.0.0.1:8080"}, nil)
	s.admin("POST", "/catalog", map[string]any{"id": "vet", "name": "Vetado", "server": "http://10.0.0.2:8080", "apps": true, "blocked": true}, nil)

	code, out, h := s.apps("/api/v1/apps/servers")
	if code != 200 || h.Get("Access-Control-Allow-Origin") != "*" {
		t.Fatalf("list: %d %v", code, h)
	}
	raw, _ := json.Marshal(out)
	if !strings.Contains(string(raw), "Montaña TV") || strings.Contains(string(raw), "Solo Nodo") || strings.Contains(string(raw), "Vetado") ||
		strings.Contains(string(raw), "tv.example") {
		t.Fatalf("the list shows what it should not: %s", raw)
	}

	code, out, _ = s.apps("/api/v1/apps/connect?id=mt&app=webos")
	if code != 200 || out["url"] != "http://tv.example:8080" {
		t.Fatalf("connect: %d %v", code, out)
	}
	for _, id := range []string{"hidden", "vet", "nope", "../x"} {
		if code, out, _ := s.apps("/api/v1/apps/connect?id=" + id + "&app=tizen"); code != 404 || out["url"] != nil {
			t.Fatalf("connect %s: %d %v", id, code, out)
		}
	}

	var use []Usage
	s.admin("GET", "/usage", nil, &use)
	if len(use) != 1 || use[0].License != AppsLicense || use[0].Nodo != "webos" || use[0].Server != "mt" || use[0].Sessions != 1 {
		t.Fatalf("use: %+v", use)
	}
}

func TestAppsUseIsWrittenOnCloseAtTheLatest(t *testing.T) {
	dir := t.TempDir()
	s := newSvc(t, dir)
	s.admin("POST", "/catalog", map[string]any{"id": "mt", "name": "Montaña TV", "server": "http://tv.example:8080", "apps": true}, nil)
	for i := 0; i < 3; i++ {
		s.apps("/api/v1/apps/connect?id=mt&app=tizen")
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
		if code, _, _ := s.apps("/api/v1/apps/servers"); code != 200 {
			t.Fatalf("request %d: %d", i, code)
		}
	}
	if code, _, h := s.apps("/api/v1/apps/servers"); code != 429 || h.Get("Retry-After") == "" {
		t.Fatalf("over the limit: %d", code)
	}
}
