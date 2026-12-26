package link

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"testing/fstest"

	"nodo/agent/uplink"
)

const address = "srtla://tv.example:5000?streamid=movil&passphrase=0123456789ab&latency=4000"

func TestAddress(t *testing.T) {
	got, err := ParseAddress(" " + address + " ")
	if err != nil || got != (Target{Server: "tv.example:5000", StreamID: "movil", Passphrase: "0123456789ab", Latency: 4000}) {
		t.Errorf("%+v %v", got, err)
	}
	if got, err := ParseAddress("srtla://[2001:db8::1]:5000"); err != nil || got.Server != "[2001:db8::1]:5000" || got.Latency != 2000 {
		t.Errorf("%+v %v", got, err)
	}
	for _, bad := range []string{"", "srt://tv.example:5000", "srtla://tv.example", "srtla://:5000", "srtla://a:5000?latency=1", "srtla://a:0"} {
		if _, err := ParseAddress(bad); err == nil {
			t.Errorf("%q was taken", bad)
		}
	}
	if u := SourceURL(got, 9710); u != "srt://127.0.0.1:9710?latency=4000000&mode=caller&passphrase=0123456789ab&pkt_size=1316&streamid=movil" {
		t.Error(u)
	}
}

func freePort(t *testing.T) int {
	t.Helper()
	c, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	return c.LocalAddr().(*net.UDPAddr).Port
}

func open(t *testing.T) (*App, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "sub", "enlace.json")
	a, err := Open(path, "test")
	if err != nil {
		t.Fatal(err)
	}
	a.ifaces = func() ([]uplink.Iface, error) {
		return []uplink.Iface{
			{ID: "wifi0", Name: "Wi-Fi", Kind: "wifi", IP: net.IPv4(127, 0, 0, 1), Gateway: true},
			{ID: "docker0", Name: "docker0", IP: net.IPv4(127, 0, 0, 2), Virtual: true, Gateway: true},
			{ID: "eth1", Name: "eth1", Kind: "cable", IP: net.IPv4(127, 0, 0, 3)},
		}, nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	a.Start(ctx)
	t.Cleanup(func() { cancel(); a.Close() })
	return a, path
}

func TestTheProgramKeepsWhatWasChosen(t *testing.T) {
	a, path := open(t)
	if err := a.Connect(); err != ErrNoAddress {
		t.Errorf("without an address: %v", err)
	}
	set := a.State().Settings
	set.Address, set.Port = address, freePort(t)
	if err := a.Apply(set); err != nil {
		t.Fatal(err)
	}
	if err := a.Connect(); err != nil {
		t.Fatal(err)
	}
	st := a.State()
	if !st.Running || len(st.Networks) != 3 || st.Networks[0].Use != "" || st.Networks[1].Use != "off" || st.Networks[2].Use != "off" {
		t.Errorf("%+v", st)
	}
	set.Uses = map[string]string{"wifi0": "reserve", "eth1": ""}
	if err := a.Apply(set); err != nil {
		t.Fatal(err)
	}
	if st = a.State(); st.Status == nil || st.Status.Links[0].Use != "reserve" || st.Status.Links[2].State == "off" {
		t.Errorf("%+v", st.Status)
	}
	set.Port = freePort(t) // it opens again on another port
	if err := a.Apply(set); err != nil {
		t.Fatal(err)
	}
	if st = a.State(); !st.Running || !strings.HasSuffix(st.Status.Listen, ":"+itoa(set.Port)) {
		t.Errorf("%+v", st.Status)
	}
	for _, bad := range []func(*Settings){func(s *Settings) { s.Port = 80 }, func(s *Settings) { s.Address = "http://x" }, func(s *Settings) { s.Uses = map[string]string{"a": "b"} }} {
		s := set
		bad(&s)
		if a.Apply(s) == nil {
			t.Errorf("%+v was taken", s)
		}
	}
	if runtime.GOOS != "windows" {
		if i, err := os.Stat(path); err != nil || i.Mode().Perm() != 0o600 {
			t.Errorf("the keys are in sight: %v %v", i.Mode(), err)
		}
	}
	again, err := Open(path, "test")
	if err != nil || !again.set.On || again.set.Port != set.Port || again.set.Uses["wifi0"] != "reserve" {
		t.Errorf("%+v %v", again.set, err)
	}
	if err := a.Disconnect(); err != nil || a.State().Running {
		t.Errorf("%v", err)
	}
	taken, _ := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: set.Port})
	defer taken.Close()
	if err := a.Connect(); err == nil || a.State().Error == "" {
		t.Error("a taken port must be told")
	}
}

func itoa(n int) string { b, _ := json.Marshal(n); return string(b) }

func TestOnlyItsPageOpensTheAPI(t *testing.T) {
	a, _ := open(t)
	s := NewServer(a, fstest.MapFS{"index.html": {Data: []byte("page")}})
	srv := httptest.NewServer(s)
	defer srv.Close()
	at := strings.TrimPrefix(srv.URL, "http://")
	do := func(method, path, host, origin, cookie, body string) (int, string, http.Header) {
		r, _ := http.NewRequest(method, srv.URL+path, strings.NewReader(body))
		r.Host = host
		if origin != "" {
			r.Header.Set("Origin", origin)
		}
		if cookie != "" {
			r.Header.Set("Cookie", cookie)
		}
		c := http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
		res, err := c.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		return res.StatusCode, string(b), res.Header
	}
	if code, _, _ := do("GET", "/api/state", at, "", "", ""); code != 401 {
		t.Errorf("without the cookie: %d", code)
	}
	if code, _, _ := do("GET", "/enter?k=x", at, "", "", ""); code != 403 {
		t.Errorf("with another key: %d", code)
	}
	code, _, h := do("GET", strings.TrimPrefix(s.Enter(at), "http://"+at), at, "", "", "")
	cookie, _, _ := strings.Cut(h.Get("Set-Cookie"), ";")
	if code != 303 || !strings.Contains(h.Get("Set-Cookie"), "HttpOnly") || !strings.Contains(h.Get("Set-Cookie"), "SameSite=Strict") {
		t.Fatalf("enter: %d %v", code, h)
	}
	if code, b, _ := do("GET", "/", at, "", cookie, ""); code != 200 || b != "page" {
		t.Errorf("the page: %d %q", code, b)
	}
	if code, _, _ := do("GET", "/api/state", "evil.example", "", cookie, ""); code != 403 {
		t.Errorf("by another name: %d", code)
	}
	if code, _, _ := do("POST", "/api/connect", at, "http://evil.example", cookie, ""); code != 403 {
		t.Errorf("from another page: %d", code)
	}
	body := `{"address":"` + address + `","port":9710,"obsPassword":"secreta-de-obs"}`
	code, b, _ := do("PUT", "/api/settings", at, "http://"+at, cookie, body)
	if code != 200 || strings.Contains(b, "secreta-de-obs") || !strings.Contains(b, `"hasObsPassword":true`) {
		t.Errorf("settings: %d %s", code, b)
	}
	if code, _, _ := do("PUT", "/api/settings", at, "http://"+at, cookie, `{"port":9710}`); code != 200 || a.set.OBSPass != "secreta-de-obs" {
		t.Error("the password was lost")
	}
	if code, b, _ := do("PUT", "/api/settings", at, "http://"+at, cookie, `{"port":1}`); code != 422 || !strings.Contains(b, "port") {
		t.Errorf("a bad port: %d %s", code, b)
	}
}
