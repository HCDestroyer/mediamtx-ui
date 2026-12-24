package booth

import (
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
)

type fakeHost struct {
	on                 bool
	dir, marked, shown string
}

func (h *fakeHost) Autostart() bool            { return h.on }
func (h *fakeHost) Downloads() string          { return h.dir }
func (h *fakeHost) MarkDownloaded(path string) { h.marked = path }
func (h *fakeHost) ShowFile(path string) error { h.shown = path; return nil }
func (h *fakeHost) SetAutostart(on bool) error { h.on = on; return nil }

func TestWindowSettings(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cabina.json")
	b, err := Open(path, "ffmpeg", "test")
	if err != nil {
		t.Fatal(err)
	}
	if v := b.Window(); v.Supported || b.SetWindow(true, true) == nil {
		t.Errorf("a booth without a window took window settings: %+v", v)
	}
	h := &fakeHost{}
	b.SetHost(h)
	if v := b.Window(); !v.Supported || v.CloseExits || v.Autostart {
		t.Errorf("at first %+v", v)
	}
	if err := b.SetWindow(true, true); err != nil || !h.on {
		t.Fatalf("set: %v, autostart %v", err, h.on)
	}
	b.Start(t.Context())
	set := b.Settings()
	set.Input, set.Window = "tone", nil // as the settings page sends them
	if err := b.Apply(set); err != nil {
		t.Fatal(err)
	}
	again, err := Open(path, "ffmpeg", "test")
	if err != nil {
		t.Fatal(err)
	}
	again.SetHost(h)
	if v := again.Window(); !v.CloseExits || !v.Autostart {
		t.Errorf("not kept: %+v", v)
	}
	b.Close()
}

func TestChangePassword(t *testing.T) {
	b, err := Open(filepath.Join(t.TempDir(), "cabina.json"), "ffmpeg", "test")
	if err != nil {
		t.Fatal(err)
	}
	if err := b.SetPassword("first-password"); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(NewCloudServer(b, fstest.MapFS{}))
	defer srv.Close()
	client := func() *http.Client {
		jar, _ := cookiejar.New(nil)
		return &http.Client{Jar: jar}
	}
	do := func(c *http.Client, method, path, body string) int {
		req, _ := http.NewRequest(method, srv.URL+path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		res, err := c.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		return res.StatusCode
	}
	want := func(what string, got, code int) {
		t.Helper()
		if got != code {
			t.Errorf("%s: %d, want %d", what, got, code)
		}
	}
	mine, other := client(), client()
	want("without a session", do(mine, "POST", "/api/password", `{"current":"first-password","password":"second-password"}`), 401)
	want("sign in", do(mine, "POST", "/api/login", `{"password":"first-password"}`), 200)
	want("another sign in", do(other, "POST", "/api/login", `{"password":"first-password"}`), 200)
	want("wrong current", do(mine, "POST", "/api/password", `{"current":"nope","password":"second-password"}`), 403)
	want("too short", do(mine, "POST", "/api/password", `{"current":"first-password","password":"short"}`), 400)
	want("change", do(mine, "POST", "/api/password", `{"current":"first-password","password":"second-password"}`), 200)
	want("mine goes on", do(mine, "GET", "/api/window", ""), 200)
	want("the other session ends", do(other, "GET", "/api/window", ""), 401)
	want("the old password", do(other, "POST", "/api/login", `{"password":"first-password"}`), 401)
	want("the new password", do(other, "POST", "/api/login", `{"password":"second-password"}`), 200)
}
