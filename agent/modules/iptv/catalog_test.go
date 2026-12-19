package iptv

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"nodo/agent/internal/audit"
	"nodo/agent/internal/module"
)

// catalogAPI serves the module's admin routes with nobody to check, as the API does for an administrator.
func catalogAPI(m *Module) func(method, path string, body []byte) *httptest.ResponseRecorder {
	mux := http.NewServeMux()
	pass := func(h http.HandlerFunc) http.HandlerFunc { return h }
	m.Routes(module.Router{Mux: mux, Auth: pass, Operator: pass, Admin: pass, Support: pass})
	return func(method, path string, body []byte) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, bytes.NewReader(body))
		req = req.WithContext(module.WithActor(req.Context(), "admin"))
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, req)
		return w
	}
}

// seedLineup fills a node with a full lineup: two categories, stream ids of the old panel, two bouquets in their
// own order, a package with a start channel and a price, two logos (one used) and a subscriber with its password.
func seedLineup(t *testing.T, m *Module) {
	t.Helper()
	seed(t, m, 2) // "Locales", canal-local's outside logo, "Básico", "Hogar", abonado-1
	if _, err := m.store.ChannelMetas([]string{"canal-local", "noticias", "oculto"}); err != nil {
		t.Fatal(err)
	}
	kids, err := m.store.PutCategory(Category{Name: "Infantil", Sort: -1, Kids: true})
	if err != nil {
		t.Fatal(err)
	}
	used, err := m.store.AddLogo("Noticias 24.png", pngBytes(t, 3))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.store.AddLogo("sin usar.png", pngBytes(t, 4)); err != nil {
		t.Fatal(err)
	}
	if _, err := m.store.SetChannelMeta(ChannelMeta{ServiceID: "noticias", StreamID: 7, CategoryID: kids.ID, EPGID: "noticias.gt", Logo: used.Path}); err != nil {
		t.Fatal(err)
	}
	cats, _ := m.store.Categories()
	var locales int64
	for _, c := range cats {
		if c.Name == "Locales" {
			locales = c.ID
		}
	}
	if _, err := m.store.SetChannelMeta(ChannelMeta{ServiceID: "canal-local", StreamID: 101, CategoryID: locales, Logo: "https://example.com/l.png"}); err != nil {
		t.Fatal(err)
	}
	b2, err := m.store.PutBouquet(Bouquet{Name: "Noticias", Sort: -5, Channels: []string{"noticias", "canal-local"}})
	if err != nil {
		t.Fatal(err)
	}
	pkgs, _ := m.store.Packages()
	p, err := m.store.PutPackage(Package{Name: "Completo", Screens: 3, MaxDevices: 6, Active: true, Bouquets: []int64{b2.ID, pkgs[0].Bouquets[0]}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.store.SetPackageStart(p.ID, "noticias", true); err != nil {
		t.Fatal(err)
	}
	if _, err := m.store.SetPackagePrice(p.ID, 15000); err != nil {
		t.Fatal(err)
	}
	// An Argos package stays out of the file: the other node's Argos sends its own.
	if _, err := m.store.PutPackage(Package{Name: "Plan Argos", Screens: 1, ArgosPlan: "plan-9", Bouquets: []int64{b2.ID}}); err != nil {
		t.Fatal(err)
	}
}

// comparable is a catalog without the moment it was written.
func comparable(t *testing.T, d CatalogDocument) string {
	t.Helper()
	b, err := json.Marshal(struct {
		Categories []Category
		Channels   []CatalogChannel
		Bouquets   []Bouquet
		Packages   []CatalogPackage
		Logos      []CatalogLogo
	}{d.Categories, d.Channels, d.Bouquets, d.Packages, d.Logos})
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func importCatalog(t *testing.T, call func(string, string, []byte) *httptest.ResponseRecorder, query string, file []byte) CatalogReport {
	t.Helper()
	w := call(http.MethodPost, "/api/v1/iptv/catalog/import?"+query, file)
	if w.Code != http.StatusOK {
		t.Fatalf("import %s: %d %s", query, w.Code, w.Body.String())
	}
	var rep CatalogReport
	if err := json.Unmarshal(w.Body.Bytes(), &rep); err != nil {
		t.Fatal(err)
	}
	return rep
}

// TestCatalogRoundTrip exports a node and imports it on a clean one: the lineup ends up the same, ids and stream
// ids included, and the file carries no subscriber nor secret.
func TestCatalogRoundTrip(t *testing.T) {
	a, _ := newModule(t)
	log, err := audit.Open("")
	if err != nil {
		t.Fatal(err)
	}
	a.audit = log
	seedLineup(t, a)
	cfg := a.config()
	cfg.Argos.Token, cfg.Argos.Secret, cfg.Alerts.TelegramToken = "TOKEN-SECRETO-ARGOS", "FIRMA-SECRETA", "123456:BOTSECRETOXYZ"
	if _, err := a.setConfig(cfg); err != nil {
		t.Fatal(err)
	}
	callA := catalogAPI(a)
	w := callA(http.MethodGet, "/api/v1/iptv/catalog/export", nil)
	if w.Code != http.StatusOK || !strings.Contains(w.Header().Get("Content-Disposition"), "nodo-catalogo-") {
		t.Fatalf("export: %d %v", w.Code, w.Header())
	}
	file := w.Body.Bytes()
	for _, secret := range []string{"abonado-1", "clave-segura", "TOKEN-SECRETO", "FIRMA-SECRETA", "123456:BOTSECRETOXYZ", "username", "password", "plan-9", "Plan Argos", "subscriber", "ledger"} {
		if bytes.Contains(file, []byte(secret)) {
			t.Errorf("the catalog carries %q", secret)
		}
	}
	if raw, _ := json.Marshal(log.List(audit.Query{Limit: 10})); !strings.Contains(string(raw), "iptv.catalog.export") {
		t.Errorf("the export is not in the history: %s", raw)
	}
	var doc CatalogDocument
	if err := json.Unmarshal(file, &doc); err != nil {
		t.Fatal(err)
	}
	if len(doc.Categories) != 2 || len(doc.Channels) != 3 || len(doc.Bouquets) != 2 || len(doc.Packages) != 2 || len(doc.Logos) != 2 {
		t.Fatalf("exported: %d categories, %d channels, %d bouquets, %d packages, %d logos",
			len(doc.Categories), len(doc.Channels), len(doc.Bouquets), len(doc.Packages), len(doc.Logos))
	}

	b, _ := newModule(t)
	// The clean node's panel already listed the channels: it gave them stream ids of its own, in another order.
	if _, err := b.store.ChannelMetas([]string{"oculto", "noticias", "canal-local"}); err != nil {
		t.Fatal(err)
	}
	callB := catalogAPI(b)

	dry := importCatalog(t, callB, "dryRun=1&mode=merge&byName=1", file)
	if !dry.DryRun || dry.Categories.Created != 2 || dry.Bouquets.Created != 2 || dry.Packages.Created != 2 || dry.Logos.Created != 2 || dry.Channels.Updated != 3 {
		t.Fatalf("dry run: %+v", dry)
	}
	if cats, _ := b.store.Categories(); len(cats) != 0 {
		t.Fatalf("a dry run wrote: %+v", cats)
	}
	if logos, _ := b.store.Logos(); len(logos) != 0 {
		t.Fatalf("a dry run wrote logos: %+v", logos)
	}

	done := importCatalog(t, callB, "mode=merge&byName=1", file)
	if done.DryRun || len(done.Missing) != 0 || len(done.Warnings) != 0 {
		t.Fatalf("import: %+v", done)
	}
	again, err := b.store.ExportCatalog(b.serviceNames())
	if err != nil {
		t.Fatal(err)
	}
	if got, want := comparable(t, again), comparable(t, doc); got != want {
		t.Fatalf("the clean node is not the same:\n got %s\nwant %s", got, want)
	}
	// The logos are visible on the new node.
	for _, l := range again.Logos {
		req := httptest.NewRequest(http.MethodGet, logoPath(l.Hash), nil)
		req.SetPathValue("hash", l.Hash)
		rec := httptest.NewRecorder()
		b.serveLogo(rec, req)
		if rec.Code != http.StatusOK || !bytes.Equal(rec.Body.Bytes(), l.Data) {
			t.Fatalf("logo %s: %d", l.Name, rec.Code)
		}
	}

	// The same file again changes nothing.
	same := importCatalog(t, callB, "mode=merge", file)
	for name, c := range map[string]CatalogCounts{"categories": same.Categories, "channels": same.Channels, "bouquets": same.Bouquets, "packages": same.Packages, "logos": same.Logos} {
		if c.Created+c.Updated+c.Removed != 0 {
			t.Errorf("second import changed %s: %+v", name, c)
		}
	}
}

// TestCatalogReplace makes a node equal to the file, keeping what its subscribers use.
func TestCatalogReplace(t *testing.T) {
	a, _ := newModule(t)
	seedLineup(t, a)
	doc, err := a.store.ExportCatalog(a.serviceNames())
	if err != nil {
		t.Fatal(err)
	}
	file, _ := json.Marshal(doc)

	b, _ := newModule(t)
	old, _ := b.store.PutCategory(Category{Name: "Vieja"})
	if _, err := b.store.SetChannelMeta(ChannelMeta{ServiceID: "oculto", CategoryID: old.ID, EPGID: "prueba"}); err != nil {
		t.Fatal(err)
	}
	if _, err := b.store.PutBouquet(Bouquet{Name: "Viejo", Channels: []string{"oculto"}}); err != nil {
		t.Fatal(err)
	}
	inUse, _ := b.store.PutBouquet(Bouquet{Name: "En uso", Channels: []string{"canal-local"}})
	pkg, _ := b.store.PutPackage(Package{Name: "Viejo hogar", Screens: 1, Bouquets: []int64{inUse.ID}, Active: true})
	if _, err := b.store.CreateSubscriber(Subscriber{Username: "abonado-b", Password: "clave-segura", PackageID: pkg.ID}, true); err != nil {
		t.Fatal(err)
	}
	if _, err := b.store.PutPackage(Package{Name: "Sin abonados", Screens: 1}); err != nil {
		t.Fatal(err)
	}
	if _, err := b.store.AddLogo("ajeno.png", pngBytes(t, 9)); err != nil {
		t.Fatal(err)
	}
	callB := catalogAPI(b)

	if w := callB(http.MethodPost, "/api/v1/iptv/catalog/import?mode=replace", file); w.Code != http.StatusBadRequest {
		t.Fatalf("replace without confirm: %d", w.Code)
	}
	if w := callB(http.MethodPost, "/api/v1/iptv/catalog/import?mode=replace&dryRun=1", []byte(`{"format":"nodo-config","version":1}`)); w.Code != http.StatusBadRequest {
		t.Fatalf("another kind of file: %d", w.Code)
	}
	rep := importCatalog(t, callB, "mode=replace&confirm=1", file)
	if rep.Categories.Removed != 1 || rep.Bouquets.Removed != 1 || rep.Bouquets.Skipped != 1 || rep.Packages.Removed != 1 || rep.Packages.Skipped != 1 || rep.Logos.Removed != 1 {
		t.Fatalf("replace: %+v", rep)
	}
	if !strings.Contains(strings.Join(rep.Warnings, "\n"), "Viejo hogar") {
		t.Fatalf("the kept package is not reported: %v", rep.Warnings)
	}
	cats, _ := b.store.Categories()
	bqs, _ := b.store.Bouquets()
	logos, _ := b.store.Logos()
	if len(cats) != 2 || len(bqs) != 3 || len(logos) != 2 {
		t.Fatalf("after replace: %d categories, %d bouquets, %d logos", len(cats), len(bqs), len(logos))
	}
	metas, _ := b.store.ChannelMetas([]string{"oculto"})
	if want := doc.Channels; metas["oculto"].CategoryID != 0 || metas["oculto"].EPGID != "" {
		t.Fatalf("oculto kept its old data: %+v (file %+v)", metas["oculto"], want)
	}
	if sub, err := b.store.Subscribers(SubscriberFilter{}); err != nil || len(sub) != 1 || sub[0].PackageID != pkg.ID {
		t.Fatalf("the subscriber lost its package: %v %+v", err, sub)
	}
}

// TestCatalogMissingServices leaves out a channel whose service is not on the node, or pairs it by name.
func TestCatalogMissingServices(t *testing.T) {
	a, _ := newModule(t)
	seedLineup(t, a)
	doc, err := a.store.ExportCatalog(a.serviceNames())
	if err != nil {
		t.Fatal(err)
	}
	// The other node names its services differently.
	services := map[string]string{"canal-local": "Canal Local HD", "noticias-24h": "Noticias 24 HD"}

	b, _ := newModule(t)
	rep, err := b.store.ImportCatalog(doc, services, CatalogOptions{DryRun: true, Packages: true})
	if err != nil {
		t.Fatal(err)
	}
	if rep.Channels.Skipped != 2 || len(rep.Missing) != 2 || len(rep.Matched) != 0 {
		t.Fatalf("without names: %+v", rep)
	}

	rep, err = b.store.ImportCatalog(doc, services, CatalogOptions{ByName: true, Packages: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Matched) != 1 || rep.Matched[0].ServiceID != "noticias" || rep.Matched[0].Service != "noticias-24h" || len(rep.Missing) != 1 || rep.Missing[0].ServiceID != "oculto" {
		t.Fatalf("by name: matched %+v missing %+v", rep.Matched, rep.Missing)
	}
	bqs, _ := b.store.Bouquets()
	var got []string
	for _, bq := range bqs {
		if bq.Name == "Noticias" {
			got = bq.Channels
		}
	}
	if strings.Join(got, ",") != "noticias-24h,canal-local" {
		t.Fatalf("bouquet order: %v", got)
	}
	metas, _ := b.store.ChannelMetas(nil)
	if m := metas["noticias-24h"]; m.StreamID != 7 || m.EPGID != "noticias.gt" || !isGalleryLogo(m.Logo) {
		t.Fatalf("paired channel: %+v", m)
	}
	pkgs, _ := b.store.Packages()
	for _, p := range pkgs {
		if p.Name == "Completo" && (p.StartChannel != "noticias-24h" || !p.StartAlways || p.Price != 15000) {
			t.Fatalf("package: %+v", p)
		}
	}
}

// TestCatalogLogosByHash keeps one copy of a picture: the same bytes twice in the file, or already on the node.
func TestCatalogLogosByHash(t *testing.T) {
	b, _ := newModule(t)
	here, err := b.store.AddLogo("ya estaba.png", pngBytes(t, 5))
	if err != nil {
		t.Fatal(err)
	}
	doc := CatalogDocument{Format: CatalogFormat, Version: CatalogVersion,
		Logos: []CatalogLogo{
			{Name: "uno", Hash: here.Hash, Data: pngBytes(t, 5)},
			{Name: "nuevo", Data: pngBytes(t, 6)},
			{Name: "nuevo otra vez", Data: pngBytes(t, 6)},
			{Name: "roto", Data: []byte("no es una imagen")},
		},
		Channels: []CatalogChannel{{ChannelMeta: ChannelMeta{ServiceID: "noticias", StreamID: 5, Logo: logoPath(here.Hash)}}},
	}
	rep, err := b.store.ImportCatalog(doc, map[string]string{"noticias": "Noticias 24"}, CatalogOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if rep.Logos.Created != 1 || rep.Logos.Unchanged != 2 || rep.Logos.Skipped != 1 {
		t.Fatalf("logos: %+v", rep.Logos)
	}
	logos, _ := b.store.Logos()
	if len(logos) != 2 {
		t.Fatalf("gallery: %+v", logos)
	}
	for _, l := range logos {
		if l.Hash == here.Hash && (l.Name != "ya estaba" || l.Used != 1) {
			t.Fatalf("the logo already here: %+v", l)
		}
	}
}

// TestCatalogStreamIDTaken keeps a node's own stream id on merge when a channel the file does not name has it.
func TestCatalogStreamIDTaken(t *testing.T) {
	b, _ := newModule(t)
	if _, err := b.store.SetChannelMeta(ChannelMeta{ServiceID: "oculto", StreamID: 7}); err != nil {
		t.Fatal(err)
	}
	doc := CatalogDocument{Format: CatalogFormat, Version: CatalogVersion,
		Channels: []CatalogChannel{{ChannelMeta: ChannelMeta{ServiceID: "noticias", StreamID: 7, EPGID: "n"}, Name: "Noticias 24"}}}
	services := map[string]string{"noticias": "Noticias 24", "oculto": "Prueba"}
	rep, err := b.store.ImportCatalog(doc, services, CatalogOptions{})
	if err != nil {
		t.Fatal(err)
	}
	metas, _ := b.store.ChannelMetas(nil)
	if metas["oculto"].StreamID != 7 || metas["noticias"].StreamID == 7 || len(rep.Warnings) != 1 {
		t.Fatalf("merge: %+v %v", metas, rep.Warnings)
	}
	if _, err := b.store.ImportCatalog(doc, services, CatalogOptions{Replace: true}); err != nil {
		t.Fatal(err)
	}
	metas, _ = b.store.ChannelMetas(nil)
	if metas["noticias"].StreamID != 7 || metas["oculto"].StreamID == 7 || metas["oculto"].StreamID == 0 {
		t.Fatalf("replace: %+v", metas)
	}
}
