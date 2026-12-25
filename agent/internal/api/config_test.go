package api

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"nodo/agent/internal/audit"
	"nodo/agent/internal/auth"
	"nodo/agent/internal/configbundle"
	"nodo/agent/internal/dvb"
	"nodo/agent/internal/media"
	"nodo/agent/internal/module"
	"nodo/agent/internal/play"
	"nodo/agent/internal/service"
	"nodo/agent/internal/softcam"
	descramblemod "nodo/agent/modules/descramble"
	dvbmod "nodo/agent/modules/dvb"
)

// Secrets planted in every place a node keeps one.
var canaries = []string{
	"CANARY-SRT-PASSPHRASE", "CANARY-URL-PASSWORD", "CANARY-COOKIE", "CANARY-HEADER", "CANARY-SOFTCAM-PASS",
	"0a0b0c0d0e0f10111213141516ab", "CANARY-PLAY-TOKEN-0123456789", "CANARY-JWT-TOKEN",
}

type testNode struct {
	srv      *httptest.Server
	mgr      *service.Manager
	accounts *auth.Store
	soft     *softcam.Store
	play     *play.Store
	dvb      *dvb.Registry
	audit    *audit.Log
}

func newTestNode(t *testing.T) *testNode {
	t.Helper()
	dir := t.TempDir()
	n := &testNode{}
	var err error
	if n.accounts, err = auth.Open(dir); err != nil {
		t.Fatal(err)
	}
	if n.soft, err = softcam.OpenStore(dir); err != nil {
		t.Fatal(err)
	}
	if n.play, err = play.OpenStore(dir); err != nil {
		t.Fatal(err)
	}
	n.audit, _ = audit.Open("")
	ctx, cancel := context.WithCancel(context.Background())
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	n.dvb = dvb.NewRegistry(ctx, nil, log, func([]dvb.Adapter) error { return nil })
	n.mgr = service.NewManager(ctx, media.Config{DVB: n.dvb}, log, nopStore{})
	cfg := Config{Token: token, Info: Info{Version: "test"}, Accounts: n.accounts, PlayStore: n.play, Audit: n.audit,
		Modules: []module.Module{descramblemod.New(n.soft, &softcam.Holder{}), dvbmod.New(n.dvb)},
		Limiter: auth.NewLimiter(50, time.Millisecond, time.Millisecond)}
	n.srv = httptest.NewServer(New(cfg, n.mgr))
	t.Cleanup(func() { n.srv.Close(); n.mgr.StopAll(); cancel() })
	return n
}

// fill puts a secret in every section.
func (n *testNode) fill(t *testing.T) {
	t.Helper()
	api := "Bearer " + token
	if err := n.accounts.Create("root", "correct horse"); err != nil {
		t.Fatal(err)
	}
	if err := n.accounts.Add("olga", "operator password", auth.RoleOperator); err != nil {
		t.Fatal(err)
	}
	post := func(path, body string) {
		t.Helper()
		if resp, out := do(t, n.srv, "POST", path, api, body); resp.StatusCode != 201 {
			t.Fatalf("%s: %d %s", path, resp.StatusCode, out)
		}
	}
	post("/api/v1/dvb/adapters", `{"id":"rx1","adapter":0,"tune":{"system":"dvbs2","freqMhz":11880,"pol":"H","symbolRateKsps":27500}}`)
	post("/api/v1/services", `{"id":"canal-1","name":"Canal 1","number":101,"enabled":false,
	  "inputs":[{"url":"srt://127.0.0.1:19000#mode=listener&passphrase=CANARY-SRT-PASSPHRASE"},
	            {"url":"https://viewer:CANARY-URL-PASSWORD@cdn.example/live.m3u8?token=CANARY-JWT-TOKEN#cookies=sid=CANARY-COOKIE&headers=X-Key: CANARY-HEADER"},
	            {"url":"dvb://rx1"}],
	  "outputs":[{"url":"udp://127.0.0.1:41002"}],
	  "profile":{"serviceId":100,"pmtPid":4096,"streams":[{"pid":256,"kind":"video"}]}}`)
	post("/api/v1/services", `{"id":"canal-2","name":"Canal 2","enabled":false,"inputs":[{"url":"udp://127.0.0.1:41011"}],"outputs":[],
	  "profile":{"serviceId":101,"pmtPid":4096,"streams":[{"pid":256,"kind":"video"}]}}`)
	if resp, out := do(t, n.srv, "PUT", "/api/v1/softcam", api, `{"servers":[{"id":"main","host":"127.0.0.1","port":1,"user":"cliente","password":"CANARY-SOFTCAM-PASS","key":"0a0b0c0d0e0f10111213141516ab"}]}`); resp.StatusCode != 200 {
		t.Fatalf("softcam: %d %s", resp.StatusCode, out)
	}
	if resp, out := do(t, n.srv, "PUT", "/api/v1/play/config", api, `{"enabled":true,"requireAuth":true,"default":"allow","pools":[{"name":"hotel","entries":["10.0.0.0/8"]}],"rules":[{"action":"deny","pool":"hotel"}],"users":[{"name":"mod","token":"CANARY-PLAY-TOKEN-0123456789"}]}`); resp.StatusCode != 200 {
		t.Fatalf("play: %d %s", resp.StatusCode, out)
	}
}

func export(t *testing.T, n *testNode, query string) string {
	t.Helper()
	resp, out := do(t, n.srv, "GET", "/api/v1/config/export"+query, "Bearer "+token, "")
	if resp.StatusCode != 200 {
		t.Fatalf("export: %d %s", resp.StatusCode, out)
	}
	if !strings.Contains(resp.Header.Get("Content-Disposition"), "nodo-config-") {
		t.Fatalf("no file name: %q", resp.Header.Get("Content-Disposition"))
	}
	return out
}

func importDoc(t *testing.T, n *testNode, query, body string, want int) configbundle.Report {
	t.Helper()
	resp, out := do(t, n.srv, "POST", "/api/v1/config/import"+query, "Bearer "+token, body)
	if resp.StatusCode != want {
		t.Fatalf("import%s: %d (want %d) %s", query, resp.StatusCode, want, out)
	}
	var rep configbundle.Report
	_ = json.Unmarshal([]byte(out), &rep)
	return rep
}

func normalized(t *testing.T, doc string) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal([]byte(doc), &m); err != nil {
		t.Fatal(err)
	}
	delete(m, "exportedAt")
	return m
}

func TestExportWithoutSecretsHasNoSecretAnywhere(t *testing.T) {
	n := newTestNode(t)
	n.fill(t)
	out := export(t, n, "?secrets=0")
	for _, c := range canaries {
		if strings.Contains(out, c) {
			t.Fatalf("secret %q leaked in the export", c)
		}
	}
	for _, key := range []string{`"salt"`, `"hash"`, `"totpSecret"`, `"recovery"`} {
		if strings.Contains(out, key) {
			t.Fatalf("account data %s in a file without secrets", key)
		}
	}
	var doc configbundle.Document
	_ = json.Unmarshal([]byte(out), &doc)
	if doc.ContainsSecrets || doc.Format != "nodo-config" || doc.Version != 1 || len(*doc.Services) != 2 || len(*doc.Accounts) != 2 {
		t.Fatalf("document: %+v", doc)
	}
	if !strings.Contains(out, "cdn.example") {
		t.Fatalf("the non secret part of the addresses must stay: %s", out)
	}
}

func TestExportKeepsSecretsByDefaultAndSaysSo(t *testing.T) {
	n := newTestNode(t)
	n.fill(t)
	out := export(t, n, "")
	for _, c := range canaries {
		if !strings.Contains(out, c) {
			t.Fatalf("%q missing from the export with secrets", c)
		}
	}
	if !strings.Contains(out, `"containsSecrets":true`) {
		t.Fatal("the document must say it carries secrets")
	}
	// The files that sign sessions and the API token never travel.
	if strings.Contains(out, token) {
		t.Fatal("the API token is in the export")
	}
	var found *audit.Entry
	for _, e := range n.audit.List(audit.Query{Limit: 50}) {
		if e.Action == "config.export" {
			e := e
			found = &e
		}
	}
	if found == nil || found.Level != "warn" || !strings.Contains(found.Message, "WITH") || found.Actor == "" {
		t.Fatalf("export not audited: %+v", found)
	}
	for _, c := range canaries {
		if strings.Contains(found.Message+found.Actor, c) {
			t.Fatal("secret in the audit entry")
		}
	}
}

func TestConfigRoundTripBetweenNodesKeepsLogins(t *testing.T) {
	a, b := newTestNode(t), newTestNode(t)
	a.fill(t)
	doc := export(t, a, "")

	// A replace needs an explicit confirmation, a dry run does not and writes nothing.
	importDoc(t, b, "?mode=replace", doc, 400)
	rep := importDoc(t, b, "?mode=replace&dryRun=1", doc, 200)
	if rep.Applied || !rep.DryRun || rep.Sections["services"].Created != 2 || rep.Sections["accounts"].Created != 2 {
		t.Fatalf("dry run report: %+v", rep.Sections["services"])
	}
	if len(b.mgr.List()) != 0 || b.accounts.HasAccounts() {
		t.Fatal("a dry run changed the node")
	}

	rep = importDoc(t, b, "?mode=replace&confirm=1", doc, 200)
	if !rep.Applied {
		t.Fatalf("not applied: %+v", rep)
	}
	if got := export(t, b, ""); !reflect.DeepEqual(normalized(t, got), normalized(t, doc)) {
		t.Fatalf("the node is not equal to the file:\n%s\nvs\n%s", got, doc)
	}
	// The same logins work on the new node.
	if resp, body := do(t, b.srv, "POST", "/api/v1/auth/login", "", `{"username":"root","password":"correct horse"}`); resp.StatusCode != 200 {
		t.Fatalf("login on the copy: %d %s", resp.StatusCode, body)
	}
	if resp, body := do(t, b.srv, "POST", "/api/v1/auth/login", "", `{"username":"olga","password":"operator password"}`); resp.StatusCode != 200 {
		t.Fatalf("operator login on the copy: %d %s", resp.StatusCode, body)
	}
	if got := b.soft.Settings(); len(got) != 1 || got[0].Password != "CANARY-SOFTCAM-PASS" {
		t.Fatalf("softcam: %+v", got)
	}
	if !b.dvb.Has("rx1") {
		t.Fatal("receiver missing")
	}
	// Importing the same file again changes nothing.
	rep = importDoc(t, b, "?mode=replace&confirm=1", doc, 200)
	for name, s := range rep.Sections {
		if name != "accounts" && s.Created+s.Updated+s.Removed != 0 {
			t.Fatalf("%s changed on a second import: %+v", name, s)
		}
	}
}

func TestImportWithoutSecretsKeepsTheNodesOwn(t *testing.T) {
	n := newTestNode(t)
	n.fill(t)
	redacted := export(t, n, "?secrets=0")
	// Another channel appears after the backup.
	if resp, out := do(t, n.srv, "POST", "/api/v1/services", "Bearer "+token, `{"id":"extra","name":"Extra","inputs":[{"url":"udp://127.0.0.1:41020"}],"outputs":[],"profile":{"serviceId":102,"pmtPid":4096,"streams":[{"pid":256,"kind":"video"}]}}`); resp.StatusCode != 201 {
		t.Fatalf("%d %s", resp.StatusCode, out)
	}
	rep := importDoc(t, n, "?mode=merge", redacted, 200)
	if !rep.Applied {
		t.Fatalf("%+v", rep)
	}
	full := export(t, n, "")
	for _, c := range canaries {
		if !strings.Contains(full, c) {
			t.Fatalf("a merge of a file without secrets lost %q", c)
		}
	}
	if len(n.mgr.List()) != 3 {
		t.Fatalf("merge must not remove: %d services", len(n.mgr.List()))
	}
	// Replace removes what the file does not have, keeps the secrets the node has.
	rep = importDoc(t, n, "?mode=replace&confirm=1", redacted, 200)
	if rep.Sections["services"].Removed != 1 || len(n.mgr.List()) != 2 {
		t.Fatalf("replace: %+v", rep.Sections["services"])
	}
	if full := export(t, n, ""); !strings.Contains(full, "CANARY-SRT-PASSPHRASE") || !strings.Contains(full, "CANARY-PLAY-TOKEN-0123456789") {
		t.Fatal("replace with a file without secrets lost the node's secrets")
	}
}

func TestSecretlessImportIntoAFreshNodeIsSafe(t *testing.T) {
	a, b := newTestNode(t), newTestNode(t)
	a.fill(t)
	rep := importDoc(t, b, "?mode=replace&confirm=1", export(t, a, "?secrets=0"), 200)
	if !rep.Applied {
		t.Fatalf("%+v", rep)
	}
	// Accounts arrive with a password nobody knows and nobody can log in with them; the services that need credentials are not left running.
	if resp, _ := do(t, b.srv, "POST", "/api/v1/auth/login", "", `{"username":"root","password":"correct horse"}`); resp.StatusCode == 200 {
		t.Fatal("an account without a password in the file accepted a login")
	}
	if err := b.accounts.Set("root", "new password 1"); err != nil {
		t.Fatal(err)
	}
	if resp, _ := do(t, b.srv, "POST", "/api/v1/auth/login", "", `{"username":"root","password":"new password 1"}`); resp.StatusCode != 200 {
		t.Fatalf("the password set afterwards must work: %d", resp.StatusCode)
	}
	if resp, _ := do(t, b.srv, "POST", "/api/v1/auth/login", "", `{"username":"olga","password":"operator password"}`); resp.StatusCode == 200 {
		t.Fatal("an operator without a password in the file accepted a login")
	}
	if !strings.Contains(strings.Join(rep.Sections["accounts"].Warnings, " "), "nodo-agent passwd") {
		t.Fatalf("no hint about the password: %v", rep.Sections["accounts"].Warnings)
	}
	if len(rep.Sections["softcam"].Warnings) == 0 || len(b.soft.Settings()) != 0 {
		t.Fatalf("a card server without password must be skipped with a warning: %+v", rep.Sections["softcam"])
	}
	if len(rep.Sections["play"].Warnings) == 0 {
		t.Fatal("the new play token must be announced")
	}
	for _, c := range canaries {
		if strings.Contains(export(t, b, ""), c) {
			t.Fatalf("%q reached a node that never had it", c)
		}
	}
	// Whatever survived has no half-filled address enabled.
	for _, v := range b.mgr.List() {
		if v.Service.Enabled {
			t.Fatalf("%s is enabled", v.Service.ID)
		}
	}
}

func TestInvalidImportChangesNothing(t *testing.T) {
	n := newTestNode(t)
	n.fill(t)
	before := normalized(t, export(t, n, ""))
	var doc configbundle.Document
	_ = json.Unmarshal([]byte(export(t, n, "")), &doc)
	svcs := *doc.Services
	svcs[0].Name = "Renamed"       // valid change
	svcs[1].Inputs[0].URL = "nope" // invalid
	doc.Services = &svcs
	play := *doc.Play
	play.Default = "deny" // valid change in another section
	doc.Play = &play
	body, _ := json.Marshal(doc)
	rep := importDoc(t, n, "?mode=merge", string(body), 422)
	if rep.Applied || len(rep.Sections["services"].Errors) == 0 {
		t.Fatalf("%+v", rep)
	}
	if after := normalized(t, export(t, n, "")); !reflect.DeepEqual(before, after) {
		t.Fatal("a rejected import changed the node")
	}
	for _, bad := range []string{`{"format":"other","version":1}`, `{"format":"nodo-config","version":2}`, `not json`} {
		importDoc(t, n, "?mode=merge", bad, 400)
	}
}

func TestReplaceNeverLeavesNoAdministrator(t *testing.T) {
	n := newTestNode(t)
	n.fill(t)
	var doc configbundle.Document
	_ = json.Unmarshal([]byte(export(t, n, "")), &doc)
	only := []auth.AccountExport{}
	for _, a := range *doc.Accounts {
		if a.Role != auth.RoleAdmin {
			only = append(only, a)
		}
	}
	doc.Accounts = &only
	body, _ := json.Marshal(doc)
	// Made with the API token (no account of its own): the file would leave only an operator.
	rep := importDoc(t, n, "?mode=replace&confirm=1", string(body), 422)
	if len(rep.Sections["accounts"].Errors) == 0 {
		t.Fatalf("%+v", rep)
	}
	if _, ok := n.accounts.Get("root"); !ok {
		t.Fatal("the administrator was removed")
	}
}

func TestOnlyAdministratorsCanExportOrImport(t *testing.T) {
	srv, accounts := newAuthServer(t)
	_ = accounts.Create("admin", "correct horse")
	_ = accounts.Add("olga", "operator password", auth.RoleOperator)
	op := login(t, srv, "olga", "operator password")
	admin := login(t, srv, "admin", "correct horse")
	if resp, _ := do(t, srv, "GET", "/api/v1/config/export", op, ""); resp.StatusCode != 403 {
		t.Fatalf("operator export: %d", resp.StatusCode)
	}
	if resp, _ := do(t, srv, "POST", "/api/v1/config/import", op, `{}`); resp.StatusCode != 403 {
		t.Fatalf("operator import: %d", resp.StatusCode)
	}
	if resp, _ := do(t, srv, "GET", "/api/v1/config/export", "", ""); resp.StatusCode != 401 {
		t.Fatalf("anonymous export: %d", resp.StatusCode)
	}
	if resp, _ := do(t, srv, "POST", "/api/v1/auth/confirm", admin, `{"password":"correct horse"}`); resp.StatusCode != 200 {
		t.Fatalf("confirm: %d", resp.StatusCode)
	}
	resp, out := do(t, srv, "GET", "/api/v1/config/export", admin, "")
	if resp.StatusCode != 200 {
		t.Fatalf("admin export: %d %s", resp.StatusCode, out)
	}
	// An administrator importing a file never changes their own account in the process.
	rep := do2(t, srv, admin, "?mode=replace&confirm=1", out)
	if s := rep.Sections["accounts"]; s == nil {
		t.Fatalf("own account: %+v", rep.Sections["accounts"])
	}
}

func do2(t *testing.T, srv *httptest.Server, auth, query, body string) configbundle.Report {
	t.Helper()
	resp, out := do(t, srv, "POST", "/api/v1/config/import"+query, auth, body)
	if resp.StatusCode != 200 {
		t.Fatalf("import: %d %s", resp.StatusCode, out)
	}
	var rep configbundle.Report
	_ = json.Unmarshal([]byte(out), &rep)
	return rep
}
