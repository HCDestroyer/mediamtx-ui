package booth

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"testing/fstest"

	"nodo/radioenc/engine"
)

var ui = fstest.MapFS{"index.html": {Data: []byte("<!doctype html><title>booth</title>")}}

func newBooth(t *testing.T) (*Booth, string) {
	path := filepath.Join(t.TempDir(), "cabina.json")
	b, err := Open(path, "ffmpeg-that-is-not-there", "test")
	if err != nil {
		t.Fatal(err)
	}
	b.Start(t.Context())
	t.Cleanup(b.Close)
	return b, path
}

func client() *http.Client {
	jar, _ := cookiejar.New(nil)
	return &http.Client{Jar: jar}
}

func do(t *testing.T, c *http.Client, method, url, body string, header ...string) (int, string) {
	t.Helper()
	req, _ := http.NewRequest(method, url, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	for i := 0; i+1 < len(header); i += 2 {
		if header[i] == "Host" {
			req.Host = header[i+1]
		} else {
			req.Header.Set(header[i], header[i+1])
		}
	}
	res, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(b)
}

// withOutput gives a booth an output, to a server that does not answer.
func withOutput(t *testing.T, b *Booth) {
	t.Helper()
	s := b.Settings()
	s.Outputs = []engine.Output{{ID: "o1", Name: "Principal", URL: "icecast://source:x@127.0.0.1:9/vivo", Codec: "mp3", Kbps: 96}}
	if err := b.Apply(s); err != nil {
		t.Fatal(err)
	}
}

func TestWindowServer(t *testing.T) {
	b, path := newBooth(t)
	s := NewWindowServer(b, ui)
	srv := httptest.NewServer(s)
	defer srv.Close()
	c := client()
	if code, _ := do(t, c, "GET", srv.URL+"/api/state", ""); code != 401 {
		t.Fatalf("state without the key: %d", code)
	}
	if code, _ := do(t, c, "GET", srv.URL+"/enter?k=wrong", ""); code != 403 {
		t.Fatalf("wrong key: %d", code)
	}
	if code, body := do(t, c, "GET", s.Enter(strings.TrimPrefix(srv.URL, "http://")), ""); code != 200 || !strings.Contains(body, "booth") {
		t.Fatalf("enter: %d %s", code, body)
	}
	code, body := do(t, c, "GET", srv.URL+"/api/state", "")
	if code != 200 || !strings.Contains(body, "FFmpeg is missing") || !strings.Contains(body, `"outputs":[]`) {
		t.Fatalf("state: %d %s", code, body)
	}
	// A booth never saved yet: its outputs are an empty list, not null (the window's page read its length).
	if code, body := do(t, c, "GET", srv.URL+"/api/settings", ""); code != 200 || !strings.Contains(body, `"outputs":[]`) {
		t.Fatalf("first settings: %d %s", code, body)
	}
	// Another name pointing at 127.0.0.1 (DNS rebinding) gets nothing.
	if code, _ := do(t, c, "GET", srv.URL+"/api/state", "", "Host", "evil.example"); code != 403 {
		t.Fatalf("other host: %d", code)
	}
	// Changes need JSON from the booth's own page.
	if code, _ := do(t, c, "POST", srv.URL+"/api/onair", `{"on":true}`, "Origin", "http://evil.example"); code != 403 {
		t.Fatalf("other origin: %d", code)
	}
	req, _ := http.NewRequest("POST", srv.URL+"/api/onair", strings.NewReader("on=true"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if res, _ := c.Do(req); res.StatusCode != 403 {
		t.Fatalf("form post: %d", res.StatusCode)
	}
	// With nowhere to send the sound it does not say it is on the air.
	if code, _ := do(t, c, "POST", srv.URL+"/api/onair", `{"on":true}`); code != 409 || b.State().OnAir {
		t.Fatalf("on air without outputs: %d", code)
	}
	withOutput(t, b)
	if code, _ := do(t, c, "POST", srv.URL+"/api/onair", `{"on":true}`); code != 200 || !b.State().OnAir || b.Live() {
		t.Fatalf("on air: %d", code)
	}
	set := Settings{Config: engine.Config{Input: "tone", Outputs: []engine.Output{{ID: "nodo", Name: "Nodo",
		URL: "srt://radio.example:9000?streamid=live:secret", Codec: "aac", Kbps: 96}}}}
	raw, _ := json.Marshal(set)
	if code, body := do(t, c, "PUT", srv.URL+"/api/settings", string(raw)); code != 200 {
		t.Fatalf("settings: %d %s", code, body)
	}
	bad, _ := json.Marshal(Settings{Config: engine.Config{Outputs: []engine.Output{{URL: "ftp://x/y"}}}})
	if code, _ := do(t, c, "PUT", srv.URL+"/api/settings", string(bad)); code != 400 {
		t.Fatalf("bad settings: %d", code)
	}
	if code, _ := do(t, c, "POST", srv.URL+"/api/title", `{"title":"Canción de prueba"}`); code != 200 {
		t.Fatalf("title: %d", code)
	}
	again, err := Open(path, "", "test")
	if err != nil || again.Settings().Outputs[0].URL != set.Outputs[0].URL || again.Settings().Title != "Canción de prueba" ||
		!again.Settings().OnAir || !again.State().OnAir {
		t.Fatalf("saved: %v %+v", err, again.Settings())
	}
	if st, _ := os.Stat(path); runtime.GOOS != "windows" && st.Mode().Perm() != 0o600 {
		t.Fatalf("settings file mode %v", st.Mode())
	}
	if code, _ := do(t, c, "POST", srv.URL+"/api/logout", ""); code != 200 {
		t.Fatalf("logout: %d", code)
	}
	if code, _ := do(t, c, "GET", srv.URL+"/api/settings", ""); code != 401 {
		t.Fatalf("after logout: %d", code)
	}
}

func TestCloudServer(t *testing.T) {
	b, _ := newBooth(t)
	if err := b.SetPassword("short"); err == nil {
		t.Fatal("a short password was taken")
	}
	if err := b.SetPassword("una clave larga"); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(NewCloudServer(b, ui))
	defer srv.Close()
	c := client()
	if code, body := do(t, c, "GET", srv.URL+"/api/session", ""); code != 200 || !strings.Contains(body, `"in":false`) {
		t.Fatalf("session: %d %s", code, body)
	}
	if code, _ := do(t, c, "GET", srv.URL+"/api/state", ""); code != 401 {
		t.Fatalf("state before login: %d", code)
	}
	if code, _ := do(t, c, "POST", srv.URL+"/api/login", `{"password":"una clave larga"}`); code != 200 {
		t.Fatalf("login: %d", code)
	}
	if code, body := do(t, c, "GET", srv.URL+"/api/settings", ""); code != 200 || strings.Contains(body, "salt") {
		t.Fatalf("settings: %d %s", code, body)
	}
	other := client()
	for i := 0; i < loginFails; i++ {
		if code, _ := do(t, other, "POST", srv.URL+"/api/login", `{"password":"nope"}`); code != 401 {
			t.Fatalf("wrong password %d: %d", i, code)
		}
	}
	if code, _ := do(t, other, "POST", srv.URL+"/api/login", `{"password":"una clave larga"}`); code != 429 {
		t.Fatalf("after too many: %d", code)
	}
}
