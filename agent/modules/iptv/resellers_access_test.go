package iptv

import (
	"fmt"
	"testing"
)

func TestResellerChangesTheUserAndPasswordOfItsLine(t *testing.T) {
	m, _ := newModule(t)
	pkg, err := m.store.PutPackage(Package{Name: "Básico", Screens: 1, Active: true})
	if err != nil {
		t.Fatal(err)
	}
	api := resellerAPI(t, m)
	for _, who := range []string{"pedro", "ana"} {
		api("sara", "PUT", "/api/v1/iptv/resellers/"+who, map[string]any{"packages": []map[string]any{{"id": pkg.ID, "credits": 1}}}, nil)
		api("sara", "POST", "/api/v1/iptv/resellers/"+who+"/credits", map[string]any{"credits": 5}, nil)
	}
	var line, other myLine
	sell := func(who, user string, out *myLine) {
		t.Helper()
		if code := api(who, "POST", "/api/v1/iptv/reseller/lines", map[string]any{"username": user, "password": "clave-segura", "packageId": pkg.ID, "months": 1}, out); code != 201 {
			t.Fatalf("sell %s: %d", user, code)
		}
	}
	sell("pedro", "cliente-01", &line)
	sell("ana", "cliente-02", &other)
	path := fmt.Sprintf("/api/v1/iptv/reseller/lines/%d/password", line.ID)
	change := func(who string, want int, body map[string]any) {
		t.Helper()
		if code := api(who, "POST", path, body, nil); code != want {
			t.Fatalf("%s %v: %d, not %d", who, body, code, want)
		}
	}
	enters := func(user, pw string, want bool) {
		t.Helper()
		if v, err := m.store.Login(user, pw); (err == nil && v.ID == line.ID) != want {
			t.Fatalf("%s with %s: %v, want %v", user, pw, err, want)
		}
	}
	enters("cliente-01", "clave-segura", true)

	// Only the user: the password stays, and what was remembered of the old user does not open any more.
	change("pedro", 204, map[string]any{"username": " Familia.Lopez "})
	enters("familia.lopez", "clave-segura", true)
	enters("cliente-01", "clave-segura", false)
	// Only the password, as panels from before send it.
	change("pedro", 204, map[string]any{"password": "otra-clave-1"})
	enters("familia.lopez", "otra-clave-1", true)
	enters("familia.lopez", "clave-segura", false)
	// Both, and the same user again.
	change("pedro", 204, map[string]any{"username": "lopez.sala", "password": "otra-clave-2"})
	enters("lopez.sala", "otra-clave-2", true)
	change("pedro", 204, map[string]any{"username": "lopez.sala", "password": ""})

	// What is refused changes nothing, not even the half that was right.
	change("pedro", 409, map[string]any{"username": "cliente-02"})
	change("pedro", 409, map[string]any{"username": "CLIENTE-02", "password": "otra-clave-3"})
	change("pedro", 400, map[string]any{"username": "a b"})
	change("pedro", 400, map[string]any{"username": "abc", "password": "otra-clave-3"})
	change("pedro", 400, map[string]any{"username": "lopez.cuarto", "password": "corta"})
	change("pedro", 400, map[string]any{})
	change("ana", 404, map[string]any{"username": "de-ana-01"})
	enters("lopez.sala", "otra-clave-2", true)
	if v, err := m.store.Login("cliente-02", "clave-segura"); err != nil || v.ID != other.ID {
		t.Fatal("the line of the other reseller changed", err)
	}

	// A user that another panel gave, out of format, does not get in the way of a new password.
	if _, err := m.store.db.Exec(`UPDATE subscribers SET username = 'x@y' WHERE id = ?`, line.ID); err != nil {
		t.Fatal(err)
	}
	change("pedro", 204, map[string]any{"username": "x@y", "password": "otra-clave-4"})
	enters("x@y", "otra-clave-4", true)

	// Neither a paused reseller nor one whose line is billed by Argos.
	if _, err := m.store.db.Exec(`UPDATE subscribers SET argos_service = 's-1' WHERE id = ?`, line.ID); err != nil {
		t.Fatal(err)
	}
	change("pedro", 409, map[string]any{"username": "lopez.sala"})
	if _, err := m.store.db.Exec(`UPDATE subscribers SET argos_service = NULL WHERE id = ?`, line.ID); err != nil {
		t.Fatal(err)
	}
	api("sara", "PUT", "/api/v1/iptv/resellers/pedro", map[string]any{"disabled": true, "packages": []map[string]any{{"id": pkg.ID, "credits": 1}}}, nil)
	change("pedro", 409, map[string]any{"username": "lopez.sala"})
}
