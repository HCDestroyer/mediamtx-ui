package configbundle

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"strings"
	"testing"

	"nodo/agent/internal/auth"
	"nodo/agent/internal/media"
	"nodo/agent/internal/play"
	"nodo/agent/internal/service"
	"nodo/agent/internal/stabilizer"
	"nodo/agent/internal/ts"
)

type nopStore struct{}

func (nopStore) Save([]service.Service) error { return nil }

func newNode(t *testing.T) Node {
	t.Helper()
	dir := t.TempDir()
	accounts, err := auth.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	ps, err := play.OpenStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	mgr := service.NewManager(ctx, media.Config{}, slog.New(slog.NewTextHandler(io.Discard, nil)), nopStore{})
	t.Cleanup(func() { mgr.StopAll(); cancel() })
	return Node{Services: mgr, Play: ps, Accounts: accounts, Version: "test"}
}

func svc(id, in, out string) service.Service {
	return service.Service{
		ID: id, Name: id, Enabled: false,
		Inputs:  []service.Input{{URL: in}},
		Outputs: []service.Output{{URL: out}},
		Profile: stabilizer.Profile{ServiceID: 100, PMTPID: 4096, Streams: []stabilizer.OutStream{{PID: 256, Selector: stabilizer.Selector{Kind: ts.KindVideo}}}},
	}
}

func add(t *testing.T, n Node, s service.Service) {
	t.Helper()
	if _, err := n.Services.Create(s); err != nil {
		t.Fatal(err)
	}
}

func TestCheckRefusesForeignAndNewerFiles(t *testing.T) {
	if err := (Document{Format: "other", Version: Version}).Check(); err == nil {
		t.Error("a foreign file was accepted")
	}
	if err := (Document{Format: Format, Version: Version + 1}).Check(); err == nil || !strings.Contains(err.Error(), "not supported") {
		t.Errorf("newer version: %v", err)
	}
	if err := (Document{Format: Format, Version: Version}).Check(); err != nil {
		t.Errorf("own file: %v", err)
	}
	rep := Node{}.Import(Document{Format: "x"}, Options{})
	if rep.Applied || len(rep.Errors) != 1 {
		t.Errorf("report: %+v", rep)
	}
}

func TestExportRedactsSecretsOnlyWhenAsked(t *testing.T) {
	n := newNode(t)
	add(t, n, svc("b", "https://viewer:hunter2@cdn.example/live.m3u8", "udp://127.0.0.1:41002"))
	add(t, n, svc("a", "udp://127.0.0.1:41011", "udp://127.0.0.1:41003"))
	if _, err := n.Play.Set(play.Config{Enabled: true, Default: play.ActionAllow, Users: []play.User{{Name: "mod", Token: "TOKEN-0123456789-ABCDEF"}}}); err != nil {
		t.Fatal(err)
	}

	open := n.Export(true)
	if !open.ContainsSecrets || (*open.Services)[0].ID != "a" || (*open.Services)[1].ID != "b" {
		t.Fatalf("services must be sorted by id: %+v", open.Services)
	}
	raw, _ := json.Marshal(open)
	if !strings.Contains(string(raw), "hunter2") || !strings.Contains(string(raw), "TOKEN-0123456789-ABCDEF") {
		t.Fatal("a document with secrets must carry them")
	}

	closed := n.Export(false)
	raw, _ = json.Marshal(closed)
	if strings.Contains(string(raw), "hunter2") || strings.Contains(string(raw), "TOKEN-0123456789-ABCDEF") {
		t.Fatalf("secret leaked: %s", raw)
	}
	// The live service must not have been changed by exporting without secrets.
	v, _ := n.Services.Get("b")
	if !strings.Contains(v.Service.Inputs[0].URL, "hunter2") {
		t.Fatal("export modified the running configuration")
	}
}

func TestImportServicesDryRunThenApplyMergeAndReplace(t *testing.T) {
	n := newNode(t)
	add(t, n, svc("keep", "udp://127.0.0.1:41011", "udp://127.0.0.1:41003"))
	add(t, n, svc("drop", "udp://127.0.0.1:41012", "udp://127.0.0.1:41004"))
	list := []service.Service{svc("keep", "udp://127.0.0.1:41011", "udp://127.0.0.1:41003"), svc("new", "udp://127.0.0.1:41013", "udp://127.0.0.1:41005")}
	doc := Document{Format: Format, Version: Version, Services: &list}

	rep := n.Import(doc, Options{DryRun: true, Replace: true})
	if rep.Applied || rep.Mode != "replace" || rep.Sections["services"].Created != 1 || rep.Sections["services"].Removed != 1 {
		t.Fatalf("dry run: %+v %+v", rep, rep.Sections["services"])
	}
	if _, err := n.Services.Get("new"); err == nil {
		t.Fatal("a dry run changed the node")
	}

	rep = n.Import(doc, Options{})
	if !rep.Applied || rep.Mode != "merge" {
		t.Fatalf("merge: %+v %v", rep, rep.Sections["services"])
	}
	if _, err := n.Services.Get("drop"); err != nil {
		t.Fatal("merge removed a service")
	}

	rep = n.Import(doc, Options{Replace: true})
	if !rep.Applied {
		t.Fatalf("replace: %+v %v", rep, rep.Sections["services"])
	}
	if _, err := n.Services.Get("drop"); err == nil {
		t.Fatal("replace kept a service the file does not have")
	}
}

func TestImportInvalidServiceChangesNothing(t *testing.T) {
	n := newNode(t)
	bad := svc("bad", "udp://127.0.0.1:41013", "udp://127.0.0.1:41005")
	bad.Inputs = nil
	list := []service.Service{svc("ok", "udp://127.0.0.1:41011", "udp://127.0.0.1:41003"), bad}
	rep := n.Import(Document{Format: Format, Version: Version, Services: &list}, Options{})
	if rep.Applied || len(rep.Sections["services"].Errors) == 0 {
		t.Fatalf("report: %+v %+v", rep, rep.Sections["services"])
	}
	if _, err := n.Services.Get("ok"); err == nil {
		t.Fatal("a section with errors was partly applied")
	}
}

func TestImportRestoresRedactedSecretsFromTheNode(t *testing.T) {
	n := newNode(t)
	add(t, n, svc("s", "https://viewer:hunter2@cdn.example/live.m3u8", "udp://127.0.0.1:41002"))
	doc := n.Export(false)
	doc.Accounts = nil // accounts exported without secrets cannot be imported: that is checked elsewhere
	rep := n.Import(doc, Options{})
	if !rep.Applied || len(rep.Sections["services"].Warnings) != 0 {
		t.Fatalf("report: %+v %+v", rep, rep.Sections["services"])
	}
	v, _ := n.Services.Get("s")
	if !strings.Contains(v.Service.Inputs[0].URL, "hunter2") {
		t.Fatalf("the password was lost: %s", v.Service.Inputs[0].URL)
	}
}

func TestImportRedactedServiceUnknownToTheNodeComesInDisabled(t *testing.T) {
	src := newNode(t)
	enabled := svc("s", "https://viewer:hunter2@cdn.example/live.m3u8", "udp://127.0.0.1:41002")
	add(t, src, enabled)
	doc := src.Export(false)
	doc.Accounts = nil
	(*doc.Services)[0].Enabled = true

	dst := newNode(t)
	rep := dst.Import(doc, Options{})
	if !rep.Applied {
		t.Fatalf("report: %+v %+v", rep, rep.Sections["services"])
	}
	if w := rep.Sections["services"].Warnings; len(w) == 0 || !strings.Contains(w[0], "credentials") {
		t.Fatalf("warnings: %v", w)
	}
	v, err := dst.Services.Get("s")
	if err != nil || v.Service.Enabled {
		t.Fatalf("service must exist and stay disabled: %v %+v", err, v.Service.Enabled)
	}
	if strings.Contains(v.Service.Inputs[0].URL, "***") {
		t.Fatalf("placeholder left in the address: %s", v.Service.Inputs[0].URL)
	}
}

func TestImportPlayKeepsKnownTokensAndMergesLists(t *testing.T) {
	n := newNode(t)
	if _, err := n.Play.Set(play.Config{Enabled: true, Default: play.ActionAllow,
		Pools: []play.Pool{{Name: "hotel", Entries: []string{"10.0.0.0/8"}}},
		Users: []play.User{{Name: "mod", Token: "TOKEN-0123456789-ABCDEF"}, {Name: "old", Token: "OLD-0123456789-ABCDEFGH"}}}); err != nil {
		t.Fatal(err)
	}
	in := play.Config{Enabled: true, Default: play.ActionAllow, Users: []play.User{{Name: "mod"}, {Name: "fresh"}}}

	rep := n.Import(Document{Format: Format, Version: Version, Play: &in}, Options{})
	if !rep.Applied {
		t.Fatalf("merge: %+v %+v", rep, rep.Sections["play"])
	}
	got := n.Play.Get()
	tokens := map[string]string{}
	for _, u := range got.Users {
		tokens[u.Name] = u.Token
	}
	if tokens["mod"] != "TOKEN-0123456789-ABCDEF" || tokens["old"] == "" || tokens["fresh"] == "" {
		t.Fatalf("users after merge: %v", tokens)
	}
	if w := rep.Sections["play"].Warnings; len(w) != 1 || !strings.Contains(w[0], "fresh") {
		t.Fatalf("a generated token must be reported: %v", w)
	}
	if len(got.Pools) != 1 {
		t.Fatalf("merge dropped the pool: %+v", got.Pools)
	}

	// Importing what the node already has changes nothing.
	same := n.Play.Get()
	rep = n.Import(Document{Format: Format, Version: Version, Play: &same}, Options{Replace: true})
	if !rep.Applied || rep.Sections["play"].Skipped != 1 || rep.Sections["play"].Updated != 0 {
		t.Fatalf("identical import: %+v", rep.Sections["play"])
	}

	// Replace drops what the file lacks.
	only := play.Config{Enabled: true, Default: play.ActionAllow, Users: []play.User{{Name: "solo", Token: "SOLO-0123456789-ABCDEFG"}}}
	if rep = n.Import(Document{Format: Format, Version: Version, Play: &only}, Options{Replace: true}); !rep.Applied {
		t.Fatalf("replace: %+v", rep.Sections["play"])
	}
	if got = n.Play.Get(); len(got.Users) != 1 || len(got.Pools) != 0 {
		t.Fatalf("after replace: %+v", got)
	}
}

func TestImportPlayRejectsAnInvalidConfig(t *testing.T) {
	n := newNode(t)
	bad := play.Config{Enabled: true, Default: "sometimes"}
	rep := n.Import(Document{Format: Format, Version: Version, Play: &bad}, Options{})
	if rep.Applied || len(rep.Sections["play"].Errors) == 0 {
		t.Fatalf("report: %+v", rep.Sections["play"])
	}
}

func TestImportAccountsRoundTrip(t *testing.T) {
	src := newNode(t)
	if err := src.Accounts.Create("root", "correct horse battery"); err != nil {
		t.Fatal(err)
	}
	if err := src.Accounts.Add("olga", "operator password", auth.RoleOperator); err != nil {
		t.Fatal(err)
	}
	doc := src.Export(true)

	dst := newNode(t)
	if err := dst.Accounts.Create("local", "another password 1"); err != nil {
		t.Fatal(err)
	}
	dry := dst.Import(doc, Options{DryRun: true, Actor: "local"})
	if dry.Applied || dry.Sections["accounts"].Created == 0 {
		t.Fatalf("dry run: %+v", dry.Sections["accounts"])
	}
	rep := dst.Import(doc, Options{Actor: "local"})
	if !rep.Applied || len(rep.Sections["accounts"].Errors) != 0 {
		t.Fatalf("import: %+v", rep.Sections["accounts"])
	}
	names := map[string]bool{}
	for _, a := range dst.Accounts.ExportAccounts(true) {
		names[a.Name] = true
	}
	if !names["root"] || !names["olga"] || !names["local"] {
		t.Fatalf("accounts after merge: %v", names)
	}
}

func TestImportIgnoresSectionsTheNodeLacks(t *testing.T) {
	list := []service.Service{}
	cfg := play.DefaultConfig()
	acc := []auth.AccountExport{}
	rep := Node{}.Import(Document{Format: Format, Version: Version, Services: &list, Play: &cfg, Accounts: &acc}, Options{})
	if !rep.Applied {
		t.Fatalf("report: %+v", rep)
	}
	for _, k := range []string{"services", "play", "accounts"} {
		if w := rep.Sections[k].Warnings; len(w) != 1 || !strings.Contains(w[0], "ignored") {
			t.Errorf("%s: %v", k, w)
		}
	}
}

// fakeExt is a module section that records what the importer asks of it.
type fakeExt struct {
	steps   []string
	fail    bool
	prepare int
}

func (f *fakeExt) Key() string                                             { return "fake" }
func (f *fakeExt) Export(secrets bool) any                                 { return map[string]bool{"secrets": secrets} }
func (f *fakeExt) PrepareServices(json.RawMessage, Options, *media.Config) { f.prepare++ }
func (f *fakeExt) Plan(raw json.RawMessage, _ Options, s *Section, early, late *[]Step) {
	if f.fail {
		s.Fail(io.ErrUnexpectedEOF)
		return
	}
	s.Created = 1
	*late = append(*late, func() error { f.steps = append(f.steps, "late"); return nil })
	*early = append(*early, func() error { f.steps = append(f.steps, "early"); return nil })
}

func TestExtensionsExportAndRunEarlyBeforeLate(t *testing.T) {
	ext := &fakeExt{}
	n := Node{Extensions: []Extension{ext}}
	doc := n.Export(true)
	if string(doc.Sections["fake"]) != `{"secrets":true}` {
		t.Fatalf("section: %s", doc.Sections["fake"])
	}
	rep := n.Import(doc, Options{})
	if !rep.Applied || strings.Join(ext.steps, ",") != "early,late" || ext.prepare != 0 {
		t.Fatalf("report %+v steps %v prepare %d", rep, ext.steps, ext.prepare)
	}
}

func TestExtensionErrorStopsTheWholeImport(t *testing.T) {
	ext := &fakeExt{fail: true}
	n := Node{Extensions: []Extension{ext}}
	rep := n.Import(n.Export(false), Options{})
	if rep.Applied || len(ext.steps) != 0 || len(rep.Sections["fake"].Errors) != 1 {
		t.Fatalf("report %+v steps %v", rep, ext.steps)
	}
}
