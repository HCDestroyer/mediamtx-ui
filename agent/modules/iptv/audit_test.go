package iptv

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"nodo/agent/internal/audit"
)

// TestArgosChangesAreAudited checks Argos's changes reach the agent's history, and never a password.
func TestArgosChangesAreAudited(t *testing.T) {
	m, _ := newModule(t)
	log, err := audit.Open("")
	if err != nil {
		t.Fatal(err)
	}
	m.audit = log
	a := newArgos(t, m)
	b, _ := m.store.PutBouquet(Bouquet{Name: "Básico", Channels: []string{"canal-local"}})
	plan := map[string]any{"plan_id": "p-1", "nombre": "Hogar", "pantallas": 1, "grupos": []int64{b.ID}, "activo": true, "version": 1}
	if w := a.call(http.MethodPut, "/integracion/paquetes/p-1", plan, "k1"); w.Code != http.StatusOK {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
	sub := map[string]any{"servicio_id": "77", "plan_id": "p-1", "estado": "activo", "version": 1,
		"credenciales": map[string]string{"usuario": "abonado-77", "contrasena": "Secreta-777"}}
	if w := a.call(http.MethodPut, "/integracion/abonados/77", sub, "k2"); w.Code != http.StatusCreated {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
	if w := a.call(http.MethodPost, "/integracion/abonados/77/credenciales", map[string]any{"usuario": "abonado-77", "contrasena": "Otra-Secreta-8", "version": 2}, "k3"); w.Code != http.StatusOK {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
	if w := a.call(http.MethodPost, "/integracion/abonados/77/estado", map[string]any{"estado": "corte", "version": 3}, "k4"); w.Code != http.StatusOK {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
	entries := log.List(audit.Query{Limit: 50})
	raw, _ := json.Marshal(entries)
	all := string(raw)
	for _, want := range []string{"iptv.argos.package", "iptv.argos.subscriber.create", "iptv.argos.subscriber.credentials", "iptv.argos.subscriber.state", `"actor":"argos"`, "***"} {
		if !strings.Contains(all, want) {
			t.Errorf("history lacks %s: %s", want, all)
		}
	}
	if strings.Contains(all, "Secreta") {
		t.Fatal("a password reached the history")
	}
}
