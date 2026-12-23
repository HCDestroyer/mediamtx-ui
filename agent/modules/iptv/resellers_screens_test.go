package iptv

import (
	"testing"
)

func TestResellerActivatesAndRemovesScreens(t *testing.T) {
	m, _ := newModule(t)
	pkg, err := m.store.PutPackage(Package{Name: "Uno", Screens: 1, MaxDevices: 1, Active: true})
	if err != nil {
		t.Fatal(err)
	}
	api := resellerAPI(t, m)
	for _, who := range []string{"pedro", "ana"} {
		api("sara", "PUT", "/api/v1/iptv/resellers/"+who, map[string]any{"packages": []map[string]any{{"id": pkg.ID, "credits": 1}}}, nil)
		api("sara", "POST", "/api/v1/iptv/resellers/"+who+"/credits", map[string]any{"credits": 5}, nil)
	}
	var line myLine
	if code := api("pedro", "POST", "/api/v1/iptv/reseller/lines", map[string]any{"username": "cliente-01", "password": "clave-segura", "packageId": pkg.ID, "months": 1}, &line); code != 201 {
		t.Fatalf("sell: %d", code)
	}
	tv, _, err := m.store.Register(Registration{InstallID: "tv-sala-0001", Kind: "android_tv"}, "10.0.0.5")
	if err != nil {
		t.Fatal(err)
	}
	other, _, _ := m.store.Register(Registration{InstallID: "tv-cuarto-0002", Kind: "webos"}, "10.0.0.6")
	path := "/api/v1/iptv/reseller/lines/" + itoa(int(line.ID)) + "/screens"

	// A wrong code finds nothing; another reseller cannot use Pedro's line.
	if code := api("pedro", "POST", path, map[string]any{"code": "ZZZZZZ"}, nil); code != 404 {
		t.Fatalf("wrong code: %d", code)
	}
	if code := api("ana", "POST", path, map[string]any{"code": tv.Code}, nil); code != 404 {
		t.Fatalf("someone else's line: %d", code)
	}
	// The code the TV shows enables it for the line, with the name the reseller gave it.
	var s myScreen
	if code := api("pedro", "POST", path, map[string]any{"code": tv.Code, "label": "Sala"}, &s); code != 200 || s.State != DevEnabled || s.Label != "Sala" {
		t.Fatalf("activate: %d %+v", code, s)
	}
	if d, _ := m.store.Device(tv.ID); d.SubscriberID != line.ID || d.State != DevEnabled {
		t.Fatalf("device after activate: %+v", d)
	}
	// The line has one screen: a second one is refused until one is removed.
	if code := api("pedro", "POST", path, map[string]any{"code": other.Code}, nil); code != 409 {
		t.Fatalf("over the limit: %d", code)
	}
	var list myScreens
	if code := api("pedro", "GET", path, nil, &list); code != 200 || len(list.Screens) != 1 || list.Max != 1 || list.Screens[0].ID != tv.ID {
		t.Fatalf("list: %d %+v", code, list)
	}
	if code := api("ana", "DELETE", path+"/"+itoa(int(tv.ID)), nil, nil); code != 404 {
		t.Fatalf("ana removes pedro's screen: %d", code)
	}
	if code := api("pedro", "DELETE", path+"/"+itoa(int(other.ID)), nil, nil); code != 404 {
		t.Fatalf("remove a screen of no line: %d", code)
	}
	if code := api("pedro", "DELETE", path+"/"+itoa(int(tv.ID)), nil, nil); code != 204 {
		t.Fatalf("remove: %d", code)
	}
	if code := api("pedro", "POST", path, map[string]any{"code": other.Code, "label": "Cuarto"}, &s); code != 200 {
		t.Fatalf("activate after removing: %d", code)
	}
}
