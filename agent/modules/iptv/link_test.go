package iptv

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// argosWithLink is a fake Argos that answers POST /iptv/vincular with a service and records the notices.
func argosWithLink(t *testing.T, m *Module, answer func(req linkRequest) (int, any)) *[]string {
	t.Helper()
	var mu sync.Mutex
	var paths []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if r.Header.Get("X-Webhook-Signature") != Sign("secreto-salida", r.Header.Get("X-Webhook-Timestamp"), body) {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		mu.Lock()
		paths = append(paths, r.URL.Path)
		mu.Unlock()
		if r.URL.Path != "/iptv/vincular" {
			w.WriteHeader(http.StatusOK)
			return
		}
		var req linkRequest
		_ = json.Unmarshal(body, &req)
		status, v := answer(req)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(v)
	}))
	t.Cleanup(srv.Close)
	c := m.config()
	c.Argos.URL, c.Argos.OutToken, c.Argos.OutSecret, c.Argos.CompanyID = srv.URL, "tok-salida", "secreto-salida", "emp-1"
	if _, err := m.setConfig(c); err != nil {
		t.Fatal(err)
	}
	return &paths
}

func TestLinkASubscriberOfNodo(t *testing.T) {
	m, _ := newModule(t)
	m.haltOutbox()
	sub := seed(t, m, 3) // a line of Nodo with its own package
	if _, err := m.store.PutPackage(Package{Name: "Hogar Argos", Screens: 3, ArgosPlan: "p-hogar", Active: true}); err != nil {
		t.Fatal(err)
	}
	box, _, _ := m.store.Register(Registration{MAC: "AA:BB:CC:80:00:01"}, "10.0.0.5")
	if _, err := m.store.Configure(box.ID, DeviceConfig{SubscriberID: sub.ID}); err != nil {
		t.Fatal(err)
	}
	if _, err := m.store.Seen(sub.ID, "10.0.0.5"); err != nil {
		t.Fatal(err)
	}
	var got linkRequest
	paths := argosWithLink(t, m, func(req linkRequest) (int, any) {
		got = req
		return http.StatusOK, map[string]any{"servicio_id": req.ServicioID, "cliente_id": "cli-8", "empresa_id": "emp-1", "nombre": "Ana Ruiz",
			"contacto": "555", "zona": "Norte", "plan_id": "p-hogar", "estado": "activo", "aviso_mora": true, "version": 7}
	})

	if _, err := m.Link(context.Background(), sub.ID, ""); !errors.Is(err, ErrInvalid) {
		t.Fatal("a service id is needed")
	}
	v, err := m.Link(context.Background(), sub.ID, "srv-55")
	if err != nil {
		t.Fatal(err)
	}
	if got.ServicioID != "srv-55" || got.Usuario != sub.Username || got.AbonadoID != sub.ID {
		t.Fatalf("Argos was asked %+v", got)
	}
	pkg, _ := m.store.PackageByArgosPlan("p-hogar")
	if !v.Linked() || v.ArgosClient != "cli-8" || v.Name != "Ana Ruiz" || v.PackageID != pkg.ID || !v.Overdue || v.Version != 7 || v.Username != sub.Username {
		t.Fatalf("%+v", v)
	}
	// The password did not change: the line keeps logging in.
	if _, err := m.store.Login(sub.Username, "clave-segura"); err != nil {
		t.Fatalf("the line stopped logging in: %v", err)
	}
	// Argos gets the device already working and the first login.
	m.sendDue(context.Background())
	want := []string{"/iptv/vincular", "/iptv/abonados/srv-55/equipos", "/iptv/abonados/srv-55/primer-ingreso"}
	if strings.Join(*paths, " ") != strings.Join(want, " ") {
		t.Fatalf("%v", *paths)
	}
	// A second link of the same subscriber or service is refused before asking Argos.
	if _, err := m.Link(context.Background(), sub.ID, "srv-56"); !errors.Is(err, ErrInUse) {
		t.Fatalf("%v", err)
	}
	other, _ := m.store.CreateSubscriber(Subscriber{Username: "otra-linea", Password: "clave-segura-2"}, true)
	if _, err := m.Link(context.Background(), other.ID, "srv-55"); !errors.Is(err, ErrInUse) {
		t.Fatalf("%v", err)
	}
}

func TestLinkRefusals(t *testing.T) {
	m, _ := newModule(t)
	m.haltOutbox()
	sub := seed(t, m, 3)
	var status int
	plan := "p-sin-sync"
	argosWithLink(t, m, func(req linkRequest) (int, any) {
		if status != http.StatusOK {
			return status, map[string]string{"code": "servicio_no_existe", "detail": "no hay servicio"}
		}
		return http.StatusOK, map[string]any{"servicio_id": req.ServicioID, "plan_id": plan, "estado": "activo", "version": 1}
	})
	status = http.StatusNotFound
	if _, err := m.Link(context.Background(), sub.ID, "srv-1"); !errors.Is(err, ErrArgos) || !strings.Contains(err.Error(), "servicio_no_existe") {
		t.Fatalf("%v", err)
	}
	status = http.StatusOK
	if _, err := m.Link(context.Background(), sub.ID, "srv-1"); !errors.Is(err, ErrInvalid) || !strings.Contains(err.Error(), "not synchronized") {
		t.Fatalf("%v", err)
	}
	if v, _ := m.store.Subscriber(sub.ID); v.Linked() {
		t.Fatal("a refused link changed the subscriber")
	}
	site, _ := m.store.CreateSubscriber(Subscriber{Username: "hotel-sol", Password: "clave-segura-3", Kind: KindSite}, true)
	if _, err := m.Link(context.Background(), site.ID, "srv-2"); !errors.Is(err, ErrInvalid) {
		t.Fatal("a hotel stays out of Argos")
	}
}
