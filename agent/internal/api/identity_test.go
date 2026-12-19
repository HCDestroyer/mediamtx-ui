package api

import (
	"context"
	"io"
	"log/slog"
	"net/http/httptest"
	"strings"
	"testing"

	"nodo/agent/internal/media"
	"nodo/agent/internal/service"
)

func TestNodeNameIsSavedAndShownInInfo(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	mgr := service.NewManager(ctx, media.Config{}, slog.New(slog.NewTextHandler(io.Discard, nil)), nopStore{})
	dir := t.TempDir()
	srv := httptest.NewServer(New(Config{Token: token, DataDir: dir, Info: Info{Version: "test"}}, mgr))
	t.Cleanup(func() { srv.Close(); mgr.StopAll(); cancel() })
	bearer := "Bearer " + token

	if _, body := do(t, srv, "GET", "/api/v1/info", bearer, ""); strings.Contains(body, `"name"`) {
		t.Fatalf("no name yet, none in info: %s", body)
	}
	if resp, _ := do(t, srv, "PUT", "/api/v1/node", "", `{"name":"Hotel"}`); resp.StatusCode != 401 {
		t.Fatalf("renaming needs credentials: %d", resp.StatusCode)
	}
	resp, body := do(t, srv, "PUT", "/api/v1/node", bearer, `{"name":"  Hotel   Centro  "}`)
	if resp.StatusCode != 200 || !strings.Contains(body, `"name":"Hotel Centro"`) {
		t.Fatalf("%d %s", resp.StatusCode, body)
	}
	if _, body := do(t, srv, "GET", "/api/v1/info", bearer, ""); !strings.Contains(body, `"name":"Hotel Centro"`) {
		t.Fatalf("info carries the name: %s", body)
	}
	if resp, _ := do(t, srv, "PUT", "/api/v1/node", bearer, `{"name":"`+strings.Repeat("a", 61)+`"}`); resp.StatusCode != 422 {
		t.Fatalf("a name over 60 characters is refused: %d", resp.StatusCode)
	}
	if resp, _ := do(t, srv, "PUT", "/api/v1/node", bearer, `{"name":"a\u0007b"}`); resp.StatusCode != 422 {
		t.Fatalf("control characters are refused: %d", resp.StatusCode)
	}
	if _, body := do(t, srv, "GET", "/api/v1/info", bearer, ""); !strings.Contains(body, `"name":"Hotel Centro"`) {
		t.Fatalf("a refused rename keeps the old name: %s", body)
	}
	// A new agent on the same data keeps it; an empty name clears it.
	srv2 := httptest.NewServer(New(Config{Token: token, DataDir: dir}, mgr))
	defer srv2.Close()
	if _, body := do(t, srv2, "GET", "/api/v1/info", bearer, ""); !strings.Contains(body, `"name":"Hotel Centro"`) {
		t.Fatalf("the name survives a restart: %s", body)
	}
	if resp, _ := do(t, srv2, "PUT", "/api/v1/node", bearer, `{"name":""}`); resp.StatusCode != 200 {
		t.Fatalf("clearing: %d", resp.StatusCode)
	}
	if _, body := do(t, srv2, "GET", "/api/v1/info", bearer, ""); strings.Contains(body, `"name"`) {
		t.Fatalf("cleared: %s", body)
	}
}

func TestDescribeNodeRename(t *testing.T) {
	if a, _, _ := describe("PUT", "/api/v1/node"); a != "node.rename" {
		t.Fatalf("audit action %q", a)
	}
}
