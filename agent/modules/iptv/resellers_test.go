package iptv

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"nodo/agent/internal/module"
)

// resellerAPI calls the module's routes as an account: operator routes and reseller routes both pass the guard here
// (the core's guard is tested in internal/api); the actor is who the module sees.
func resellerAPI(t *testing.T, m *Module) func(actor, method, path string, body any, out any) int {
	mux := http.NewServeMux()
	pass := func(h http.HandlerFunc) http.HandlerFunc { return h }
	m.Routes(module.Router{Mux: mux, Auth: pass, Operator: pass, Admin: pass, Support: pass, Reseller: pass})
	return func(actor, method, path string, body any, out any) int {
		t.Helper()
		var buf bytes.Buffer
		if body != nil {
			_ = json.NewEncoder(&buf).Encode(body)
		}
		req := httptest.NewRequest(method, path, &buf)
		req = req.WithContext(module.WithActor(req.Context(), actor))
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, req)
		if out != nil && w.Code < 300 {
			if err := json.Unmarshal(w.Body.Bytes(), out); err != nil {
				t.Fatalf("%s %s: %v %s", method, path, err, w.Body.String())
			}
		}
		return w.Code
	}
}

func TestResellerSellsExtendsAndSeesOnlyItsLines(t *testing.T) {
	m, _ := newModule(t)
	now := time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)
	m.store.now = func() time.Time { return now }
	basic, err := m.store.PutPackage(Package{Name: "Básico", Screens: 1, Active: true})
	if err != nil {
		t.Fatal(err)
	}
	full, _ := m.store.PutPackage(Package{Name: "Completo", Screens: 2, Active: true})
	api := resellerAPI(t, m)

	// The operator makes the reseller: Básico at 3 credits a month, at most 2 lines, and 10 credits.
	var r Reseller
	if code := api("sara", "PUT", "/api/v1/iptv/resellers/Pedro", map[string]any{"name": "Pedro", "maxLines": 2,
		"packages": []map[string]any{{"id": basic.ID, "credits": 3}}}, &r); code != 200 || r.Username != "pedro" {
		t.Fatalf("put reseller: %d %+v", code, r)
	}
	if code := api("sara", "POST", "/api/v1/iptv/resellers/pedro/credits", map[string]any{"credits": 10, "note": "pago efectivo"}, &r); code != 200 || r.Credits != 10 {
		t.Fatalf("top up: %d %+v", code, r)
	}
	api("sara", "PUT", "/api/v1/iptv/resellers/ana", map[string]any{"packages": []map[string]any{{"id": basic.ID, "credits": 1}}}, nil)
	api("sara", "POST", "/api/v1/iptv/resellers/ana/credits", map[string]any{"credits": 5}, nil)

	// Pedro sells two months of Básico: 6 credits.
	var line myLine
	sale := map[string]any{"username": "cliente-01", "password": "clave-segura", "name": "Cliente Uno", "packageId": basic.ID, "months": 2}
	if code := api("pedro", "POST", "/api/v1/iptv/reseller/lines", sale, &line); code != 201 {
		t.Fatalf("sell: %d", code)
	}
	if want := now.AddDate(0, 2, 0).Unix(); line.ExpiresAt != want || line.State != StateActive {
		t.Fatalf("sold line: %+v", line)
	}
	sub, _ := m.store.Subscriber(line.ID)
	if sub.Owner != "pedro" || !m.store.CanWatch(sub) {
		t.Fatalf("owner %q, can watch %v", sub.Owner, m.store.CanWatch(sub))
	}
	// A package it may not sell, too many months and too few credits are refused and cost nothing.
	if code := api("pedro", "POST", "/api/v1/iptv/reseller/lines", map[string]any{"username": "cliente-02", "password": "clave-segura", "packageId": full.ID, "months": 1}, nil); code != 400 {
		t.Fatalf("package not for sale: %d", code)
	}
	if code := api("pedro", "POST", "/api/v1/iptv/reseller/lines", map[string]any{"username": "cliente-02", "password": "clave-segura", "packageId": basic.ID, "months": 13}, nil); code != 400 {
		t.Fatalf("13 months: %d", code)
	}
	if code := api("pedro", "POST", "/api/v1/iptv/reseller/lines", map[string]any{"username": "cliente-02", "password": "clave-segura", "packageId": basic.ID, "months": 2}, nil); code != 409 {
		t.Fatalf("6 credits with 4 left: %d", code)
	}
	if _, err := m.store.Subscriber(line.ID + 1); err == nil {
		t.Fatal("a refused sale created a line")
	}
	// One more month of the same line: 3 credits, counted from the current expiry.
	if code := api("pedro", "POST", "/api/v1/iptv/reseller/lines/"+itoa(int(line.ID))+"/extend", map[string]any{"months": 1}, &line); code != 200 {
		t.Fatalf("extend: %d", code)
	}
	if want := now.AddDate(0, 3, 0).Unix(); line.ExpiresAt != want {
		t.Fatalf("extended to %d, want %d", line.ExpiresAt, want)
	}
	var me struct {
		Credits  int64 `json:"credits"`
		Lines    int   `json:"lines"`
		Packages []struct {
			Name string `json:"name"`
		} `json:"packages"`
	}
	if api("pedro", "GET", "/api/v1/iptv/reseller", nil, &me); me.Credits != 1 || me.Lines != 1 || len(me.Packages) != 1 || me.Packages[0].Name != "Básico" {
		t.Fatalf("me: %+v", me)
	}
	var moves []ResellerMove
	if api("pedro", "GET", "/api/v1/iptv/reseller/moves", nil, &moves); len(moves) != 3 || moves[0].Reason != MoveExtend || moves[0].Balance != 1 || moves[2].Delta != 10 {
		t.Fatalf("moves: %+v", moves)
	}

	// Ana sees none of Pedro's lines and cannot touch them.
	var lines []myLine
	if api("ana", "GET", "/api/v1/iptv/reseller/lines", nil, &lines); len(lines) != 0 {
		t.Fatalf("ana sees %+v", lines)
	}
	id := itoa(int(line.ID))
	for _, c := range []struct{ method, path string }{
		{"PUT", "/api/v1/iptv/reseller/lines/" + id}, {"POST", "/api/v1/iptv/reseller/lines/" + id + "/extend"},
		{"POST", "/api/v1/iptv/reseller/lines/" + id + "/password"}, {"DELETE", "/api/v1/iptv/reseller/lines/" + id},
		{"GET", "/api/v1/iptv/reseller/lines/" + id + "/lists"},
	} {
		if code := api("ana", c.method, c.path, map[string]any{"months": 1, "state": "corte", "password": "otra-clave-1"}, nil); code != 404 {
			t.Fatalf("ana %s %s: %d", c.method, c.path, code)
		}
	}
	// The operator's own lines are nobody's to touch either.
	own, _ := m.store.CreateSubscriber(Subscriber{Username: "propio-01", Password: "clave-segura"}, true)
	if code := api("pedro", "DELETE", "/api/v1/iptv/reseller/lines/"+itoa(int(own.ID)), nil, nil); code != 404 {
		t.Fatalf("an operator's line: %d", code)
	}

	// Pedro pauses its line: it stops watching; the operator sees the owner in the list.
	if code := api("pedro", "PUT", "/api/v1/iptv/reseller/lines/"+id, map[string]any{"name": "Cliente Uno", "state": "corte"}, &line); code != 200 || line.State != StateCut {
		t.Fatalf("pause: %d %+v", code, line)
	}
	if code := api("pedro", "PUT", "/api/v1/iptv/reseller/lines/"+id, map[string]any{"state": "baja"}, nil); code != 400 {
		t.Fatalf("a reseller cannot set baja: %d", code)
	}
	var subs []Subscriber
	if api("sara", "GET", "/api/v1/iptv/subscribers", nil, &subs); len(subs) != 2 || subs[1].Owner != "pedro" {
		t.Fatalf("operator list: %+v", subs)
	}

	// The cap of 2 lines holds: one more sells (with credits), a third does not.
	api("sara", "POST", "/api/v1/iptv/resellers/pedro/credits", map[string]any{"credits": 20}, nil)
	if code := api("pedro", "POST", "/api/v1/iptv/reseller/lines", map[string]any{"username": "cliente-02", "password": "clave-segura", "packageId": basic.ID, "months": 1}, nil); code != 201 {
		t.Fatalf("second line: %d", code)
	}
	if code := api("pedro", "POST", "/api/v1/iptv/reseller/lines", map[string]any{"username": "cliente-03", "password": "clave-segura", "packageId": basic.ID, "months": 1}, nil); code != 409 {
		t.Fatalf("over the cap: %d", code)
	}

	// Removing the reseller leaves its lines to the operator.
	if code := api("sara", "DELETE", "/api/v1/iptv/resellers/pedro", nil, nil); code != 204 {
		t.Fatalf("delete reseller: %d", code)
	}
	if sub, _ = m.store.Subscriber(line.ID); sub.Owner != "" {
		t.Fatalf("owner after removing the reseller: %q", sub.Owner)
	}
	if code := api("pedro", "GET", "/api/v1/iptv/reseller", nil, nil); code != 404 {
		t.Fatalf("a removed reseller: %d", code)
	}
}

func TestOperatorCannotGiveAResellerAnUnknownPackage(t *testing.T) {
	m, _ := newModule(t)
	if _, err := m.store.PutReseller(Reseller{Username: "pedro", Packages: []ResellerPackage{{ID: 99, Credits: 1}}}); err == nil {
		t.Fatal("unknown package accepted")
	}
	if _, err := m.store.TopUp("nadie", 5, "", "sara"); err == nil {
		t.Fatal("credits for nobody")
	}
}

// A dump whose panel users are in "users" and lines in "lines": an administrator (group 1) and two resellers.
const resellerDump = "CREATE TABLE `member_groups` (\n  `group_id` int,\n  `group_name` text,\n  `is_admin` int,\n  `is_reseller` int\n);\n" +
	"INSERT INTO `member_groups` VALUES (1,'Administrators',1,0),(2,'Resellers',0,1);\n" +
	"CREATE TABLE `users` (\n  `id` int,\n  `username` varchar(50),\n  `password` varchar(255),\n  `member_group_id` int,\n  `credits` float,\n  `owner_id` int\n);\n" +
	"INSERT INTO `users` VALUES (1,'admin','x',1,0,0),(5,'Pedro','x',2,120.4,1),(6,'sinlineas','x',2,50,1);\n" +
	"CREATE TABLE `lines` (\n  `id` int,\n  `member_id` int,\n  `username` varchar(255),\n  `password` varchar(255),\n  `exp_date` int,\n  `enabled` int,\n  `bouquet` text,\n  `max_connections` int\n);\n" +
	"INSERT INTO `lines` VALUES (1,5,'de-pedro','clave1',1999999999,1,'[]',1),(2,5,'otra-de-pedro','clave2',1999999999,1,'[]',1),(3,1,'del-admin','clave3',1999999999,1,'[]',1);\n"

func TestImportKeepsTheResellersAndTheirLines(t *testing.T) {
	m, _ := newModule(t)
	dry, err := m.Import(ImportRequest{Data: resellerDump, DryRun: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(dry.Resellers) != 1 || dry.Resellers[0] != (ImportReseller{Username: "pedro", Credits: 120, Lines: 2}) {
		t.Fatalf("dry run resellers: %+v", dry.Resellers)
	}
	if rs, _ := m.store.Resellers(); len(rs) != 0 {
		t.Fatal("dry run wrote resellers")
	}
	if _, err := m.Import(ImportRequest{Data: resellerDump}); err != nil {
		t.Fatal(err)
	}
	r, err := m.store.Reseller("pedro")
	if err != nil || r.Credits != 120 || r.Lines != 2 {
		t.Fatalf("reseller: %v %+v", err, r)
	}
	if s, _ := m.store.Login("de-pedro", "clave1"); s.Owner != "pedro" {
		t.Fatalf("pedro's line owner: %q", s.Owner)
	}
	if s, _ := m.store.Login("del-admin", "clave3"); s.Owner != "" {
		t.Fatalf("the administrator's line: owner %q", s.Owner)
	}
	// Run again (the lines exist, so they are skipped): the reseller keeps its credits, not twice.
	again, _ := m.Import(ImportRequest{Data: resellerDump, DryRun: true})
	if !again.Resellers[0].Exists {
		t.Fatalf("second run: %+v", again.Resellers)
	}
	_, _ = m.Import(ImportRequest{Data: resellerDump})
	if r, _ = m.store.Reseller("pedro"); r.Credits != 120 {
		t.Fatalf("credits after a second import: %d", r.Credits)
	}
}

// The reseller's line view offers the same addresses as the operator's and builds the links with the one asked for
// (?origin=N): a domain and an IP migrated from another panel, both in use by its clients.
func TestResellerListsTakeTheChosenAddress(t *testing.T) {
	m, _ := newModule(t)
	basic, err := m.store.PutPackage(Package{Name: "Básico", Screens: 1, Active: true})
	if err != nil {
		t.Fatal(err)
	}
	urls, _ := cleanPublicURLs([]string{"http://tv.example", "http://203.0.113.5"})
	m.mu.Lock()
	m.cfg.Listen, m.cfg.PublicURLs = ":80", urls
	m.mu.Unlock()
	api := resellerAPI(t, m)
	api("sara", "PUT", "/api/v1/iptv/resellers/pedro", map[string]any{"packages": []map[string]any{{"id": basic.ID, "credits": 1}}}, nil)
	api("sara", "POST", "/api/v1/iptv/resellers/pedro/credits", map[string]any{"credits": 1}, nil)
	var line myLine
	if code := api("pedro", "POST", "/api/v1/iptv/reseller/lines", map[string]any{"username": "cliente-01", "password": "clave-segura", "packageId": basic.ID, "months": 1}, &line); code != 201 {
		t.Fatalf("sell: %d", code)
	}
	path := "/api/v1/iptv/reseller/lines/" + itoa(int(line.ID)) + "/lists"
	var l ListLinks
	if code := api("pedro", "GET", path, nil, &l); code != 200 || l.Server != "http://tv.example" || len(l.Origins) < 2 || l.Origins[1] != "http://203.0.113.5" {
		t.Fatalf("default: %d %+v", code, l)
	}
	if code := api("pedro", "GET", path+"?origin=1", nil, &l); code != 200 || l.Server != "http://203.0.113.5" ||
		!strings.HasPrefix(l.M3UPlus, "http://203.0.113.5/get.php?username=cliente-01&") {
		t.Fatalf("origin=1: %d %+v", code, l)
	}
}
