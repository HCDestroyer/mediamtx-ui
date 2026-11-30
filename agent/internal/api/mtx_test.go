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

	"nodo/agent/internal/media"
	"nodo/agent/internal/mtxconf"
	"nodo/agent/internal/play"
	"nodo/agent/internal/service"
)

func newMTXServer(t *testing.T) (*httptest.Server, string) {
	t.Helper()
	dir := t.TempDir()
	base := filepath.Join(dir, "mediamtx.yml")
	if err := os.WriteFile(base, []byte("api: yes\npaths:\n  canal63:\n    source: publisher\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	reject := func(path string) error {
		data, _ := os.ReadFile(path)
		if strings.Contains(string(data), "badParam") {
			return &mtxconf.InvalidError{Message: "unknown parameter badParam"}
		}
		return nil
	}
	mgr, err := mtxconf.New(mtxconf.Paths{Base: base, Overlay: filepath.Join(dir, "n", "overlay.yml"), Out: filepath.Join(dir, "n", "mediamtx.yml")}, reject)
	if err != nil {
		t.Fatal(err)
	}
	mgr.SetMinGap(0)
	ctx, cancel := context.WithCancel(context.Background())
	svc := service.NewManager(ctx, media.Config{}, slog.New(slog.NewTextHandler(io.Discard, nil)), nopStore{})
	srv := httptest.NewServer(New(Config{Token: token, Info: Info{Version: "test"}, MediaMTX: mgr}, svc))
	t.Cleanup(func() { srv.Close(); svc.StopAll(); cancel() })
	return srv, filepath.Join(dir, "n", "mediamtx.yml")
}

func TestMediaMTXConfigNeedsAuthAndIsOptional(t *testing.T) {
	srv, _ := newMTXServer(t)
	if resp, _ := do(t, srv, "GET", "/api/v1/mediamtx/config", "", ""); resp.StatusCode != 401 {
		t.Fatalf("anonymous: %d", resp.StatusCode)
	}
	if resp, _ := do(t, newServer(t), "GET", "/api/v1/mediamtx/config", "Bearer "+token, ""); resp.StatusCode != 404 {
		t.Fatalf("disabled feature: %d", resp.StatusCode)
	}
}

func TestValidateApplyAndUndoOverHTTP(t *testing.T) {
	srv, out := newMTXServer(t)
	auth := "Bearer " + token

	_, body := do(t, srv, "POST", "/api/v1/mediamtx/validate", auth, `{"overlay":"srtPassphrase: hunter2hunter2\npaths:\n  nuevo:\n    source: publisher\n"}`)
	if !strings.Contains(body, `"ok":true`) || strings.Contains(body, "hunter2") || !strings.Contains(body, "canal63") {
		t.Fatalf("validate: %s", body)
	}
	if _, err := os.Stat(out); err == nil {
		t.Fatal("validate must not write")
	}

	_, body = do(t, srv, "POST", "/api/v1/mediamtx/validate", auth, `{"overlay":"badParam: 1\n"}`)
	if !strings.Contains(body, `"ok":false`) || !strings.Contains(body, "badParam") {
		t.Fatalf("invalid validate: %s", body)
	}

	if resp, body := do(t, srv, "PUT", "/api/v1/mediamtx/config", auth, `{"overlay":"badParam: 1\n"}`); resp.StatusCode != 422 || !strings.Contains(body, "badParam") {
		t.Fatalf("invalid apply: %d %s", resp.StatusCode, body)
	}
	if _, err := os.Stat(out); err == nil {
		t.Fatal("a rejected configuration was written")
	}

	resp, body := do(t, srv, "PUT", "/api/v1/mediamtx/config", auth, `{"overlay":"logLevel: info\n"}`)
	if resp.StatusCode != 200 || !strings.Contains(body, `"outFound":true`) {
		t.Fatalf("apply: %d %s", resp.StatusCode, body)
	}
	do(t, srv, "PUT", "/api/v1/mediamtx/config", auth, `{"overlay":"logLevel: debug\n"}`)
	if data, _ := os.ReadFile(out); !strings.Contains(string(data), "logLevel: debug") || !strings.Contains(string(data), "api: yes") {
		t.Fatalf("merged file: %s", data)
	}
	if resp, body := do(t, srv, "POST", "/api/v1/mediamtx/undo", auth, ""); resp.StatusCode != 200 || !strings.Contains(body, "info") {
		t.Fatalf("undo: %d %s", resp.StatusCode, body)
	}
	if resp, _ := do(t, srv, "POST", "/api/v1/mediamtx/undo", auth, ""); resp.StatusCode != 409 {
		t.Fatalf("nothing left to undo: %d", resp.StatusCode)
	}
}

func TestPathsAreKeptInTheAdditionalFile(t *testing.T) {
	srv, out := newMTXServer(t)
	auth := "Bearer " + token
	if resp, _ := do(t, srv, "PUT", "/api/v1/mediamtx/paths/cams/patio", auth, `{"conf":{"source":"publisher"}}`); resp.StatusCode != 204 {
		t.Fatalf("set: %d", resp.StatusCode)
	}
	if resp, _ := do(t, srv, "PATCH", "/api/v1/mediamtx/paths/canal63", auth, `{"conf":{"maxReaders":3}}`); resp.StatusCode != 204 {
		t.Fatalf("patch: %d", resp.StatusCode)
	}
	data, _ := os.ReadFile(out)
	for _, want := range []string{"cams/patio", "maxReaders: 3", "source: publisher"} {
		if !strings.Contains(string(data), want) {
			t.Errorf("%q missing:\n%s", want, data)
		}
	}
	if resp, _ := do(t, srv, "DELETE", "/api/v1/mediamtx/paths/cams/patio", auth, ""); resp.StatusCode != 204 {
		t.Fatalf("remove: %d", resp.StatusCode)
	}
	if data, _ := os.ReadFile(out); strings.Contains(string(data), "cams/patio") {
		t.Fatalf("not removed:\n%s", data)
	}
	if resp, body := do(t, srv, "PUT", "/api/v1/mediamtx/paths/x", auth, `{"conf":{"badParam":1}}`); resp.StatusCode != 422 || !strings.Contains(body, "badParam") {
		t.Fatalf("invalid: %d %s", resp.StatusCode, body)
	}
	if resp, _ := do(t, srv, "PUT", "/api/v1/mediamtx/paths/x", auth, `{}`); resp.StatusCode != 400 {
		t.Fatalf("missing conf: %d", resp.StatusCode)
	}
	if resp, _ := do(t, srv, "PUT", "/api/v1/mediamtx/paths/x", "", `{"conf":{}}`); resp.StatusCode != 401 {
		t.Fatalf("anonymous: %d", resp.StatusCode)
	}
}

func TestHostViewNeedsAuthAndIsOptional(t *testing.T) {
	srv := newServer(t)
	if resp, _ := do(t, srv, "GET", "/api/v1/host", "", ""); resp.StatusCode != 401 {
		t.Fatalf("anonymous: %d", resp.StatusCode)
	}
	if resp, _ := do(t, srv, "GET", "/api/v1/host", "Bearer "+token, ""); resp.StatusCode != 404 {
		t.Fatalf("disabled: %d", resp.StatusCode)
	}
}

func TestPlayConfigAndClientsOverTheAPI(t *testing.T) {
	store, err := play.OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	mgr := service.NewManager(ctx, media.Config{}, slog.New(slog.NewTextHandler(io.Discard, nil)), nopStore{})
	srv := httptest.NewServer(New(Config{Token: token, Info: Info{Version: "test"}, Play: play.NewHandler(store, mgr), PlayStore: store}, mgr))
	t.Cleanup(func() { srv.Close(); mgr.StopAll(); cancel() })
	auth := "Bearer " + token

	if resp, _ := do(t, srv, "GET", "/api/v1/play/config", "", ""); resp.StatusCode != 401 {
		t.Fatalf("anonymous config: %d", resp.StatusCode)
	}
	// HTTP play is off by default: /play/ does not exist, even with the API token.
	if resp, _ := do(t, srv, "GET", "/play/playlist.m3u", auth, ""); resp.StatusCode != 404 {
		t.Fatalf("off by default: %d", resp.StatusCode)
	}
	_, body := do(t, srv, "GET", "/api/v1/play/config", auth, "")
	if !strings.Contains(body, `"enabled":false`) || !strings.Contains(body, `"pools":[]`) {
		t.Fatalf("default config: %s", body)
	}
	resp, body := do(t, srv, "PUT", "/api/v1/play/config", auth, `{"enabled":true,"requireAuth":true,"users":[{"name":"ana"}],"pools":[{"name":"hotel","entries":["10.0.0.0/24"]}],"rules":[{"action":"deny","pool":"hotel"}]}`)
	if resp.StatusCode != 200 || !strings.Contains(body, `"token":"`) {
		t.Fatalf("set: %d %s", resp.StatusCode, body)
	}
	if resp, body := do(t, srv, "PUT", "/api/v1/play/config", auth, `{"enabled":true,"rules":[{"action":"allow","pool":"missing"}]}`); resp.StatusCode != 422 || !strings.Contains(body, "missing") {
		t.Fatalf("invalid: %d %s", resp.StatusCode, body)
	}
	if resp, _ := do(t, srv, "PUT", "/api/v1/play/config", auth, `{"enabled":true,"surprise":1}`); resp.StatusCode != 400 {
		t.Fatalf("unknown field: %d", resp.StatusCode)
	}
	if _, body := do(t, srv, "GET", "/api/v1/play/config", auth, ""); !strings.Contains(body, `"requireAuth":true`) {
		t.Fatalf("a rejected change must not alter the config: %s", body)
	}
	// Viewers need their token, not the API token.
	if resp, _ := do(t, srv, "GET", "/play/playlist.m3u", "", ""); resp.StatusCode != 401 {
		t.Fatalf("play without credentials: %d", resp.StatusCode)
	}
	if _, body := do(t, srv, "GET", "/api/v1/play/clients", auth, ""); strings.TrimSpace(body) != "[]" {
		t.Fatalf("clients: %s", body)
	}
}
