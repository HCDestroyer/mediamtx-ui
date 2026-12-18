package api

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"

	"nodo/agent/internal/auth"
	"nodo/agent/internal/media"
	"nodo/agent/internal/service"
)

// upstream stands in for MediaMTX's Control API and records what reached it.
type upstream struct {
	*httptest.Server
	last atomic.Pointer[http.Request]
	body atomic.Pointer[string]
	hits atomic.Int32
}

func newUpstream(t *testing.T) *upstream {
	t.Helper()
	u := &upstream{}
	u.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u.hits.Add(1)
		u.last.Store(r.Clone(context.Background()))
		b, _ := io.ReadAll(r.Body)
		body := string(b)
		u.body.Store(&body)
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"itemCount":0,"pageCount":0,"items":[]}`)
	}))
	t.Cleanup(u.Close)
	return u
}

func gatewayServer(t *testing.T, up *upstream, user, pass string) (*httptest.Server, *auth.Store) {
	t.Helper()
	accounts, err := auth.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := accounts.Create("admin", "correct horse"); err != nil {
		t.Fatal(err)
	}
	target, _ := url.Parse("http://127.0.0.1:1") // nothing listens: the "MediaMTX is down" case
	if up != nil {
		target, _ = url.Parse(up.URL)
	}
	ctx, cancel := context.WithCancel(context.Background())
	mgr := service.NewManager(ctx, media.Config{}, slog.New(slog.NewTextHandler(io.Discard, nil)), nopStore{})
	srv := httptest.NewServer(New(Config{
		Token: token, Info: Info{Version: "test"}, Accounts: accounts,
		MediaMTXAPI: target, MediaMTXAPIUser: user, MediaMTXAPIPass: pass,
	}, mgr))
	t.Cleanup(func() { srv.Close(); mgr.StopAll(); cancel() })
	return srv, accounts
}

func call(t *testing.T, srv *httptest.Server, method, path, body string, set func(*http.Request)) (*http.Response, string) {
	t.Helper()
	req, _ := http.NewRequest(method, srv.URL+path, strings.NewReader(body))
	if set != nil {
		set(req)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(resp.Body)
	return resp, string(data)
}

func TestGatewayNeedsCredentialsAndForwardsNothingWithoutThem(t *testing.T) {
	up := newUpstream(t)
	srv, _ := gatewayServer(t, up, "", "")
	for name, set := range map[string]func(*http.Request){
		"anonymous":    nil,
		"wrong bearer": func(r *http.Request) { r.Header.Set("Authorization", "Bearer nope") },
		"wrong basic":  func(r *http.Request) { r.SetBasicAuth("admin", "wrong password") },
		"unknown user": func(r *http.Request) { r.SetBasicAuth("ghost", "correct horse") },
	} {
		resp, _ := call(t, srv, "GET", "/mediamtx/v3/paths/list", "", set)
		if resp.StatusCode != 401 {
			t.Errorf("%s: %d", name, resp.StatusCode)
		}
	}
	if up.hits.Load() != 0 {
		t.Fatalf("MediaMTX received %d requests from unauthenticated callers", up.hits.Load())
	}
}

func TestGatewayAcceptsTokenSessionAndAccountPassword(t *testing.T) {
	up := newUpstream(t)
	srv, _ := gatewayServer(t, up, "", "")
	_, loginBody := call(t, srv, "POST", "/api/v1/auth/login", `{"username":"admin","password":"correct horse"}`, nil)
	session := session(t, loginBody)
	for name, set := range map[string]func(*http.Request){
		"api token as bearer": func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+token) },
		"session as bearer":   func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+session) },
		"token as basic pass": func(r *http.Request) { r.SetBasicAuth("whoever", token) },
		"account user:pass":   func(r *http.Request) { r.SetBasicAuth("admin", "correct horse") },
	} {
		resp, body := call(t, srv, "GET", "/mediamtx/v3/paths/list?page=0&itemsPerPage=5", "", set)
		if resp.StatusCode != 200 || !strings.Contains(body, `"items"`) {
			t.Errorf("%s: %d %s", name, resp.StatusCode, body)
		}
	}
}

func TestGatewayRewritesWhatMediaMTXSees(t *testing.T) {
	up := newUpstream(t)
	srv, _ := gatewayServer(t, up, "mtxuser", "mtxpass")
	resp, _ := call(t, srv, "PATCH", "/mediamtx/v3/config/paths/patch/cams/patio?x=1", `{"maxReaders":3}`, func(r *http.Request) {
		r.Header.Set("Authorization", "Bearer "+token)
		r.Header.Set("Cookie", "secret=1")
		r.Header.Set("Content-Type", "application/json")
	})
	if resp.StatusCode != 200 {
		t.Fatalf("%d", resp.StatusCode)
	}
	got := up.last.Load()
	if got.Method != "PATCH" || got.URL.Path != "/v3/config/paths/patch/cams/patio" || got.URL.RawQuery != "x=1" {
		t.Fatalf("upstream saw %s %s?%s", got.Method, got.URL.Path, got.URL.RawQuery)
	}
	if *up.body.Load() != `{"maxReaders":3}` {
		t.Fatalf("body %q", *up.body.Load())
	}
	// The agent's credentials never reach MediaMTX; MediaMTX gets its own.
	if u, p, ok := got.BasicAuth(); !ok || u != "mtxuser" || p != "mtxpass" {
		t.Fatalf("upstream auth %q %q %v", u, p, ok)
	}
	if strings.Contains(got.Header.Get("Authorization"), token) || got.Header.Get("Cookie") != "" {
		t.Fatal("the caller's credentials or cookies leaked upstream")
	}
}

func TestGatewayForwardsNoCredentialsWhenMediaMTXNeedsNone(t *testing.T) {
	up := newUpstream(t)
	srv, _ := gatewayServer(t, up, "", "")
	call(t, srv, "GET", "/mediamtx/v3/info", "", func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+token) })
	if _, _, ok := up.last.Load().BasicAuth(); ok || up.last.Load().Header.Get("Authorization") != "" {
		t.Fatal("no Authorization header should reach MediaMTX")
	}
}

func TestGatewayOnlyForwardsTheV3API(t *testing.T) {
	up := newUpstream(t)
	srv, _ := gatewayServer(t, up, "", "")
	set := func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+token) }
	for _, p := range []string{"/mediamtx/metrics", "/mediamtx/debug/pprof/", "/mediamtx/", "/mediamtx/v3x/paths", "/mediamtx/../v3/info"} {
		if resp, _ := call(t, srv, "GET", p, "", set); resp.StatusCode != 404 && resp.StatusCode != 301 {
			t.Errorf("%s: %d", p, resp.StatusCode)
		}
	}
	if up.hits.Load() != 0 {
		t.Fatalf("%d forbidden paths reached MediaMTX", up.hits.Load())
	}
}

func TestGatewayAnswers502WhenMediaMTXIsDown(t *testing.T) {
	srv, _ := gatewayServer(t, nil, "", "")
	resp, body := call(t, srv, "GET", "/mediamtx/v3/paths/list", "", func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+token) })
	if resp.StatusCode != 502 || !strings.Contains(body, "MediaMTX no responde") {
		t.Fatalf("%d %s", resp.StatusCode, body)
	}
}

func TestCachedLoginStopsWorkingWhenThePasswordChanges(t *testing.T) {
	up := newUpstream(t)
	srv, accounts := gatewayServer(t, up, "", "")
	basic := func(pass string) func(*http.Request) { return func(r *http.Request) { r.SetBasicAuth("admin", pass) } }
	if resp, _ := call(t, srv, "GET", "/mediamtx/v3/info", "", basic("correct horse")); resp.StatusCode != 200 {
		t.Fatal(resp.StatusCode)
	}
	if resp, _ := call(t, srv, "GET", "/mediamtx/v3/info", "", basic("correct horse")); resp.StatusCode != 200 {
		t.Fatal("cached login must keep working")
	}
	if err := accounts.Set("admin", "a brand new password"); err != nil {
		t.Fatal(err)
	}
	if resp, _ := call(t, srv, "GET", "/mediamtx/v3/info", "", basic("correct horse")); resp.StatusCode != 401 {
		t.Fatalf("the old password must stop working at once, got %d", resp.StatusCode)
	}
	if resp, _ := call(t, srv, "GET", "/mediamtx/v3/info", "", basic("a brand new password")); resp.StatusCode != 200 {
		t.Fatal("the new password must work")
	}
}

func TestGatewayBruteForceIsRateLimited(t *testing.T) {
	up := newUpstream(t)
	srv, _ := gatewayServer(t, up, "", "")
	for i := 0; i < 6; i++ { // five failures are free, the sixth starts the wait
		guess := fmt.Sprintf("guess %d", i)
		call(t, srv, "GET", "/mediamtx/v3/info", "", func(r *http.Request) { r.SetBasicAuth("admin", guess) })
	}
	// After the free attempts even the right password waits.
	resp, _ := call(t, srv, "GET", "/mediamtx/v3/info", "", func(r *http.Request) { r.SetBasicAuth("admin", "correct horse") })
	if resp.StatusCode != 401 {
		t.Fatalf("got %d", resp.StatusCode)
	}
}

func TestGatewayIsOptional(t *testing.T) {
	srv := newServer(t)
	// No MediaMTX: a JSON 503 that says so, never the panel's index.html (the panel read it as data and broke).
	resp, body := do(t, srv, "GET", "/mediamtx/v3/info", "Bearer "+token, "")
	if resp.StatusCode != 503 || !strings.Contains(body, "MediaMTX") || !strings.HasPrefix(resp.Header.Get("Content-Type"), "application/json") {
		t.Fatalf("no upstream configured: %d %q %s", resp.StatusCode, resp.Header.Get("Content-Type"), body)
	}
}
