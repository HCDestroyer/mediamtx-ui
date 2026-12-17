package api

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"nodo/agent/internal/audit"
	"nodo/agent/internal/media"
	"nodo/agent/internal/service"
)

func TestHistoryRecordsChangesWithWhatChanged(t *testing.T) {
	hist, _ := audit.Open("")
	ctx, cancel := context.WithCancel(context.Background())
	mgr := service.NewManager(ctx, media.Config{}, slog.New(slog.NewTextHandler(io.Discard, nil)), nopStore{})
	srv := httptest.NewServer(New(Config{Token: token, Audit: hist}, mgr))
	t.Cleanup(func() { srv.Close(); mgr.StopAll(); cancel() })
	auth := "Bearer " + token

	do(t, srv, "POST", "/api/v1/services", auth, goodService)
	renamed := strings.Replace(goodService, `"Deportes HD"`, `"Deportes 4K"`, 1)
	if resp, body := do(t, srv, "PUT", "/api/v1/services/deportes-hd", auth, renamed); resp.StatusCode != 200 {
		t.Fatalf("update: %d %s", resp.StatusCode, body)
	}
	do(t, srv, "PUT", "/api/v1/services/missing", auth, renamed) // fails: must be recorded as such

	_, body := do(t, srv, "GET", "/api/v1/audit?service=deportes-hd", auth, "")
	var out struct{ Entries []audit.Entry }
	if err := json.Unmarshal([]byte(body), &out); err != nil {
		t.Fatal(err)
	}
	if len(out.Entries) != 2 || out.Entries[0].Action != "service.update" || out.Entries[1].Action != "service.create" {
		t.Fatalf("entries: %s", body)
	}
	if d := out.Entries[0].Detail; len(d) == 0 || d[0] != "name" {
		t.Fatalf("an edit must list what it touched: %v", d)
	}
	if out.Entries[0].Actor != "api-token" {
		t.Fatalf("actor: %q", out.Entries[0].Actor)
	}
	_, body = do(t, srv, "GET", "/api/v1/audit?level=warn", auth, "")
	if !strings.Contains(body, "service.update.failed") {
		t.Fatalf("failed changes must be kept: %s", body)
	}
	if resp, _ := do(t, srv, "GET", "/api/v1/audit", "", ""); resp.StatusCode != 401 {
		t.Fatalf("the history needs credentials: %d", resp.StatusCode)
	}
}

func TestBenchmarkEndpoint(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	mgr := service.NewManager(ctx, media.Config{}, slog.New(slog.NewTextHandler(io.Discard, nil)), nopStore{})
	srv := httptest.NewServer(New(Config{Token: token, DataDir: t.TempDir()}, mgr))
	t.Cleanup(func() { srv.Close(); mgr.StopAll(); cancel() })
	if resp, _ := do(t, srv, "POST", "/api/v1/host/benchmark?seconds=3", "", ""); resp.StatusCode != 401 {
		t.Fatalf("needs credentials: %d", resp.StatusCode)
	}
	resp, body := do(t, srv, "POST", "/api/v1/host/benchmark?seconds=3", "Bearer "+token, "")
	if resp.StatusCode != 200 || !strings.Contains(body, `"channels8Mbps"`) {
		t.Fatalf("%d %s", resp.StatusCode, body)
	}
}

func TestDescribeIPTV(t *testing.T) {
	for _, c := range []struct{ method, path, action string }{
		{http.MethodPost, "/api/v1/iptv/subscribers", "iptv.subscribers.create"},
		{http.MethodPut, "/api/v1/iptv/subscribers/4", "iptv.subscribers.put"},
		{http.MethodPost, "/api/v1/iptv/subscribers/4/password", "iptv.subscriber.password"},
		{http.MethodPost, "/api/v1/iptv/subscribers/4/link", "iptv.subscriber.link"},
		{http.MethodDelete, "/api/v1/iptv/devices/9", "iptv.devices.delete"},
		{http.MethodPost, "/api/v1/iptv/argos/sync", "iptv.argos.sync"},
	} {
		action, _, msg := describe(c.method, c.path)
		if action != c.action || msg == "" {
			t.Errorf("%s %s: %q %q", c.method, c.path, action, msg)
		}
	}
	if _, _, msg := describe(http.MethodPost, "/api/v1/iptv/subscribers/4/password"); !strings.Contains(msg, "***") {
		t.Errorf("password change reads %q", msg)
	}
}
