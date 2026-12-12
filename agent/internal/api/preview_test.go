package api

import (
	"context"
	"io"
	"log/slog"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"nodo/agent/internal/media"
	"nodo/agent/internal/preview"
	"nodo/agent/internal/service"
)

func newPreviewServer(t *testing.T, ffmpeg string) *httptest.Server {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	mgr := service.NewManager(ctx, media.Config{}, slog.New(slog.NewTextHandler(io.Discard, nil)), nopStore{})
	pm := preview.New(ffmpeg, preview.FromManager(mgr), filepath.Join(t.TempDir(), "preview"), preview.Options{})
	srv := httptest.NewServer(New(Config{Token: token, Info: Info{Version: "test"}, Preview: pm}, mgr))
	t.Cleanup(func() { srv.Close(); pm.Close(); mgr.StopAll(); cancel() })
	return srv
}

func TestPreviewRoutesNeedAuthAndReportWhyTheyCannotStart(t *testing.T) {
	srv := newPreviewServer(t, "ffmpeg")
	auth := "Bearer " + token
	if resp, _ := do(t, srv, "POST", "/api/v1/services/x/preview", "", ""); resp.StatusCode != 401 {
		t.Fatalf("POST without token: %d", resp.StatusCode)
	}
	if resp, _ := do(t, srv, "GET", "/api/v1/services/x/preview/index.m3u8", "", ""); resp.StatusCode != 401 {
		t.Fatalf("GET without token: %d", resp.StatusCode)
	}
	if resp, _ := do(t, srv, "POST", "/api/v1/services/nope/preview", auth, ""); resp.StatusCode != 404 {
		t.Fatalf("unknown service: %d", resp.StatusCode)
	}
	if resp, _ := do(t, srv, "GET", "/api/v1/services/nope/preview/index.m3u8", auth, ""); resp.StatusCode != 404 {
		t.Fatalf("no session: %d", resp.StatusCode)
	}
	if resp, _ := do(t, srv, "DELETE", "/api/v1/services/nope/preview", auth, ""); resp.StatusCode != 204 {
		t.Fatalf("stopping nothing: %d", resp.StatusCode)
	}
}

// A service that does not exist is reported as such even when FFmpeg is missing (as on a CI machine).
func TestPreviewChecksTheServiceBeforeFFmpeg(t *testing.T) {
	srv := newPreviewServer(t, "definitely-not-ffmpeg")
	if resp, _ := do(t, srv, "POST", "/api/v1/services/nope/preview", "Bearer "+token, ""); resp.StatusCode != 404 {
		t.Fatalf("got %d", resp.StatusCode)
	}
}

func TestPreviewRoutesAbsentWhenNotConfigured(t *testing.T) {
	srv := newServer(t)
	if resp, _ := do(t, srv, "POST", "/api/v1/services/x/preview", "Bearer "+token, ""); resp.StatusCode != 404 {
		t.Fatalf("got %d", resp.StatusCode)
	}
}
