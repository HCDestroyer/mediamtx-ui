package api

import (
	"context"
	"io"
	"log/slog"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"nodo/agent/internal/audit"
	"nodo/agent/internal/media"
	"nodo/agent/internal/module"
	"nodo/agent/internal/service"
	"nodo/agent/internal/softcam"
	descramblemod "nodo/agent/modules/descramble"
)

func TestSoftcamSettingsNeverLeakSecrets(t *testing.T) {
	dir := t.TempDir()
	st, err := softcam.OpenStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	hist, _ := audit.Open("")
	ctx, cancel := context.WithCancel(context.Background())
	mgr := service.NewManager(ctx, media.Config{}, slog.New(slog.NewTextHandler(io.Discard, nil)), nopStore{})
	srv := httptest.NewServer(New(Config{Token: token, Audit: hist, Modules: []module.Module{descramblemod.New(st, &softcam.Holder{})}}, mgr))
	t.Cleanup(func() { srv.Close(); mgr.StopAll(); cancel() })
	auth := "Bearer " + token

	body := `{"servers":[{"id":"main","host":"127.0.0.1","port":1,"user":"cliente","password":"clave-secreta-123","key":"0a0b0c0d0e0f10111213141516ab"}]}`
	resp, out := do(t, srv, "PUT", "/api/v1/softcam", auth, body)
	if resp.StatusCode != 200 {
		t.Fatalf("put: %d %s", resp.StatusCode, out)
	}
	for _, secret := range []string{"clave-secreta-123", "0a0b0c0d0e0f10111213141516ab"} {
		if strings.Contains(out, secret) {
			t.Fatalf("the reply leaks a secret: %s", out)
		}
		_, got := do(t, srv, "GET", "/api/v1/softcam", auth, "")
		if strings.Contains(got, secret) {
			t.Fatalf("GET leaks a secret: %s", got)
		}
		_, log := do(t, srv, "GET", "/api/v1/audit", auth, "")
		if strings.Contains(log, secret) {
			t.Fatalf("the history leaks a secret: %s", log)
		}
	}
	if !strings.Contains(out, `"hasPassword":true`) {
		t.Fatalf("reply: %s", out)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "softcam.json")); !strings.Contains(string(b), "clave-secreta-123") {
		t.Fatal("the secret must be saved on disk")
	}
	if resp, _ := do(t, srv, "PUT", "/api/v1/softcam", auth, `{"servers":[{"id":"x","host":"","port":1,"user":"u","password":"p"}]}`); resp.StatusCode != 422 {
		t.Fatalf("invalid settings: %d", resp.StatusCode)
	}
	if resp, _ := do(t, srv, "GET", "/api/v1/softcam", "", ""); resp.StatusCode != 401 {
		t.Fatalf("anonymous: %d", resp.StatusCode)
	}
}
