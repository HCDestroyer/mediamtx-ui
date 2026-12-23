package radio

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"nodo/agent/internal/module"
	"nodo/agent/modules/nodosvc"
)

func (s *suite) license() licenseView { return s.licenseCall("GET", "/api/v1/radio/license", nil) }

// licenseCall sends a license request and returns the view it answers.
func (s *suite) licenseCall(method, path string, body any) licenseView {
	var v licenseView
	s.call(method, path, body, &v)
	return v
}

func (s *suite) demo() {
	s.m.lic.mu.Lock()
	s.m.lic.lic = license{}
	s.m.lic.mu.Unlock()
}

// TestDemo: without a license there is one station, one output and ten listeners.
func TestDemo(t *testing.T) {
	s := newSuite(t)
	s.demo()
	if v := s.license(); v.Mode != modeDemo || v.Limits != demoPlan {
		t.Fatalf("license %+v", v)
	}
	st := s.station("one")
	if code := s.call("POST", "/api/v1/radio/stations", Station{ID: "two", Name: "Two"}, nil); code != http.StatusForbidden {
		t.Fatalf("second station in the demo: %d", code)
	}
	st.Outputs = []Output{{ID: "one-a", Codec: "aac", Kbps: 48}, {ID: "one-b", Codec: "mp3", Kbps: 64}}
	if code := s.call("PUT", "/api/v1/radio/stations/one", st, nil); code != http.StatusForbidden {
		t.Fatalf("two outputs in the demo: %d", code)
	}
	st.Outputs = st.Outputs[:1]
	if code := s.call("PUT", "/api/v1/radio/stations/one", st, nil); code != http.StatusOK {
		t.Fatalf("one output in the demo: %d", code)
	}
	addr, _ := s.addrs()
	src := startSource(t, addr, "one", st.Inputs[0].Password, 3)
	defer src.close()
	waitFor(t, "on the air", func() bool { return s.live("one").OnAir })
	for range demoPlan.Listeners {
		listen(t, addr, "one", false)
	}
	waitFor(t, "ten listeners", func() bool { return s.live("one").Listeners == demoPlan.Listeners })
	c, _, status := icecast(t, addr, "one", "", "GET")
	c.Close()
	if !bytes.Contains([]byte(status), []byte("503")) {
		t.Fatalf("eleventh listener: %q", status)
	}
}

// TestLicenseFromTheService runs the radio's license against the «Servicio» edition's module: the plan, the
// listeners' peak reported, a suspended license that freezes new stations without taking any off the air.
func TestLicenseFromTheService(t *testing.T) {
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
		b, _ := json.Marshal(body)
		req, _ := http.NewRequest(method, srv.URL+"/api/v1/service"+path, bytes.NewReader(b))
		resp, err := http.DefaultClient.Do(req)
		if err != nil || resp.StatusCode >= 300 {
			t.Fatalf("%s %s: %v %v", method, path, err, resp)
		}
		defer resp.Body.Close()
		if out != nil {
			_ = json.NewDecoder(resp.Body).Decode(out)
		}
	}
	var tvOnly, lic struct{ ID, Key string }
	admin("POST", "/licenses", map[string]any{"client": "Solo TV"}, &tvOnly)
	admin("POST", "/licenses", map[string]any{"client": "Radio Norte", "radio": map[string]int{"stations": 2, "listeners": 100, "outputs": 1}}, &lic)
	var set struct{ PublicKey string }
	admin("GET", "/settings", nil, &set)
	serviceURL, serviceKey = srv.URL, set.PublicKey
	t.Cleanup(func() { serviceURL, serviceKey = "", "" })

	s := newSuite(t)
	s.demo()
	var v licenseView
	// A license without the radio stays limited and says why.
	v = s.licenseCall("PUT", "/api/v1/radio/license", map[string]string{"key": tvOnly.Key})
	if v.Mode != modeLapsed || v.Code != "sin_radio" || v.Limits != demoPlan {
		t.Fatalf("TV license: %+v", v)
	}
	v = s.licenseCall("PUT", "/api/v1/radio/license", map[string]string{"key": lic.Key})
	if v.Mode != modeActive || v.Limits != (Plan{Stations: 2, Listeners: 100, Outputs: 1}) || v.Until < time.Now().Add(6*24*time.Hour).Unix() {
		t.Fatalf("radio license: %+v", v)
	}
	if v.Hint != lic.Key[len(lic.Key)-4:] {
		t.Fatalf("hint %q", v.Hint)
	}
	s.station("a")
	s.station("b")
	if code := s.call("POST", "/api/v1/radio/stations", Station{ID: "c", Name: "C"}, nil); code != http.StatusForbidden {
		t.Fatalf("third station: %d", code)
	}
	var seen []nodosvc.Seen
	admin("GET", "/nodos", nil, &seen)
	found := false
	for _, x := range seen {
		found = found || (x.License == lic.ID && x.Radio != nil && x.Radio.Until > 0 && x.Radio.Stations == 0)
	}
	if !found {
		t.Fatalf("Nodo seen: %+v", seen)
	}

	// Suspended: the stations stay, nothing new, and the panel learns why.
	admin("PUT", "/licenses/"+lic.ID, map[string]any{"client": "Radio Norte", "suspended": true, "radio": map[string]int{"stations": 5}}, nil)
	v = s.licenseCall("POST", "/api/v1/radio/license/check", nil)
	if v.Mode != modeLapsed || v.Code != "licencia_vencida" || v.Limits.Stations != 2 {
		t.Fatalf("suspended: %+v", v)
	}
	s.call("DELETE", "/api/v1/radio/stations/b", nil, nil)
	if code := s.call("POST", "/api/v1/radio/stations", Station{ID: "c", Name: "C"}, nil); code != http.StatusForbidden {
		t.Fatalf("new station while suspended: %d", code)
	}
	if _, _, ok := s.m.lookup("a"); !ok {
		t.Fatal("a station went off when the license lapsed")
	}
	// Back on: the new plan applies.
	admin("PUT", "/licenses/"+lic.ID, map[string]any{"client": "Radio Norte", "radio": map[string]int{"stations": 5}}, nil)
	v = s.licenseCall("POST", "/api/v1/radio/license/check", nil)
	if v.Mode != modeActive || v.Limits.Stations != 5 || v.Limits.Listeners != 0 {
		t.Fatalf("back on: %+v", v)
	}
	// A service that stops answering keeps the plan.
	srv.Close()
	v = s.licenseCall("POST", "/api/v1/radio/license/check", nil)
	if v.Mode != modeActive || v.Error == "" {
		t.Fatalf("no answer: %+v", v)
	}
	v = s.licenseCall("DELETE", "/api/v1/radio/license", nil)
	if v.Mode != modeDemo || v.Hint != "" {
		t.Fatalf("removed: %+v", v)
	}
}
