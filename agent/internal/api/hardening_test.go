package api

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"nodo/agent/internal/auth"
)

const panelTranscode = "ffmpeg -hide_banner -loglevel error -rtsp_transport tcp -i rtsp://127.0.0.1:8554/canal63 " +
	"-map 0:v:0 -map 0:a:0? -vf scale=-2:720 -c:v libx264 -preset veryfast -tune zerolatency " +
	"-b:v 2500k -maxrate 2500k -bufsize 5000k -g 60 -c:a copy -f rtsp -rtsp_transport tcp rtsp://127.0.0.1:8554/canal63_720"

func TestOnlyThePanelsOwnCommandFitsAChannelOfAnOperator(t *testing.T) {
	for cmd, ok := range map[string]bool{
		"":             true,
		panelTranscode: true,
		strings.Replace(panelTranscode, "libx264 -preset veryfast -tune zerolatency", "h264_nvenc -preset p4 -tune ll", 1): true,
		strings.ReplaceAll(panelTranscode, "canal63", "cams/patio.1"):                                                      true,
		"touch /tmp/x":                     false,
		panelTranscode + " ; touch /tmp/x": false,
		panelTranscode + "\ntouch /tmp/x":  false,
		panelTranscode + " -y /etc/passwd": false,
		"sh -c '" + panelTranscode + "'":   false,
		"/tmp/" + panelTranscode:           false,
		strings.Replace(panelTranscode, "127.0.0.1:8554/canal63 ", "10.0.0.9:8554/canal63 ", 1):     false,
		strings.Replace(panelTranscode, "rtsp://127.0.0.1:8554/canal63 ", "file:///etc/shadow ", 1): false,
	} {
		for _, key := range []string{"runOnReady", "runOnOnline", "RUNONDEMAND"} {
			if got := pathConfProblem(map[string]any{key: cmd}) == ""; got != ok {
				t.Errorf("%s %q: allowed %v, want %v", key, cmd, got, ok)
			}
		}
	}
	if pathConfProblem(map[string]any{"runOnInit": []any{"sh"}}) == "" {
		t.Error("a hook that is not a text was let through")
	}
	if pathConfProblem(map[string]any{"source": "unix+mpegts:///etc/passwd"}) == "" {
		t.Error("a unix socket was let through")
	}
	if msg := pathConfProblem(map[string]any{"source": "srt://10.0.0.1:9000", "record": true, "runOnReadyRestart": true}); msg != "" {
		t.Errorf("an ordinary channel was refused: %s", msg)
	}
}

func TestGatewayKeepsCommandsAndGlobalSettingsForAdministrators(t *testing.T) {
	up := newUpstream(t)
	srv, accounts := gatewayServer(t, up, "", "")
	_ = accounts.Add("olga", "operator password", auth.RoleOperator)
	role, err := accounts.PutRole(auth.CustomRole{Name: "Canales", Areas: map[string]string{"channels": "write", "connections": "write"}})
	if err != nil {
		t.Fatal(err)
	}
	_ = accounts.Add("caro", "channels password", role.ID)
	as := func(user, pw string) func(*http.Request) {
		return func(r *http.Request) { r.SetBasicAuth(user, pw) }
	}
	admin := as("admin", "correct horse")
	evil := `{"runOnReady":"touch /tmp/x"}`
	for _, who := range []func(*http.Request){as("olga", "operator password"), as("caro", "channels password")} {
		before := up.hits.Load()
		for _, c := range [][3]string{
			{"PATCH", "/mediamtx/v3/config/paths/patch/tv", evil},
			{"POST", "/mediamtx/v3/config/paths/add/tv", evil},
			{"POST", "/mediamtx/v3/config/paths/replace/tv", evil},
			{"PATCH", "/mediamtx/v3/config/pathdefaults/patch", evil},
			{"PATCH", "/mediamtx/v3/config/path-defaults/patch", `{}`},
			{"PATCH", "/mediamtx/v3/config/global/patch", `{"runOnConnect":"touch /tmp/x"}`},
		} {
			if resp, body := call(t, srv, c[0], c[1], c[2], who); resp.StatusCode != 403 {
				t.Errorf("%s %s: %d %s", c[0], c[1], resp.StatusCode, body)
			}
		}
		for _, p := range []string{"/mediamtx/v3/config/paths/%2e%2e/global/patch", "/mediamtx/v3/kick/%2e%2e/config/global/patch"} {
			if resp, _ := call(t, srv, "PATCH", p, evil, who); resp.StatusCode < 400 && resp.StatusCode != 301 && resp.StatusCode != 307 {
				t.Errorf("%s: %d", p, resp.StatusCode)
			}
		}
		if up.hits.Load() != before {
			t.Fatalf("%d refused changes reached MediaMTX", up.hits.Load()-before)
		}
		// What the job needs still works.
		for _, c := range [][3]string{
			{"PATCH", "/mediamtx/v3/config/paths/patch/tv", `{"runOnReady":"` + panelTranscode + `","runOnReadyRestart":true}`},
			{"POST", "/mediamtx/v3/config/paths/add/tv", `{"source":"publisher"}`},
			{"DELETE", "/mediamtx/v3/config/paths/delete/tv", ""},
			{"POST", "/mediamtx/v3/rtspsessions/kick/abc", ""},
		} {
			if resp, body := call(t, srv, c[0], c[1], c[2], who); resp.StatusCode != 200 {
				t.Errorf("%s %s: %d %s", c[0], c[1], resp.StatusCode, body)
			}
		}
	}
	if resp, _ := call(t, srv, "PATCH", "/mediamtx/v3/config/global/patch", evil, admin); resp.StatusCode != 200 {
		t.Errorf("an administrator: %d", resp.StatusCode)
	}
	// A repeated key cannot be read one way by the check and another by MediaMTX.
	_, _ = call(t, srv, "PATCH", "/mediamtx/v3/config/paths/patch/tv", `{"runOnReady":"touch /tmp/x","runOnReady":""}`, as("olga", "operator password"))
	if strings.Contains(*up.body.Load(), "touch") {
		t.Fatal("the hidden command reached MediaMTX")
	}
}

func TestReadersSeeNoPasswords(t *testing.T) {
	const answer = `{"items":[{"name":"tv","source":"rtsp://user:hunter2@10.0.0.1/a","srtReadPassphrase":"hunter2","bytesReceived":9007199254740993,
		"runOnReady":"ffmpeg -i rtsp://a:hunter2@h/1 rtsp://b:hunter2@h/2","query":"user=x&pass=hunter2"}]}`
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, answer) }))
	defer up.Close()
	srv, accounts := gatewayServer(t, &upstream{Server: up}, "", "")
	_ = accounts.Add("vera", "viewer password!", auth.RoleViewer)
	_ = accounts.Add("olga", "operator password", auth.RoleOperator)
	resp, body := call(t, srv, "GET", "/mediamtx/v3/config/paths/list", "", func(r *http.Request) { r.SetBasicAuth("vera", "viewer password!") })
	if resp.StatusCode != 200 || strings.Contains(body, "hunter2") || !strings.Contains(body, `"tv"`) || !strings.Contains(body, "9007199254740993") {
		t.Fatalf("viewer: %d %s", resp.StatusCode, body)
	}
	if _, body = call(t, srv, "GET", "/mediamtx/v3/config/paths/list", "", func(r *http.Request) { r.SetBasicAuth("olga", "operator password") }); !strings.Contains(body, "hunter2") {
		t.Fatalf("an operator edits these addresses: %s", body)
	}
	// The services, the same.
	svc := strings.Replace(goodService, `"inputs": [`, `"inputs": [{"url":"http://user:hunter2@10.0.0.1/a.ts"},`, 1)
	if svc == goodService {
		t.Fatal("the fixture changed")
	}
	if resp, body := do(t, srv, "POST", "/api/v1/services", "Bearer "+token, svc); resp.StatusCode != 201 {
		t.Fatalf("create: %d %s", resp.StatusCode, body)
	}
	viewer, op := login(t, srv, "vera", "viewer password!"), login(t, srv, "olga", "operator password")
	if _, body := do(t, srv, "GET", "/api/v1/services", viewer, ""); strings.Contains(body, "hunter2") || !strings.Contains(body, "10.0.0.1/a.ts") {
		t.Fatalf("viewer: %s", body)
	}
	if _, body := do(t, srv, "GET", "/api/v1/services", op, ""); !strings.Contains(body, "hunter2") {
		t.Fatalf("operator (and the stored service) must keep the address whole: %s", body)
	}
}

func TestTakingOverNeedsThePasswordAgain(t *testing.T) {
	srv, accounts := newAuthServer(t)
	_ = accounts.Create("admin", "correct horse")
	_ = accounts.Add("beto", "beto long password", auth.RoleAdmin)
	_ = accounts.Add("vera", "viewer password!", auth.RoleViewer)
	admin := login(t, srv, "admin", "correct horse")
	guarded := [][3]string{
		{"POST", "/api/v1/auth/users/beto/password", `{"password":"another long one"}`},
		{"POST", "/api/v1/auth/users/admin/password", `{"password":"another long one"}`},
		{"POST", "/api/v1/auth/users/beto/2fa/reset", ""},
		{"GET", "/api/v1/config/export", ""},
	}
	for _, c := range guarded {
		if resp, body := do(t, srv, c[0], c[1], admin, c[2]); resp.StatusCode != 403 || !strings.Contains(body, `"confirm":true`) {
			t.Errorf("%s %s: %d %s", c[0], c[1], resp.StatusCode, body)
		}
	}
	if resp, body := do(t, srv, "POST", "/api/v1/config/import?mode=merge", admin, `{"format":"nodo-config","version":1,"accounts":[{"name":"x","role":"admin"}]}`); resp.StatusCode != 403 {
		t.Errorf("importing accounts: %d %s", resp.StatusCode, body)
	}
	// Everyday work asks for nothing.
	if resp, _ := do(t, srv, "POST", "/api/v1/auth/users/vera/password", admin, `{"password":"vera forgot it"}`); resp.StatusCode != 204 {
		t.Errorf("resetting a viewer: %d", resp.StatusCode)
	}
	if resp, _ := do(t, srv, "GET", "/api/v1/config/export?secrets=0", admin, ""); resp.StatusCode != 200 {
		t.Errorf("export without secrets: %d", resp.StatusCode)
	}
	if resp, _ := do(t, srv, "POST", "/api/v1/auth/confirm", admin, `{"password":"nope nope"}`); resp.StatusCode != 422 {
		t.Errorf("wrong password: %d", resp.StatusCode)
	}
	other := login(t, srv, "admin", "correct horse")
	if resp, _ := do(t, srv, "POST", "/api/v1/auth/confirm", admin, `{"password":"correct horse"}`); resp.StatusCode != 200 {
		t.Fatalf("confirm: %d", resp.StatusCode)
	}
	if resp, _ := do(t, srv, "GET", "/api/v1/config/export", other, ""); resp.StatusCode != 403 {
		t.Errorf("one session's confirmation must not serve another: %d", resp.StatusCode)
	}
	if resp, _ := do(t, srv, "GET", "/api/v1/config/export", admin, ""); resp.StatusCode != 200 {
		t.Errorf("export once confirmed: %d", resp.StatusCode)
	}
	if resp, _ := do(t, srv, "GET", "/api/v1/config/export", "Bearer "+token, ""); resp.StatusCode != 200 {
		t.Errorf("the API token (scripts, backups): %d", resp.StatusCode)
	}
	if resp, _ := do(t, srv, "POST", "/api/v1/auth/users/beto/password", admin, `{"password":"another long one"}`); resp.StatusCode != 204 {
		t.Errorf("reset once confirmed: %d", resp.StatusCode)
	}
}

func TestConfirmationsEnd(t *testing.T) {
	c := newConfirmations()
	now := time.Unix(1000, 0)
	c.now = func() time.Time { return now }
	c.add("a")
	if !c.has("a") || c.has("b") || c.has("") {
		t.Fatal("only the session that confirmed")
	}
	if now = now.Add(confirmFor); c.has("a") {
		t.Fatal("it must end")
	}
	if c.add("b"); len(c.until) != 1 {
		t.Fatal("ended confirmations must be forgotten")
	}
}

func TestABurstOfLoginsDoesNotSlipPastTheLimit(t *testing.T) {
	srv, accounts := newAuthServer(t)
	_ = accounts.Create("admin", "correct horse")
	var refused, tried atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < 60; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			resp, err := http.Post(srv.URL+"/api/v1/auth/login", "application/json", strings.NewReader(`{"username":"admin","password":"guess number `+string(rune('a'+i%26))+string(rune('a'+i/26))+`"}`))
			if err != nil {
				t.Error(err)
				return
			}
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusTooManyRequests {
				refused.Add(1)
			} else {
				tried.Add(1)
			}
		}(i)
	}
	wg.Wait()
	if tried.Load() > 8 {
		t.Fatalf("%d guesses were checked at once, %d refused", tried.Load(), refused.Load())
	}
}
