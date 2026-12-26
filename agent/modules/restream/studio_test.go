package restream

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"nodo/agent/internal/module"
	"nodo/agent/internal/svclicense"
	"nodo/agent/modules/nodosvc"
)

type listening struct{ module.Streams }

func (listening) Channels() []module.Channel { return nil }
func (listening) Inputs(string) []string {
	return []string{"srt://:7001#mode=listener&latency=500", "udp://239.0.0.1:1234", "srtla://:5000#latency=4000&passphrase=abcdefghij&streamid=x"}
}

// studio calls the API of the studios.
func (s *suite) studio(method, path, key string, body, out any) int {
	s.t.Helper()
	b, _ := json.Marshal(body)
	req, _ := http.NewRequest(method, s.api.URL+"/api/v1/studio"+path, bytes.NewReader(b))
	if key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		s.t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if out != nil && json.Unmarshal(raw, out) != nil {
		s.t.Fatalf("%s %s: %d %s", method, path, resp.StatusCode, raw)
	}
	if strings.Contains(string(raw), "the-secret-key") {
		s.t.Errorf("%s %s gives the key of a platform: %s", method, path, raw)
	}
	return resp.StatusCode
}

func TestAStudioHandlesOnlyItsBroadcast(t *testing.T) {
	s := newSuite(t, t.TempDir(), nil)
	s.m.mu.Lock()
	s.m.streams = listening{}
	s.m.mu.Unlock()
	var d1, d2 DestinationView
	s.call("POST", "/destinations", map[string]string{"name": "Canal", "platform": "youtube", "url": "rtmp://127.0.0.1:1/live", "key": "the-secret-key"}, &d1)
	s.call("POST", "/destinations", map[string]string{"name": "Página", "platform": "facebook", "url": "rtmp://127.0.0.1:1/live", "key": "the-secret-key"}, &d2)
	var b, other BroadcastView
	mine := map[string]any{"name": "Noticias", "source": Source{"service", "one"}, "targets": []Target{{ID: d1.ID}, {ID: d2.ID, Off: true}}, "quality": Quality{Mode: ModeAuto}}
	if code := s.call("POST", "/broadcasts", mine, &b); code != http.StatusCreated {
		t.Fatalf("broadcast: %d", code)
	}
	mine["name"] = "Otra"
	s.call("POST", "/broadcasts", mine, &other)

	var c struct{ Code string }
	if code := s.call("POST", "/broadcasts/"+b.ID+"/studios", nil, &c); code != http.StatusCreated || len(c.Code) != codeLength {
		t.Fatalf("code: %d %q", code, c.Code)
	}
	var got struct {
		Key    string
		Studio studioState
	}
	typed := strings.ToLower(c.Code[:4] + "-" + c.Code[4:]) // as a person writes it
	if code := s.studio("POST", "/pair", "", map[string]string{"code": typed, "name": "Cabina"}, &got); code != http.StatusCreated {
		t.Fatalf("pair: %d", code)
	}
	if code := s.studio("POST", "/pair", "", map[string]string{"code": c.Code}, nil); code != http.StatusForbidden {
		t.Errorf("the code works twice: %d", code)
	}
	want := []string{"srtla://{host}:5000?latency=4000&passphrase=abcdefghij&streamid=x", "srt://{host}:7001?latency=500"}
	if got.Studio.Name != "Noticias" || !slices.Equal(got.Studio.Receive, want) || got.Studio.Links || len(got.Studio.Targets) != 2 || !got.Studio.Targets[1].Off {
		t.Errorf("state: %+v", got.Studio)
	}
	if code := s.studio("GET", "", "", nil, nil); code != http.StatusUnauthorized {
		t.Errorf("without a key: %d", code)
	}

	var v studioState
	change := map[string]any{"title": "Edición de la noche", "targets": []map[string]any{{"id": d2.ID, "off": false, "title": "En la página"}}}
	if code := s.studio("PUT", "", got.Key, change, &v); code != http.StatusOK || v.Title != "Edición de la noche" || v.Targets[1].Off || v.Targets[1].Title != "En la página" {
		t.Errorf("change: %d %+v", code, v)
	}
	if code := s.studio("PUT", "", got.Key, map[string]any{"targets": []map[string]any{{"id": "nobody", "off": true}}}, nil); code != http.StatusNotFound {
		t.Errorf("an unknown destination: %d", code)
	}
	// A server of its own, by its address.
	server := map[string]any{"name": "Mi servidor", "url": "rtmp://127.0.0.1:1/live", "key": "the-secret-key"}
	if code := s.studio("POST", "/targets", got.Key, server, &v); code != http.StatusOK || len(v.Targets) != 3 || !v.Targets[2].Own || !v.Targets[2].HasKey || v.Targets[0].Own || v.Targets[0].URL != "" {
		t.Fatalf("a server of its own: %d %+v", code, v.Targets)
	}
	own := "/targets/" + v.Targets[2].ID
	for _, bad := range []struct {
		path string
		body map[string]any
		code int
	}{
		{own, map[string]any{"name": "Mi servidor", "url": "rtmp://127.0.0.1:2/other"}, http.StatusBadRequest}, // its key would go elsewhere
		{own, map[string]any{"name": "Mi servidor", "url": "http://127.0.0.1/"}, http.StatusBadRequest},
		{"/targets/" + d1.ID, map[string]any{"name": "x", "url": "rtmp://127.0.0.1:2/other", "key": "k"}, http.StatusNotFound},
	} {
		if code := s.studio("PUT", bad.path, got.Key, bad.body, nil); code != bad.code {
			t.Errorf("%s %v: %d", bad.path, bad.body, code)
		}
	}
	if code := s.studio("PUT", own, got.Key, map[string]any{"name": "Otro nombre", "url": "rtmp://127.0.0.1:1/live"}, &v); code != http.StatusOK || v.Targets[2].Name != "Otro nombre" || !v.Targets[2].HasKey {
		t.Errorf("its name: %d %+v", code, v.Targets)
	}
	if code := s.studio("DELETE", "/targets/"+d1.ID, got.Key, nil, nil); code != http.StatusNotFound {
		t.Errorf("it removes what the panel added: %d", code)
	}
	if code := s.studio("DELETE", own, got.Key, nil, &v); code != http.StatusOK || len(v.Targets) != 2 {
		t.Errorf("it is not removed: %d %+v", code, v.Targets)
	}
	live := func() bool { v, _ := s.m.broadcastView(b.ID); return v.Live }
	if code := s.studio("POST", "/start", got.Key, nil, nil); code != http.StatusOK || !live() {
		t.Errorf("it did not start: %d", code)
	}
	if code := s.studio("POST", "/stop", got.Key, nil, nil); code != http.StatusOK || live() {
		t.Errorf("it did not stop: %d", code)
	}
	if o, _ := s.m.broadcastView(other.ID); o.Title != "" || o.Live {
		t.Errorf("another broadcast changed: %+v", o.Broadcast)
	}

	var list struct{ Studios []map[string]any }
	s.call("GET", "/studios", nil, &list)
	if len(list.Studios) != 1 || list.Studios[0]["name"] != "Cabina" || list.Studios[0]["hash"] != nil || list.Studios[0]["seen"] == nil {
		t.Fatalf("studios: %+v", list.Studios)
	}
	s.call("DELETE", "/studios/"+list.Studios[0]["id"].(string), nil, nil)
	if code := s.studio("GET", "", got.Key, nil, nil); code != http.StatusUnauthorized {
		t.Errorf("a studio that was taken away still enters: %d", code)
	}
	for range maxTries {
		s.studio("POST", "/pair", "", map[string]string{"code": "AAAAAAAA"}, nil)
	}
	if code := s.studio("POST", "/pair", "", map[string]string{"code": "AAAAAAAA"}, nil); code != http.StatusTooManyRequests {
		t.Errorf("codes can be guessed without waiting: %d", code)
	}
}

func TestTheLicenseSaysHowManyStreamsByLinks(t *testing.T) {
	svc := &nodosvc.Module{}
	if err := svc.Setup(&module.Host{Ctx: context.Background(), Log: slog.New(slog.NewTextHandler(io.Discard, nil)), DataDir: t.TempDir()}); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	free := func(h http.HandlerFunc) http.HandlerFunc { return h }
	svc.Routes(module.Router{Mux: mux, Auth: free, Operator: free, Admin: free})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	admin := func(method, path string, body, out any) {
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
	var without, with struct{ ID, Key string }
	admin("POST", "/licenses", map[string]any{"client": "Solo TV"}, &without)
	admin("POST", "/licenses", map[string]any{"client": "Móvil", "bonding": map[string]int{"streams": 2}}, &with)
	var set struct{ PublicKey string }
	admin("GET", "/settings", nil, &set)

	dir := t.TempDir()
	s := newSuite(t, dir, nil)
	ask := func(method, path string, body any) (v licenseView) {
		s.call(method, "/license"+path, body, &v)
		return v
	}
	if v := ask("GET", "", nil); v.Mode != modeNone || v.CanCheck || s.m.lic.limit() != 0 {
		t.Fatalf("without a license: %+v, %d", v, s.m.lic.limit())
	}
	svclicense.URL, svclicense.Key = srv.URL, set.PublicKey
	t.Cleanup(func() { svclicense.URL, svclicense.Key = "", "" })
	if v := ask("PUT", "", map[string]string{"key": without.Key}); v.Mode != modeLapsed || v.Code != "sin_enlaces" || v.Message == "" || s.m.lic.limit() != 0 {
		t.Errorf("a license of something else: %+v", v)
	}
	if v := ask("PUT", "", map[string]string{"key": with.Key}); v.Mode != modeActive || v.Hint != with.Key[len(with.Key)-4:] || s.m.lic.limit() != 2 {
		t.Errorf("the license: %+v", v)
	}
	again := newSuite(t, dir, nil)
	if again.m.lic.limit() != 2 {
		t.Error("the license is forgotten when the agent starts again")
	}
	svclicense.URL = "http://127.0.0.1:1" // the service does not answer: what it said holds
	if v := ask("POST", "/check", nil); v.Mode != modeActive || v.Error == "" || s.m.lic.limit() != 2 {
		t.Errorf("the service does not answer: %+v", v)
	}
	s.m.keepLicense(func(l *license) { l.Until = time.Now().Unix() - 1 })
	if s.m.lic.limit() != 0 {
		t.Error("it holds after its end")
	}
	svclicense.URL = srv.URL
	admin("PUT", "/licenses/"+with.ID, map[string]any{"client": "Móvil", "bonding": map[string]int{"streams": 0}}, nil)
	if v := ask("POST", "/check", nil); v.Mode != modeActive || s.m.lic.limit() != -1 {
		t.Errorf("without a limit: %+v", v)
	}
	if v := ask("DELETE", "", nil); v.Mode != modeNone || v.Hint != "" {
		t.Errorf("taken away: %+v", v)
	}
}
