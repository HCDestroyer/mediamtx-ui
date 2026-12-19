package iptv

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeXtream is another panel: its API, a playlist that redirects like many panels do, and a segment.
func fakeXtream(t *testing.T) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("GET /player_api.php", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("username") != "ana" || r.URL.Query().Get("secret") != "" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if r.URL.Query().Get("action") == "get_live_streams" {
			host := "http://" + r.Host
			_, _ = w.Write([]byte(`[{"stream_id":7,"name":"Uno","stream_icon":"` + host + `/logo.png","direct_source":"` + host + `/raw"}]`))
			return
		}
		_, _ = w.Write([]byte(`{"user_info":{"auth":1,"status":"Active"},"server_info":{"url":"` + r.Host + `","port":"80"},"action":"` + r.URL.Query().Get("action") + `"}`))
	})
	mux.HandleFunc("GET /logo.png", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write([]byte("PNG"))
	})
	mux.HandleFunc("GET /live/ana/clave/7.m3u8", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/auth/xyz/index.m3u8", http.StatusFound)
	})
	mux.HandleFunc("GET /auth/xyz/index.m3u8", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/x-mpegurl")
		_, _ = w.Write([]byte("#EXTM3U\n#EXT-X-KEY:METHOD=AES-128,URI=\"key.bin\"\n#EXTINF:10,\nseg1.ts\n"))
	})
	mux.HandleFunc("GET /auth/xyz/seg1.ts", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "video/mp2t")
		_, _ = w.Write([]byte("TSDATA"))
	})
	s := httptest.NewServer(mux)
	t.Cleanup(s.Close)
	return s
}

func TestXtreamRelayOnlyToListedServers(t *testing.T) {
	relayLoopbackOK = true
	t.Cleanup(func() { relayLoopbackOK = false })
	m, _ := newModule(t)
	panel := fakeXtream(t)
	nodo := httptest.NewServer(m.Handler())
	defer nodo.Close()
	get := func(path string) (int, string, http.Header) {
		resp, err := http.Get(nodo.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(b), resp.Header
	}
	api := "/tv/xc/api?s=p1&username=ana&password=clave&action=get_live_streams&secret=x"

	// Not chosen: refused, with the words the TV shows.
	if code, body, _ := get(api); code != http.StatusForbidden || !strings.Contains(body, "xtream_no_permitido") {
		t.Fatalf("unlisted server: %d %s", code, body)
	}
	seedCatalog(m, CatalogServer{ID: "p1", Name: "Panel", Server: panel.URL})
	c := m.config()
	c.XtreamRelay = []string{"p1"}
	if _, err := m.setConfig(c); err != nil {
		t.Fatal(err)
	}
	// Listed but not authorized by the Nodo service: still refused.
	if code, _, _ := get(api); code != http.StatusForbidden {
		t.Fatalf("listed, not authorized: %d", code)
	}
	grant(m, "p1", time.Hour)
	// Listed: the API answers, and only the fields an Xtream player sends go through ("secret" stays behind). The
	// answer names nothing of the server: no address in server_info, logos sealed through this Nodo, no direct source.
	host := strings.TrimPrefix(panel.URL, "http://")
	code, body, _ := get(api)
	if code != http.StatusOK || !strings.Contains(body, `"stream_icon":"/tv/xc/seg?t=`) || strings.Contains(body, host) || strings.Contains(body, "direct_source") {
		t.Fatalf("relayed streams: %d %s", code, body)
	}
	var streams []map[string]any
	_ = json.Unmarshal([]byte(body), &streams)
	if code, logo, _ := get(streams[0]["stream_icon"].(string)); code != http.StatusOK || logo != "PNG" {
		t.Fatalf("relayed logo: %d %q", code, logo)
	}
	if code, body, _ := get(strings.Replace(api, "get_live_streams", "get_live_categories", 1)); code != http.StatusOK || strings.Contains(body, host) || !strings.Contains(body, `"server_info":{}`) {
		t.Fatalf("relayed login: %d %s", code, body)
	}
	// The playlist, after the panel's redirect, comes back with every link sealed: no address of the panel in it.
	code, list, _ := get("/tv/xc/live?s=p1&username=ana&password=clave&id=7")
	if code != http.StatusOK || strings.Contains(list, host) || strings.Contains(list, url.QueryEscape(host)) || !strings.Contains(list, "/tv/xc/seg?t=") || !strings.Contains(list, `URI="/tv/xc/seg?t=`) {
		t.Fatalf("relayed playlist: %d\n%s", code, list)
	}
	var seg string
	for _, line := range strings.Split(list, "\n") {
		if strings.HasPrefix(line, "/tv/xc/seg?") {
			seg = line
		}
	}
	if code, body, h := get(seg); code != http.StatusOK || body != "TSDATA" || h.Get("Content-Type") != "video/mp2t" {
		t.Fatalf("relayed segment: %d %q %q", code, body, h.Get("Content-Type"))
	}
	// A link this Nodo did not seal is refused: the relay reaches nothing else.
	if code, _, _ := get("/tv/xc/seg?t=" + seg[len(seg)-20:]); code != http.StatusForbidden {
		t.Fatalf("forged link: %d", code)
	}
	if code, _, _ := get("/tv/xc/live?s=p1&username=ana&password=clave&id=7/../x"); code != http.StatusBadRequest {
		t.Fatalf("bad stream id: %d", code)
	}
	// The use is counted for the next report: one channel opened, the segment's bytes.
	m.service.mu.Lock()
	use := m.service.use["p1"]
	m.service.mu.Unlock()
	if use.sessions != 1 || use.bytes != int64(len("TSDATA")+len("PNG")) {
		t.Fatalf("use counted: %+v", use)
	}
	// An authorization that ended stops a channel already playing.
	grant(m, "p1", -time.Minute)
	if code, _, _ := get(seg); code != http.StatusForbidden {
		t.Fatalf("segment after the authorization ended: %d", code)
	}
}

// grant records an authorization of the Nodo service, as if it had answered.
func grant(m *Module, id string, d time.Duration) {
	m.service.mu.Lock()
	defer m.service.mu.Unlock()
	m.serviceLoad()
	m.service.auth[id] = RelayAuth{ID: id, Allowed: true, Until: time.Now().Add(d).Unix()}
}

// seedCatalog sets the catalog, as if the service had given it.
func seedCatalog(m *Module, entries ...CatalogServer) {
	m.service.mu.Lock()
	defer m.service.mu.Unlock()
	m.serviceLoad()
	m.service.catalog = entries
}

func TestXtreamRelayRefusesLocalAddresses(t *testing.T) {
	panel := fakeXtream(t) // on 127.0.0.1: this machine
	req, _ := http.NewRequest(http.MethodGet, panel.URL+"/player_api.php?username=ana", nil)
	if _, err := relayClient.Do(req); err == nil {
		t.Fatal("the relay reached this machine")
	}
}

func TestNodoOwnXtreamAllowsAnotherOrigin(t *testing.T) {
	m, _ := newModule(t)
	nodo := httptest.NewServer(m.Handler())
	defer nodo.Close()
	resp, err := http.Get(nodo.URL + "/player_api.php?username=x&password=y")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.Header.Get("Access-Control-Allow-Origin") != "*" {
		t.Fatalf("no CORS on player_api: %v", resp.Header)
	}
}

// fakeService is the Nodo service: it signs its answers with its own key, refuses "pirata" servers and remembers
// what it was told.
type fakeService struct {
	mu      sync.Mutex // the fake answers on its own goroutines; tests change it through set and read it through requests
	srv     *httptest.Server
	key     ed25519.PrivateKey
	asked   []serviceRequest
	license string
	allow   func(id string) bool
	logo    *httptest.Server
	tamper  func(body []byte) []byte
	until   time.Duration
}

func (f *fakeService) set(change func()) {
	f.mu.Lock()
	defer f.mu.Unlock()
	change()
}

func (f *fakeService) requests() []serviceRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]serviceRequest(nil), f.asked...)
}

func newFakeService(t *testing.T) *fakeService {
	t.Helper()
	pub, priv, _ := ed25519.GenerateKey(nil)
	f := &fakeService{key: priv, license: "LIC-123", until: 7 * 24 * time.Hour, allow: func(id string) bool { return id != "2" }}
	png := []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR\x00\x00\x00\x01\x00\x00\x00\x01\x08\x06\x00\x00\x00\x1f\x15\xc4\x89")
	f.logo = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(png) }))
	t.Cleanup(f.logo.Close)
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+f.license {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		var q serviceRequest
		_ = json.NewDecoder(r.Body).Decode(&q)
		f.mu.Lock()
		defer f.mu.Unlock()
		f.asked = append(f.asked, q)
		a := map[string]any{"nodo": q.Nodo, "nonce": q.Nonce, "time": time.Now().Unix()}
		answer := func(id string) map[string]any {
			if f.allow(id) {
				return map[string]any{"id": id, "allowed": true, "until": time.Now().Add(f.until).Unix()}
			}
			return map[string]any{"id": id, "allowed": false, "code": "servidor_bloqueado", "message": "server not licensed"}
		}
		switch r.URL.Path {
		case "/api/v1/relay/authorize":
			for k, v := range answer(q.ID) {
				a[k] = v
			}
		case "/api/v1/relay/catalog":
			a["catalog"] = []map[string]any{
				{"id": "1", "name": "TV Ejemplo", "server": "http://tv.example:8080/", "logo": f.logo.URL + "/1.png"},
				{"id": "2", "name": "Pirata", "server": "http://pirata.example"},
				{"id": "3", "name": "", "server": "http://sin-nombre.example"},
				{"id": "4", "name": "Mala", "server": "ftp://x"},
				{"id": "../5", "name": "Ruta", "server": "http://ruta.example"},
			}
		case "/api/v1/relay/check":
			list := []map[string]any{}
			for _, s := range q.Servers {
				list = append(list, answer(s.ID))
			}
			a["servers"] = list
		default:
			w.WriteHeader(http.StatusNotFound)
			return
		}
		body, _ := json.Marshal(a)
		w.Header().Set("X-Nodo-Firma", base64.StdEncoding.EncodeToString(ed25519.Sign(f.key, body)))
		if f.tamper != nil {
			body = f.tamper(body)
		}
		_, _ = w.Write(body)
	}))
	t.Cleanup(f.srv.Close)
	serviceURL, serviceKey = f.srv.URL, base64.StdEncoding.EncodeToString(pub)
	t.Cleanup(func() { serviceURL, serviceKey = "", "" })
	return f
}

func putRelay(t *testing.T, m *Module, license string, servers ...string) (int, string) {
	t.Helper()
	c := m.config()
	c.XtreamRelay = servers
	c.License = license
	body, _ := json.Marshal(c)
	w := httptest.NewRecorder()
	m.putConfig(w, httptest.NewRequest(http.MethodPut, "/api/v1/iptv/config", strings.NewReader(string(body))))
	return w.Code, w.Body.String()
}

func TestRelayServersNeedTheNodoService(t *testing.T) {
	m, _ := newModule(t)
	relayLoopbackOK = true // the fake service's logo is on this machine
	t.Cleanup(func() { relayLoopbackOK = false })

	// A build without the service has no catalog, and an id nobody chose from it is refused.
	if _, err := m.fetchCatalog(context.Background(), "LIC-123"); err == nil || !strings.Contains(err.Error(), "cannot ask") {
		t.Fatalf("catalog without a service: %v", err)
	}
	if code, body := putRelay(t, m, "LIC-123", "1"); code != http.StatusBadRequest || !strings.Contains(body, "choose the server from the list") {
		t.Fatalf("id outside the catalog: %d %s", code, body)
	}
	if code, body := putRelay(t, m, "LIC-123", "http://tv.example:8080"); code != http.StatusBadRequest {
		t.Fatalf("typed address: %d %s", code, body)
	}
	f := newFakeService(t)
	if _, err := m.fetchCatalog(context.Background(), "WRONG"); err == nil || !strings.Contains(err.Error(), "does not know this license") {
		t.Fatalf("unknown license: %v", err)
	}
	cat, err := m.fetchCatalog(context.Background(), "LIC-123")
	if err != nil {
		t.Fatal(err)
	}
	// Bad entries (no name, not http, a bad id) are left out; sorted by name; the panel's list has no addresses.
	if len(cat) != 2 || cat[0].Name != "Pirata" || cat[1].ID != "1" || !cat[1].Logo || cat[0].Logo {
		t.Fatalf("catalog: %+v", cat)
	}
	if b, _ := json.Marshal(cat); strings.Contains(string(b), "example") {
		t.Fatalf("an address in the panel's catalog: %s", b)
	}
	if mime, data, ok := m.relayLogo("1"); !ok || mime != "image/png" || len(data) == 0 {
		t.Fatalf("logo copy: %v %q", ok, mime)
	}
	if code, body := putRelay(t, m, "", "1"); code != http.StatusForbidden || !strings.Contains(body, "license first") {
		t.Fatalf("no license: %d %s", code, body)
	}
	code, body := putRelay(t, m, "LIC-123", "1")
	if code != http.StatusOK {
		t.Fatalf("authorized: %d %s", code, body)
	}
	var shown Config
	_ = json.Unmarshal([]byte(body), &shown)
	if shown.License != "set" || len(shown.XtreamRelayState) != 1 || !shown.XtreamRelayState[0].Allowed || shown.XtreamRelayState[0].Until == 0 || shown.XtreamRelayState[0].Name != "TV Ejemplo" {
		t.Fatalf("shown: %+v", shown)
	}
	if strings.Contains(body, "example") {
		t.Fatalf("an address in the panel's settings: %s", body)
	}
	if o, ok := m.relayOriginOf("1"); !ok || o != "http://tv.example:8080" {
		t.Fatalf("authorized server: %q %v", o, ok)
	}
	var q serviceRequest
	for _, a := range f.requests() {
		if a.ID == "1" {
			q = a
		}
	}
	if q.Nodo != m.nodoID() || len(q.Nonce) != 32 || q.Time == 0 {
		t.Fatalf("what the service was told: %+v", f.requests())
	}
	// The TVs see it by name and logo, never by address.
	nodo := httptest.NewServer(m.Handler())
	defer nodo.Close()
	resp, err := http.Get(nodo.URL + "/nodo/v1/servidores")
	if err != nil {
		t.Fatal(err)
	}
	listed, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if !strings.Contains(string(listed), `{"id":"1","logo":"/nodo/v1/servidores/1/logo","nombre":"TV Ejemplo"}`) || strings.Contains(string(listed), "example") {
		t.Fatalf("servers for the TVs: %s", listed)
	}
	if resp, err := http.Get(nodo.URL + "/nodo/v1/servidores/1/logo"); err != nil || resp.StatusCode != 200 || resp.Header.Get("Content-Type") != "image/png" {
		t.Fatalf("logo for the TVs: %v %v", err, resp)
	}
	// "set" keeps the license; a refused server is not saved, and the reason comes back.
	if code, body := putRelay(t, m, "set", "1", "2"); code != http.StatusForbidden || !strings.Contains(body, "not licensed") {
		t.Fatalf("refused: %d %s", code, body)
	}
	if got := m.config().XtreamRelay; len(got) != 1 {
		t.Fatalf("a refused server was saved: %v", got)
	}
	// An answer someone changed on the way approves nothing.
	f.set(func() {
		f.tamper = func(b []byte) []byte { return bytes.Replace(b, []byte(`"allowed":false`), []byte(`"allowed":true`), 1) }
	})
	if code, body := putRelay(t, m, "set", "1", "2"); code != http.StatusForbidden || !strings.Contains(body, "not signed") {
		t.Fatalf("tampered: %d %s", code, body)
	}
	f.set(func() { f.tamper = nil })

	// The daily check reports the use and takes the service's word: a server it stops allowing goes off.
	m.relayCount("1", 5000, 3)
	if err := m.checkRelay(context.Background()); err != nil {
		t.Fatal(err)
	}
	asked := f.requests()
	last := asked[len(asked)-1]
	if len(last.Servers) != 1 || last.Servers[0].ID != "1" || last.Servers[0].Bytes != 5000 || last.Servers[0].Sessions != 3 {
		t.Fatalf("use reported: %+v", last.Servers)
	}
	m.service.mu.Lock()
	left := m.service.use["1"]
	m.service.mu.Unlock()
	if left.bytes != 0 || left.sessions != 0 {
		t.Fatalf("reported use not cleared: %+v", left)
	}
	f.set(func() { f.allow = func(string) bool { return false } })
	if err := m.checkRelay(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, ok := m.relayOriginOf("1"); ok {
		t.Fatal("a server the service stopped allowing is still active")
	}
	// Without an answer, what was authorized stays until it expires, and the use waits for the next report.
	f.set(func() { f.allow = func(string) bool { return true } })
	_ = m.checkRelay(context.Background())
	m.relayCount("1", 700, 1)
	f.srv.Close()
	if err := m.checkRelay(context.Background()); err == nil {
		t.Fatal("check without the service succeeded")
	}
	if _, ok := m.relayOriginOf("1"); !ok {
		t.Fatal("an unexpired authorization went off when the service did not answer")
	}
	m.service.mu.Lock()
	kept := m.service.use["1"]
	m.service.mu.Unlock()
	if kept.bytes != 700 {
		t.Fatalf("use lost when the report failed: %+v", kept)
	}
	// Taking a server off the list forgets its authorization.
	m.forgetRelay(nil)
	if m.relayStates([]string{"1"})[0].Allowed {
		t.Fatal("authorization kept after the server left the list")
	}
}

func TestServiceAnswerMustMatchTheRequest(t *testing.T) {
	m, _ := newModule(t)
	f := newFakeService(t)
	if _, err := m.fetchCatalog(context.Background(), "LIC-123"); err != nil {
		t.Fatal(err)
	}
	// A signed answer copied from another request (another nonce) is refused.
	f.set(func() { f.tamper = nil })
	old := f.srv.Config.Handler
	f.srv.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rec := httptest.NewRecorder()
		old.ServeHTTP(rec, r)
		var a map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &a)
		a["nonce"] = "0123456789abcdef0123456789abcdef"
		body, _ := json.Marshal(a)
		w.Header().Set("X-Nodo-Firma", base64.StdEncoding.EncodeToString(ed25519.Sign(f.key, body)))
		_, _ = w.Write(body)
	})
	if code, body := putRelay(t, m, "LIC-123", "1"); code != http.StatusForbidden || !strings.Contains(body, "does not belong") {
		t.Fatalf("replayed answer: %d %s", code, body)
	}
}
