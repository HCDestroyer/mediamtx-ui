package nodosvc

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"nodo/agent/internal/module"
)

// svc is a service on a test server, with its clock in the test's hands.
type svc struct {
	t   *testing.T
	m   *Module
	srv *httptest.Server
	now time.Time
}

func newSvc(t *testing.T, dir string) *svc {
	t.Helper()
	s := &svc{t: t, now: time.Unix(1797650000, 0)}
	s.m = &Module{now: func() time.Time { return s.now }}
	if err := s.m.Setup(&module.Host{Ctx: context.Background(), Log: slog.New(slog.NewTextHandler(io.Discard, nil)), DataDir: dir}); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	open := func(h http.HandlerFunc) http.HandlerFunc { return h }
	s.m.Routes(module.Router{Mux: mux, Auth: open, Operator: open, Admin: open})
	s.srv = httptest.NewServer(mux)
	t.Cleanup(s.srv.Close)
	return s
}

// admin calls the panel's API and decodes the answer into out.
func (s *svc) admin(method, path string, body any, out any) int {
	s.t.Helper()
	var rd io.Reader
	if b, ok := body.([]byte); ok {
		j, _ := json.Marshal(map[string]string{"data": base64.StdEncoding.EncodeToString(b)})
		rd = bytes.NewReader(j)
	} else if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, s.srv.URL+"/api/v1/service"+path, rd)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		s.t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if out != nil {
		_ = json.Unmarshal(raw, out)
	}
	return resp.StatusCode
}

var nonceN int

// ask is a Nodo's request; it checks the signature of a 200 and returns the answer.
func (s *svc) ask(license, path, nodo string, extra map[string]any) (int, map[string]any) {
	s.t.Helper()
	nonceN++
	req := map[string]any{"nodo": nodo, "version": "v0.7.1", "nonce": fmt.Sprintf("%032x", nonceN), "time": s.now.Unix()}
	for k, v := range extra {
		req[k] = v
	}
	return s.send(license, path, req)
}

func (s *svc) send(license, path string, req map[string]any) (int, map[string]any) {
	s.t.Helper()
	b, _ := json.Marshal(req)
	hr, _ := http.NewRequest(http.MethodPost, s.srv.URL+path, bytes.NewReader(b))
	hr.Header.Set("Authorization", "Bearer "+license)
	resp, err := http.DefaultClient.Do(hr)
	if err != nil {
		s.t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	var out map[string]any
	_ = json.Unmarshal(raw, &out)
	if resp.StatusCode == http.StatusOK {
		sig, _ := base64.StdEncoding.DecodeString(resp.Header.Get("X-Nodo-Firma"))
		if !ed25519.Verify(s.m.key.Public().(ed25519.PublicKey), raw, sig) {
			s.t.Fatalf("%s: answer not signed", path)
		}
		if out["nodo"] != req["nodo"] || out["nonce"] != req["nonce"] {
			s.t.Fatalf("%s: answer for another request: %s", path, raw)
		}
	}
	return resp.StatusCode, out
}

const nodoA, nodoB = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"

func TestServiceCatalogLicensesAndLimits(t *testing.T) {
	dir := t.TempDir()
	s := newSvc(t, dir)

	// The catalog takes addresses the operator writes; duplicates and names missing are refused.
	var e1, e2, e3 Entry
	if code := s.admin("POST", "/catalog", map[string]any{"id": "tv1", "name": " TV  Uno ", "server": "TV.Example:8080/x"}, &e1); code != 201 || e1.Server != "http://tv.example:8080" || e1.Name != "TV Uno" {
		t.Fatalf("add: %d %+v", code, e1)
	}
	if code := s.admin("POST", "/catalog", map[string]any{"name": "Otra", "server": "http://tv.example:8080"}, nil); code != 400 {
		t.Fatalf("same address twice: %d", code)
	}
	if code := s.admin("POST", "/catalog", map[string]any{"server": "http://x.example"}, nil); code != 400 {
		t.Fatalf("no name: %d", code)
	}
	s.admin("POST", "/catalog", map[string]any{"id": "tv2", "name": "TV Dos", "server": "https://dos.example"}, &e2)
	s.admin("POST", "/catalog", map[string]any{"id": "tv3", "name": "TV Tres", "server": "http://tres.example"}, &e3)
	png := []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR\x00\x00\x00\x01\x00\x00\x00\x01\x08\x06\x00\x00\x00\x1f\x15\xc4\x89")
	if code := s.admin("PUT", "/catalog/tv1/logo", png, nil); code != 200 {
		t.Fatalf("logo: %d", code)
	}
	if code := s.admin("PUT", "/catalog/tv2/logo", []byte("<html>no</html>"), nil); code != 400 {
		t.Fatalf("not an image: %d", code)
	}

	// A license is shown once; only its hash is kept.
	var lic licenseView
	if code := s.admin("POST", "/licenses", map[string]any{"client": "Cable Norte", "servers": []string{"tv1", "tv2"}, "maxServers": 1, "maxNodos": 1}, &lic); code != 201 || !strings.HasPrefix(lic.Key, "NODO-") || lic.Hash != "" {
		t.Fatalf("license: %d %+v", code, lic)
	}
	var list []licenseView
	s.admin("GET", "/licenses", nil, &list)
	if len(list) != 1 || list[0].Key != "" || list[0].Hint != lic.Key[len(lic.Key)-4:] {
		t.Fatalf("licenses listed: %+v", list)
	}
	if code := s.admin("POST", "/licenses", map[string]any{"client": "X", "servers": []string{"nope"}}, nil); code != 400 {
		t.Fatalf("license with an unknown server: %d", code)
	}

	// The license sees its servers only, with the logo link on the service.
	if code, _ := s.ask("NODO-WRONG", "/api/v1/relay/catalog", nodoA, nil); code != 401 {
		t.Fatalf("unknown license: %d", code)
	}
	code, a := s.ask(lic.Key, "/api/v1/relay/catalog", nodoA, nil)
	cat, _ := a["catalog"].([]any)
	if code != 200 || len(cat) != 2 {
		t.Fatalf("catalog: %d %v", code, a)
	}
	first := cat[0].(map[string]any)
	if first["id"] != "tv1" || first["server"] != "http://tv.example:8080" || first["logo"] != s.srv.URL+"/api/v1/relay/logos/tv1" {
		t.Fatalf("catalog entry: %v", first)
	}
	if resp, err := http.Get(first["logo"].(string)); err != nil || resp.StatusCode != 200 || resp.Header.Get("Content-Type") != "image/png" {
		t.Fatalf("public logo: %v %v", err, resp)
	}

	// A replayed request gets nothing; a clock far off neither.
	req := map[string]any{"nodo": nodoA, "version": "v0.7.1", "nonce": strings.Repeat("c", 32), "time": s.now.Unix(), "id": "tv1"}
	if code, _ := s.send(lic.Key, "/api/v1/relay/authorize", req); code != 200 {
		t.Fatalf("authorize: %d", code)
	}
	if code, _ := s.send(lic.Key, "/api/v1/relay/authorize", req); code != 409 {
		t.Fatalf("replay: %d", code)
	}
	if code, _ := s.ask(lic.Key, "/api/v1/relay/catalog", nodoA, map[string]any{"time": s.now.Add(-time.Hour).Unix()}); code != 400 {
		t.Fatalf("clock off: %d", code)
	}

	// Limits: one server at a time, servers of the plan only, one Nodo.
	code, a = s.ask(lic.Key, "/api/v1/relay/authorize", nodoA, map[string]any{"id": "tv2"})
	if code != 200 || a["allowed"] != false || a["code"] != "limite_servidores" {
		t.Fatalf("second server: %v", a)
	}
	_, a = s.ask(lic.Key, "/api/v1/relay/authorize", nodoA, map[string]any{"id": "tv3"})
	if a["code"] != "servidor_no_existe" {
		t.Fatalf("server outside the plan: %v", a)
	}
	_, a = s.ask(lic.Key, "/api/v1/relay/authorize", nodoB, map[string]any{"id": "tv1"})
	if a["code"] != "limite_nodos" {
		t.Fatalf("second Nodo: %v", a)
	}
	_, a = s.ask(lic.Key, "/api/v1/relay/catalog", nodoB, nil)
	if c, _ := a["catalog"].([]any); len(c) != 0 {
		t.Fatalf("catalog for a Nodo over the limit: %v", a)
	}
	// Freeing the place lets the new Nodo in.
	if code := s.admin("DELETE", "/nodos/"+lic.ID+"/"+nodoA, nil, nil); code != 204 {
		t.Fatalf("forget Nodo: %d", code)
	}
	_, a = s.ask(lic.Key, "/api/v1/relay/authorize", nodoB, map[string]any{"id": "tv1"})
	if a["allowed"] != true || a["until"].(float64) != float64(s.now.Add(7*24*time.Hour).Unix()) {
		t.Fatalf("Nodo after the place was freed: %v", a)
	}

	// The daily check records the use, and a blocked server goes off.
	_, a = s.ask(lic.Key, "/api/v1/relay/check", nodoB, map[string]any{"servers": []map[string]any{{"id": "tv1", "bytes": 5000, "sessions": 3}}})
	if v := a["servers"].([]any)[0].(map[string]any); v["allowed"] != true {
		t.Fatalf("check: %v", a)
	}
	s.admin("PUT", "/catalog/tv1", map[string]any{"name": "TV Uno", "server": "tv.example:8080", "blocked": true}, nil)
	_, a = s.ask(lic.Key, "/api/v1/relay/check", nodoB, map[string]any{"servers": []map[string]any{{"id": "tv1", "bytes": 700, "sessions": 1}}})
	if v := a["servers"].([]any)[0].(map[string]any); v["allowed"] != false || v["code"] != "servidor_bloqueado" {
		t.Fatalf("blocked: %v", a)
	}
	var use []Usage
	s.admin("GET", "/usage", nil, &use)
	if len(use) != 1 || use[0].Bytes != 5700 || use[0].Sessions != 4 || use[0].Server != "tv1" || use[0].Nodo != nodoB {
		t.Fatalf("use: %+v", use)
	}

	// An expired license refuses everything; the authorization never outlives the license.
	s.admin("PUT", "/catalog/tv1", map[string]any{"name": "TV Uno", "server": "tv.example:8080"}, nil)
	s.admin("PUT", "/licenses/"+lic.ID, map[string]any{"client": "Cable Norte", "servers": []string{"tv1"}, "maxServers": 1, "maxNodos": 1, "until": s.now.Add(48 * time.Hour).Unix()}, nil)
	_, a = s.ask(lic.Key, "/api/v1/relay/authorize", nodoB, map[string]any{"id": "tv1"})
	if a["until"].(float64) != float64(s.now.Add(48*time.Hour).Unix()) {
		t.Fatalf("authorization past the license: %v", a)
	}
	s.now = s.now.Add(72 * time.Hour)
	_, a = s.ask(lic.Key, "/api/v1/relay/authorize", nodoB, map[string]any{"id": "tv1"})
	if a["code"] != "licencia_vencida" {
		t.Fatalf("expired license: %v", a)
	}

	// Rotating the key: the old one is unknown at once.
	var rot licenseView
	s.admin("POST", "/licenses/"+lic.ID+"/rotate", nil, &rot)
	if code, _ := s.ask(lic.Key, "/api/v1/relay/catalog", nodoB, nil); code != 401 || rot.Key == lic.Key || rot.Key == "" {
		t.Fatalf("old key after rotate: %d", code)
	}

	// Everything, key included, survives a restart.
	var before settingsView
	s.admin("GET", "/settings", nil, &before)
	s2 := newSvc(t, dir)
	var after settingsView
	s2.admin("GET", "/settings", nil, &after)
	var cat2 []entryView
	s2.admin("GET", "/catalog", nil, &cat2)
	if after.PublicKey != before.PublicKey || len(before.PublicKey) != 44 || len(cat2) != 3 {
		t.Fatalf("after restart: %q %q %d", before.PublicKey, after.PublicKey, len(cat2))
	}
}

func TestServiceRateLimits(t *testing.T) {
	s := newSvc(t, t.TempDir())
	var lic licenseView
	s.admin("POST", "/licenses", map[string]any{"client": "Cable Norte"}, &lic)

	// A license gets licensePerMinute requests a minute; then 429 with Retry-After, until the minute ends.
	for i := 0; i < licensePerMinute; i++ {
		if code, _ := s.ask(lic.Key, "/api/v1/relay/catalog", nodoA, nil); code != 200 {
			t.Fatalf("request %d: %d", i, code)
		}
	}
	nonceN++
	b, _ := json.Marshal(map[string]any{"nodo": nodoA, "version": "v1", "nonce": fmt.Sprintf("%032x", nonceN), "time": s.now.Unix()})
	req, _ := http.NewRequest(http.MethodPost, s.srv.URL+"/api/v1/relay/catalog", bytes.NewReader(b))
	req.Header.Set("Authorization", "Bearer "+lic.Key)
	resp, err := http.DefaultClient.Do(req)
	if err != nil || resp.StatusCode != http.StatusTooManyRequests || resp.Header.Get("Retry-After") == "" {
		t.Fatalf("over the limit: %v %v", err, resp)
	}
	resp.Body.Close()
	s.now = s.now.Add(time.Minute)
	if code, _ := s.ask(lic.Key, "/api/v1/relay/catalog", nodoA, nil); code != 200 {
		t.Fatalf("next minute: %d", code)
	}

	// An address that tries unknown licenses waits until the minute ends; the good license behind it does not.
	for i := 0; i < failuresPerMinute; i++ {
		if code, _ := s.ask(fmt.Sprintf("NODO-GUESS-%d", i), "/api/v1/relay/catalog", nodoB, nil); code != 401 {
			t.Fatalf("guess %d: %d", i, code)
		}
	}
	if code, _ := s.ask("NODO-GUESS-X", "/api/v1/relay/catalog", nodoB, nil); code != http.StatusTooManyRequests {
		t.Fatalf("address after too many guesses: %d", code)
	}
	if code, _ := s.ask(lic.Key, "/api/v1/relay/catalog", nodoA, nil); code != 200 {
		t.Fatalf("a good license behind that address: %d", code)
	}
	s.now = s.now.Add(time.Minute)
	if code, _ := s.ask("NODO-GUESS-X", "/api/v1/relay/catalog", nodoB, nil); code != 401 {
		t.Fatalf("address after the minute: %d", code)
	}
}

func TestServiceListsAreNeverNull(t *testing.T) {
	s := newSvc(t, t.TempDir())
	for _, path := range []string{"/catalog", "/licenses", "/nodos", "/usage"} {
		var raw json.RawMessage
		s.admin("GET", path, nil, &raw)
		if string(raw) != "[]" {
			t.Errorf("%s on a new service: %s", path, raw)
		}
	}
}
