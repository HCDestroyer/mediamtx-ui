package api

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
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
		{http.MethodPut, "/api/v1/iptv/subscribers/4/owner", "iptv.subscriber.hand_over"},
		{http.MethodPut, "/api/v1/iptv/resellers/pedro", "iptv.reseller.save"},
		{http.MethodDelete, "/api/v1/iptv/resellers/pedro", "iptv.reseller.delete"},
		{http.MethodPost, "/api/v1/iptv/resellers/pedro/credits", "iptv.reseller.credits"},
		{http.MethodPost, "/api/v1/iptv/reseller/lines", "iptv.reseller.sale"},
		{http.MethodPost, "/api/v1/iptv/reseller/trials", "iptv.reseller.trial"},
		{http.MethodPut, "/api/v1/iptv/reseller/lines/42", "iptv.reseller.line_edit"},
		{http.MethodDelete, "/api/v1/iptv/reseller/lines/42", "iptv.reseller.line_delete"},
		{http.MethodPost, "/api/v1/iptv/reseller/lines/42/extend", "iptv.reseller.extend"},
		{http.MethodPost, "/api/v1/iptv/reseller/lines/42/password", "iptv.reseller.line_password"},
		{http.MethodPost, "/api/v1/iptv/reseller/lines/42/screens", "iptv.reseller.screen_add"},
		{http.MethodDelete, "/api/v1/iptv/reseller/lines/42/screens/7", "iptv.reseller.screen_remove"},
	} {
		action, _, msg := describe(c.method, c.path)
		if action != c.action || msg == "" {
			t.Errorf("%s %s: %q %q", c.method, c.path, action, msg)
		}
	}
	for _, p := range []string{"/api/v1/iptv/subscribers/4/password", "/api/v1/iptv/reseller/lines/42/password"} {
		if _, _, msg := describe(http.MethodPost, p); !strings.Contains(msg, "***") {
			t.Errorf("password change reads %q", msg)
		}
	}
	if _, _, msg := describe(http.MethodPost, "/api/v1/iptv/reseller/lines/42/extend"); !strings.Contains(msg, "42") {
		t.Errorf("the line's id belongs in the message: %q", msg)
	}
}

func TestAuditTargetNamesTheIPTVItem(t *testing.T) {
	for path, want := range map[string]string{
		"/api/v1/iptv/subscribers/4/owner":      "4",
		"/api/v1/iptv/resellers/pedro/credits":  "pedro",
		"/api/v1/iptv/reseller/lines/42/extend": "42",
		"/api/v1/iptv/reseller/trials":          "",
		"/api/v1/iptv/devices/import":           "",
		"/api/v1/iptv/subscribers":              "",
		"/api/v1/services/abc":                  "",
		"/api/v1/iptv/channels/canal-local":     "canal-local",
	} {
		if got := auditTarget(path); got != want {
			t.Errorf("%s: %q, want %q", path, got, want)
		}
	}
}

// Every change made through the panel is in the history and reads in Spanish: each mutating route of the agent and
// its modules either has an action code with a label in the panel's Spanish texts (audit.actions, in src/i18n/es.ts or
// one of its pieces under src/i18n/es/), or is listed here as one that changes nothing or writes its own entry.
func TestEveryChangeIsRecordedWithASpanishLabel(t *testing.T) {
	es, err := os.ReadFile("../../../src/i18n/es.ts")
	if err != nil {
		t.Skip("the panel's texts are not next to the agent")
	}
	pieces, _ := filepath.Glob("../../../src/i18n/es/*.ts")
	more, _ := filepath.Glob("../../../src/i18n/es/*/*.ts")
	for _, f := range append(pieces, more...) {
		src, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		es = append(es, src...)
	}
	notChanges := map[string]bool{
		"POST /api/v1/auth/login": true, "POST /api/v1/auth/login/2fa": true, "POST /api/v1/auth/setup": true, // auth entries
		"POST /api/v1/auth/confirm": true, "POST /api/v1/auth/logout": true, "POST /api/v1/auth/logout-all": true,
		"POST /api/v1/auth/2fa/setup": true, "POST /api/v1/auth/2fa/enable": true, "POST /api/v1/auth/2fa/disable": true,
		"POST /api/v1/auth/2fa/recovery": true,
		"POST /api/v1/probe":             true, "POST /api/v1/mediamtx/validate": true, "POST /api/v1/host/benchmark": true, // checks
		"POST /api/v1/multicast/check": true, "POST /api/v1/multicast/test": true, "DELETE /api/v1/multicast/test": true,
		"POST /api/v1/services/{id}/preview": true, "DELETE /api/v1/services/{id}/preview": true, "POST /api/v1/slate/preview": true,
		"POST /api/v1/iptv/catalog/import": true,                                                                                                           // the module writes its own entry
		"POST /api/v1/relay/catalog":       true, "POST /api/v1/relay/authorize": true, "POST /api/v1/relay/check": true, "POST /api/v1/radio/check": true, // machine calls
		"POST /api/v1/bonding/check": true, "PUT /api/v1/videos/{id}/data": true, // the pieces of an upload already written down
	}
	var files []string
	for _, g := range []string{"*.go", "../../modules/*/*.go", "../../modules/*/*/*.go"} {
		f, _ := filepath.Glob(g)
		files = append(files, f...)
	}
	route := regexp.MustCompile(`HandleFunc\("(POST|PUT|PATCH|DELETE) (/api/v1/[^"]+)"`)
	param := regexp.MustCompile(`\{[a-zA-Z.]+\}`)
	checked := 0
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		src, _ := os.ReadFile(f)
		for _, m := range route.FindAllStringSubmatch(string(src), -1) {
			key := m[1] + " " + m[2]
			action, _, _ := describe(m[1], param.ReplaceAllString(m[2], "7"))
			if action == "" {
				if !notChanges[key] {
					t.Errorf("%s (%s) changes something but leaves no trace in the history", key, filepath.Base(f))
				}
				continue
			}
			checked++
			if strings.Contains(action, "7") {
				t.Errorf("%s: an id in the action code %q", key, action)
			}
			if !strings.Contains(string(es), `"`+action+`":`) {
				t.Errorf("%s: %q has no label in es.ts (audit.actions)", key, action)
			}
		}
	}
	if checked < 100 {
		t.Fatalf("checked only %d routes", checked)
	}
}
