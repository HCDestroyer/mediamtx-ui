package iptv

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

func TestReconcileFromNodo(t *testing.T) {
	m, _ := newModule(t)
	m.haltOutbox()
	sub := seed(t, m, 2)
	sub.ArgosService, sub.Version = "srv-1", 3
	sub, err := m.store.UpdateSubscriber(sub)
	if err != nil {
		t.Fatal(err)
	}
	other, _ := m.store.CreateSubscriber(Subscriber{Username: "ligado-2", Password: "clave-segura-2", ArgosService: "srv-2", Version: 1}, true)
	if _, err := m.store.PutPackage(Package{Name: "Plus", Screens: 3, ArgosPlan: "p-plus", Active: true}); err != nil {
		t.Fatal(err)
	}

	var mu sync.Mutex
	var queries []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Webhook-Signature") != Sign("secreto-salida", r.Header.Get("X-Webhook-Timestamp"), nil) || r.URL.Path != "/iptv/abonados" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		mu.Lock()
		queries = append(queries, r.URL.RawQuery)
		mu.Unlock()
		q := r.URL.Query()
		switch {
		case q.Get("actualizado_desde") != "":
			_ = json.NewEncoder(w).Encode(map[string]any{"items": []any{}})
		case q.Get("cursor") == "":
			_ = json.NewEncoder(w).Encode(map[string]any{"next_cursor": "c2", "items": []map[string]any{
				// Newer: cut, new plan.
				{"servicio_id": "srv-1", "nombre": "Ana", "plan_id": "p-plus", "estado": "corte", "aviso_mora": true, "version": 9},
				// Argos lists a service Nodo does not have (it must come with credentials).
				{"servicio_id": "srv-9", "plan_id": "p-plus", "estado": "activo", "version": 1},
			}})
		default:
			_ = json.NewEncoder(w).Encode(map[string]any{"items": []map[string]any{
				// Plan not in Nodo.
				{"servicio_id": "srv-2", "plan_id": "p-nada", "estado": "activo", "version": 5},
			}})
		}
	}))
	t.Cleanup(srv.Close)
	c := m.config()
	c.Argos.URL, c.Argos.OutToken, c.Argos.OutSecret, c.Argos.CompanyID = srv.URL, "tok-salida", "secreto-salida", "emp-1"
	if _, err := m.setConfig(c); err != nil {
		t.Fatal(err)
	}

	// The first sweep reads everything, in pages.
	r := m.Reconcile(context.Background(), false)
	if r.Error != "" || !r.Full || r.Read != 3 || r.Applied != 1 || strings.Join(r.Unknown, ",") != "srv-9" || len(r.Problems) != 1 || len(r.Missing) != 0 {
		t.Fatalf("%+v", r)
	}
	v, _ := m.store.Subscriber(sub.ID)
	plus, _ := m.store.PackageByArgosPlan("p-plus")
	if v.State != StateCut || !v.Overdue || v.PackageID != plus.ID || v.Version != 9 || v.Name != "Ana" {
		t.Fatalf("%+v", v)
	}
	if o, _ := m.store.Subscriber(other.ID); o.Version != 1 || o.State != StateActive {
		t.Fatal("a service with an unknown plan changed")
	}
	// Then only what changed since; the panel reads the outcome.
	if r = m.Reconcile(context.Background(), false); r.Full || r.Error != "" {
		t.Fatalf("%+v", r)
	}
	mu.Lock()
	last := queries[len(queries)-1]
	mu.Unlock()
	if !strings.Contains(last, "actualizado_desde=") || !strings.Contains(last, "empresa=emp-1") {
		t.Fatalf("%s", last)
	}
	if _, _, saved, _ := m.store.syncState(); saved.Started != r.Started {
		t.Fatal("the outcome was not kept")
	}
}

func TestReconcileKeepsStateWhenArgosIsDown(t *testing.T) {
	m, _ := newModule(t)
	m.haltOutbox()
	sub := seed(t, m, 2)
	sub.ArgosService = "srv-1"
	sub, _ = m.store.UpdateSubscriber(sub)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusBadGateway) }))
	t.Cleanup(srv.Close)
	c := m.config()
	c.Argos.URL, c.Argos.OutToken, c.Argos.OutSecret = srv.URL, "tok-salida", "secreto-salida"
	if _, err := m.setConfig(c); err != nil {
		t.Fatal(err)
	}
	r := m.Reconcile(context.Background(), true)
	if r.Error == "" || len(r.Missing) != 0 {
		t.Fatalf("%+v", r)
	}
	if v, _ := m.store.Subscriber(sub.ID); v.State != StateActive {
		t.Fatal("Argos being down changed a subscriber")
	}
	if since, lastFull, _, _ := m.store.syncState(); since != "" || lastFull != 0 {
		t.Fatal("a failed sweep moved the watermark")
	}
}

func TestReconcileFindsMissing(t *testing.T) {
	m, _ := newModule(t)
	m.haltOutbox()
	sub := seed(t, m, 2)
	sub.ArgosService = "srv-1"
	sub, _ = m.store.UpdateSubscriber(sub)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"items": []}`))
	}))
	t.Cleanup(srv.Close)
	c := m.config()
	c.Argos.URL, c.Argos.OutToken, c.Argos.OutSecret = srv.URL, "tok-salida", "secreto-salida"
	if _, err := m.setConfig(c); err != nil {
		t.Fatal(err)
	}
	r := m.Reconcile(context.Background(), true)
	if strings.Join(r.Missing, ",") != "srv-1 (abonado-1)" {
		t.Fatalf("%+v", r)
	}
	if v, _ := m.store.Subscriber(sub.ID); !m.store.CanWatch(v) {
		t.Fatal("a missing subscriber must keep working")
	}
}
