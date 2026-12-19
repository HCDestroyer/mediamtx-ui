package iptv

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"nodo/agent/internal/module"
	"nodo/agent/modules/nodosvc"
)

// TestNodoAgainstTheRealService runs this Nodo's client against the «Servicio» edition's module: the catalog,
// the license written in the panel, authorizing, the TVs' list and the daily check with use.
func TestNodoAgainstTheRealService(t *testing.T) {
	svc := &nodosvc.Module{}
	if err := svc.Setup(&module.Host{Ctx: context.Background(), Log: slog.New(slog.NewTextHandler(io.Discard, nil)), DataDir: t.TempDir()}); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	open := func(h http.HandlerFunc) http.HandlerFunc { return h }
	svc.Routes(module.Router{Mux: mux, Auth: open, Operator: open, Admin: open})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	admin := func(method, path string, body any, out any) {
		t.Helper()
		var rd io.Reader
		if b, ok := body.([]byte); ok {
			j, _ := json.Marshal(map[string]string{"data": base64.StdEncoding.EncodeToString(b)})
			rd = bytes.NewReader(j)
		} else if body != nil {
			b, _ := json.Marshal(body)
			rd = bytes.NewReader(b)
		}
		req, _ := http.NewRequest(method, srv.URL+"/api/v1/service"+path, rd)
		resp, err := http.DefaultClient.Do(req)
		if err != nil || resp.StatusCode >= 300 {
			t.Fatalf("%s %s: %v %v", method, path, err, resp)
		}
		defer resp.Body.Close()
		if out != nil {
			_ = json.NewDecoder(resp.Body).Decode(out)
		}
	}
	admin("POST", "/catalog", map[string]any{"id": "norte", "name": "TV Norte", "server": "http://tv.example:8080"}, nil)
	admin("PUT", "/catalog/norte/logo", []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR\x00\x00\x00\x01\x00\x00\x00\x01\x08\x06\x00\x00\x00\x1f\x15\xc4\x89"), nil)
	var lic struct{ ID, Key string }
	admin("POST", "/licenses", map[string]any{"client": "Cable Norte", "maxServers": 2}, &lic)
	var set struct{ PublicKey string }
	admin("GET", "/settings", nil, &set)

	// The Nodo build carries the service's address and public key.
	serviceURL, serviceKey = srv.URL, set.PublicKey
	t.Cleanup(func() { serviceURL, serviceKey = "", "" })
	m, _ := newModule(t)
	cat, err := m.fetchCatalog(context.Background(), lic.Key)
	if err != nil || len(cat) != 1 || cat[0].Name != "TV Norte" || !cat[0].Logo {
		t.Fatalf("catalog: %v %+v", err, cat)
	}
	if code, body := putRelay(t, m, lic.Key, "norte"); code != http.StatusOK {
		t.Fatalf("authorize: %d %s", code, body)
	}
	if o, ok := m.relayOriginOf("norte"); !ok || o != "http://tv.example:8080" {
		t.Fatalf("authorized server: %q %v", o, ok)
	}
	if items := m.activeRelayServers(); len(items) != 1 || items[0].Name != "TV Norte" {
		t.Fatalf("TVs' list: %+v", items)
	}
	m.relayCount("norte", 4096, 2)
	if err := m.checkRelay(context.Background()); err != nil {
		t.Fatal(err)
	}
	var use []nodosvc.Usage
	admin("GET", "/usage", nil, &use)
	if len(use) != 1 || use[0].Bytes != 4096 || use[0].Sessions != 2 || use[0].Nodo != m.nodoID() {
		t.Fatalf("use the service got: %+v", use)
	}
	var seen []nodosvc.Seen
	admin("GET", "/nodos", nil, &seen)
	if len(seen) != 1 || seen[0].Servers["norte"] == 0 {
		t.Fatalf("Nodo seen: %+v", seen)
	}

	// Blocking the server in the service turns it off in the Nodo at the next check.
	admin("PUT", "/catalog/norte", map[string]any{"name": "TV Norte", "server": "http://tv.example:8080", "blocked": true}, nil)
	if err := m.checkRelay(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, ok := m.relayOriginOf("norte"); ok {
		t.Fatal("a server blocked in the service still works in the Nodo")
	}
}
