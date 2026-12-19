package iptv

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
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
		_, _ = w.Write([]byte(`{"user_info":{"auth":1,"status":"Active"},"action":"` + r.URL.Query().Get("action") + `"}`))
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
	api := "/tv/xc/api?o=" + url.QueryEscape(panel.URL) + "&username=ana&password=clave&action=get_live_streams&secret=x"

	// Not listed: refused, with the words the TV shows.
	if code, body, _ := get(api); code != http.StatusForbidden || !strings.Contains(body, "xtream_no_permitido") {
		t.Fatalf("unlisted server: %d %s", code, body)
	}
	c := m.config()
	c.XtreamRelay = []string{panel.URL}
	if _, err := m.setConfig(c); err != nil {
		t.Fatal(err)
	}
	// Listed: the API answers, and only the fields an Xtream player sends go through ("secret" stays behind).
	if code, body, _ := get(api); code != http.StatusOK || !strings.Contains(body, `"action":"get_live_streams"`) {
		t.Fatalf("relayed API: %d %s", code, body)
	}
	// The playlist, after the panel's redirect, comes back with every link signed through this Nodo.
	code, list, _ := get("/tv/xc/live?o=" + url.QueryEscape(panel.URL) + "&username=ana&password=clave&id=7")
	if code != http.StatusOK || strings.Contains(list, panel.URL+"/auth/xyz/seg1.ts\n") || !strings.Contains(list, "/tv/xc/seg?u=") || !strings.Contains(list, `URI="/tv/xc/seg?u=`) {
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
	// A link this Nodo did not sign is refused: the relay reaches nothing else.
	forged := "/tv/xc/seg?u=" + url.QueryEscape("http://10.0.0.1/admin") + "&s=00000000000000000000000000000000"
	if code, _, _ := get(forged); code != http.StatusForbidden {
		t.Fatalf("forged link: %d", code)
	}
	if code, _, _ := get("/tv/xc/live?o=" + url.QueryEscape(panel.URL) + "&username=ana&password=clave&id=7/../x"); code != http.StatusBadRequest {
		t.Fatalf("bad stream id: %d", code)
	}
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

func TestRelayServersNeedTheAuthorizingService(t *testing.T) {
	m, _ := newModule(t)
	var asked []whitelistRequest
	service := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var q whitelistRequest
		_ = json.NewDecoder(r.Body).Decode(&q)
		asked = append(asked, q)
		ok := !strings.Contains(q.Server, "pirata")
		_ = json.NewEncoder(w).Encode(whitelistAnswer{Allowed: ok, Message: map[bool]string{false: "server not licensed"}[ok]})
	}))
	defer service.Close()
	put := func(servers ...string) (int, string) {
		c := m.config()
		c.XtreamRelay = servers
		body, _ := json.Marshal(c)
		w := httptest.NewRecorder()
		m.putConfig(w, httptest.NewRequest(http.MethodPut, "/api/v1/iptv/config", strings.NewReader(string(body))))
		return w.Code, w.Body.String()
	}

	// A build without the service cannot add servers.
	whitelistURL = ""
	if code, body := put("http://tv.example:8080"); code != http.StatusForbidden || !strings.Contains(body, "cannot authorize") {
		t.Fatalf("no service: %d %s", code, body)
	}
	whitelistURL = service.URL
	t.Cleanup(func() { whitelistURL = "" })
	if code, body := put("http://tv.example:8080/"); code != http.StatusOK {
		t.Fatalf("authorized: %d %s", code, body)
	}
	if got := m.config().XtreamRelay; len(got) != 1 || got[0] != "http://tv.example:8080" {
		t.Fatalf("saved list: %v", got)
	}
	if len(asked) != 1 || asked[0].Server != "http://tv.example:8080" || len(asked[0].Nodo) != 32 || asked[0].Nodo != m.nodoID() {
		t.Fatalf("what the service was told: %+v", asked)
	}
	// A refused server is not saved, and the reason comes back.
	if code, body := put("http://tv.example:8080", "http://pirata.example"); code != http.StatusForbidden || !strings.Contains(body, "not licensed") {
		t.Fatalf("refused: %d %s", code, body)
	}
	if got := m.config().XtreamRelay; len(got) != 1 {
		t.Fatalf("a refused server was saved: %v", got)
	}
	// Servers already on the list are not asked about again; saving other settings needs no service.
	asked = nil
	service.Close()
	if code, body := put("http://tv.example:8080"); code != http.StatusOK || len(asked) != 0 {
		t.Fatalf("unchanged list: %d %s %v", code, body, asked)
	}
	// The service down: a new server waits.
	if code, body := put("http://tv.example:8080", "http://otro.example"); code != http.StatusForbidden || !strings.Contains(body, "did not answer") {
		t.Fatalf("service down: %d %s", code, body)
	}
}
