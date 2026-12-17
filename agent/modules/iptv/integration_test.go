package iptv

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"
)

type argosClient struct {
	t      *testing.T
	h      http.Handler
	token  string
	secret string
	n      int
}

func newArgos(t *testing.T, m *Module) *argosClient {
	t.Helper()
	c := m.config()
	c.Argos.Token, c.Argos.Secret, c.Argos.Enabled = "tok-argos", "secreto-de-firma", true
	c.Argos.AllowIPs = []string{"192.0.2.0/24"}
	if _, err := m.setConfig(c); err != nil {
		t.Fatal(err)
	}
	return &argosClient{t: t, h: m.Handler(), token: "tok-argos", secret: "secreto-de-firma"}
}

// call signs and sends a request the way Argos does (contract §3).
func (a *argosClient) call(method, path string, body any, key string) *httptest.ResponseRecorder {
	a.t.Helper()
	var data []byte
	if body != nil {
		data, _ = json.Marshal(body)
	}
	a.n++
	ts := strconv.FormatInt(time.Now().Unix(), 10)
	r := httptest.NewRequest(method, path, bytes.NewReader(data))
	r.RemoteAddr = "192.0.2.10:5000"
	r.Header.Set("Authorization", "Bearer "+a.token)
	r.Header.Set("X-Webhook-Id", "wh-"+strconv.Itoa(a.n)+"-"+ts)
	r.Header.Set("X-Webhook-Timestamp", ts)
	r.Header.Set("X-Webhook-Signature", Sign(a.secret, ts, data))
	if key != "" {
		r.Header.Set("Idempotency-Key", key)
	}
	w := httptest.NewRecorder()
	a.h.ServeHTTP(w, r)
	return w
}

func TestIntegrationOffByDefault(t *testing.T) {
	m, _ := newModule(t)
	w := get(t, m.Handler(), "/integracion/grupos-canales", "192.0.2.10")
	if w.Code != http.StatusNotFound {
		t.Fatalf("integration answered while off: %d", w.Code)
	}
}

func TestIntegrationSecurity(t *testing.T) {
	m, _ := newModule(t)
	a := newArgos(t, m)
	if w := a.call(http.MethodGet, "/integracion/grupos-canales", nil, ""); w.Code != http.StatusOK {
		t.Fatalf("signed call: %d %s", w.Code, w.Body.String())
	}
	// Wrong signature, old timestamp, other address and a repeated webhook id are refused.
	ts := strconv.FormatInt(time.Now().Unix(), 10)
	bad := httptest.NewRequest(http.MethodGet, "/integracion/grupos-canales", nil)
	bad.RemoteAddr = "192.0.2.10:5000"
	bad.Header.Set("Authorization", "Bearer tok-argos")
	bad.Header.Set("X-Webhook-Timestamp", ts)
	bad.Header.Set("X-Webhook-Signature", "v1=00")
	w := httptest.NewRecorder()
	a.h.ServeHTTP(w, bad)
	if w.Code != http.StatusUnauthorized || !strings.Contains(w.Header().Get("Content-Type"), "problem+json") {
		t.Fatalf("bad signature: %d %s", w.Code, w.Header().Get("Content-Type"))
	}
	old := strconv.FormatInt(time.Now().Add(-10*time.Minute).Unix(), 10)
	stale := httptest.NewRequest(http.MethodGet, "/integracion/grupos-canales", nil)
	stale.RemoteAddr = "192.0.2.10:5000"
	stale.Header.Set("Authorization", "Bearer tok-argos")
	stale.Header.Set("X-Webhook-Timestamp", old)
	stale.Header.Set("X-Webhook-Signature", Sign("secreto-de-firma", old, nil))
	w = httptest.NewRecorder()
	a.h.ServeHTTP(w, stale)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("old timestamp: %d", w.Code)
	}
	other := httptest.NewRequest(http.MethodGet, "/integracion/grupos-canales", nil)
	other.RemoteAddr = "198.51.100.1:5000"
	other.Header.Set("Authorization", "Bearer tok-argos")
	w = httptest.NewRecorder()
	a.h.ServeHTTP(w, other)
	if w.Code != http.StatusForbidden {
		t.Fatalf("other address: %d", w.Code)
	}
	again := httptest.NewRequest(http.MethodGet, "/integracion/grupos-canales", nil)
	again.RemoteAddr = "192.0.2.10:5000"
	again.Header.Set("Authorization", "Bearer tok-argos")
	again.Header.Set("X-Webhook-Id", "repetido")
	again.Header.Set("X-Webhook-Timestamp", ts)
	again.Header.Set("X-Webhook-Signature", Sign("secreto-de-firma", ts, nil))
	for i, want := range []int{http.StatusOK, http.StatusConflict} {
		w = httptest.NewRecorder()
		a.h.ServeHTTP(w, again.Clone(again.Context()))
		if w.Code != want {
			t.Fatalf("webhook id try %d: %d", i, w.Code)
		}
	}
}

func TestIntegrationLifecycle(t *testing.T) {
	m, _ := newModule(t)
	a := newArgos(t, m)
	b, err := m.store.PutBouquet(Bouquet{Name: "Básico", Channels: []string{"canal-local", "noticias"}})
	if err != nil {
		t.Fatal(err)
	}

	// A subscriber whose plan was not synchronized yet is refused.
	sub := map[string]any{"servicio_id": "55120", "cliente_id": "900", "empresa_id": "1", "nombre": "Cliente", "zona": "Centro",
		"plan_id": "p-hogar", "estado": "activo", "version": 1, "credenciales": map[string]string{"usuario": "abonado-55120", "contrasena": "Clave-1234"}}
	if w := a.call(http.MethodPut, "/integracion/abonados/55120", sub, "k1"); w.Code != http.StatusUnprocessableEntity || !strings.Contains(w.Body.String(), "iptv_plan_sin_sincronizar") {
		t.Fatalf("unsynced plan: %d %s", w.Code, w.Body.String())
	}

	plan := map[string]any{"plan_id": "p-hogar", "empresa_id": "1", "nombre": "Hogar Plus", "pantallas": 2, "equipos_max": nil, "grupos": []int64{b.ID}, "activo": true, "version": 3}
	if w := a.call(http.MethodPut, "/integracion/paquetes/p-hogar", plan, "k-plan"); w.Code != http.StatusOK {
		t.Fatalf("plan: %d %s", w.Code, w.Body.String())
	}
	// The bouquet is now in use: it cannot be deleted (contract §5, 409 grupo_en_uso).
	if err := m.store.DeleteBouquet(b.ID); err == nil {
		t.Fatal("bouquet of a plan deleted")
	}

	w := a.call(http.MethodPut, "/integracion/abonados/55120", sub, "k2")
	if w.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", w.Code, w.Body.String())
	}
	// The same key and body replays the answer; the same key with another body is refused.
	if w := a.call(http.MethodPut, "/integracion/abonados/55120", sub, "k2"); w.Code != http.StatusCreated || w.Header().Get("Idempotent-Replayed") != "true" {
		t.Fatalf("replay: %d", w.Code)
	}
	sub2 := map[string]any{}
	for k, v := range sub {
		sub2[k] = v
	}
	sub2["nombre"] = "Otro"
	if w := a.call(http.MethodPut, "/integracion/abonados/55120", sub2, "k2"); w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "clave_reutilizada") {
		t.Fatalf("reused key: %d %s", w.Code, w.Body.String())
	}

	// The subscriber watches with the credentials Argos sent.
	h := m.Handler()
	if w := get(t, h, "/player_api.php?username=abonado-55120&password=Clave-1234&action=get_live_streams", "10.1.1.1"); strings.Count(w.Body.String(), "stream_id") != 2 {
		t.Fatalf("linked subscriber lineup: %s", w.Body.String())
	}

	// Cut off with version 5, then a late call with version 4 changes nothing.
	if w := a.call(http.MethodPost, "/integracion/abonados/55120/estado", map[string]any{"estado": "corte", "aviso_mora": false, "version": 5}, "k3"); w.Code != http.StatusOK {
		t.Fatalf("cut: %d %s", w.Code, w.Body.String())
	}
	w = a.call(http.MethodPost, "/integracion/abonados/55120/estado", map[string]any{"estado": "activo", "version": 4}, "k4")
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"aplicado":false`) || !strings.Contains(w.Body.String(), `"estado":"corte"`) {
		t.Fatalf("stale state: %d %s", w.Code, w.Body.String())
	}
	if w := get(t, h, "/live/abonado-55120/Clave-1234/1.ts", "10.1.1.1"); w.Code != http.StatusForbidden {
		t.Fatalf("cut subscriber watched: %d", w.Code)
	}

	// Reconnection and a new password from Argos.
	if w := a.call(http.MethodPost, "/integracion/abonados/55120/estado", map[string]any{"estado": "activo", "aviso_mora": true, "version": 6}, "k5"); w.Code != http.StatusOK {
		t.Fatalf("reconnect: %d", w.Code)
	}
	if w := a.call(http.MethodPost, "/integracion/abonados/55120/credenciales", map[string]any{"usuario": "abonado-55120", "contrasena": "Nueva-5678", "version": 7}, "k6"); w.Code != http.StatusOK {
		t.Fatalf("credentials: %d %s", w.Code, w.Body.String())
	}
	if _, err := m.store.Login("abonado-55120", "Clave-1234"); err == nil {
		t.Fatal("old password still works")
	}
	got := a.call(http.MethodGet, "/integracion/abonados/55120", nil, "")
	if !strings.Contains(got.Body.String(), `"aviso_mora":true`) || !strings.Contains(got.Body.String(), `"version":7`) || !strings.Contains(got.Body.String(), `"plan_id":"p-hogar"`) {
		t.Fatalf("read back: %s", got.Body.String())
	}

	// A second service cannot take the same user (contract §7, iptv_usuario_ocupado).
	other := map[string]any{"servicio_id": "55121", "plan_id": "p-hogar", "estado": "activo", "version": 1,
		"credenciales": map[string]string{"usuario": "abonado-55120", "contrasena": "Clave-9999"}}
	if w := a.call(http.MethodPut, "/integracion/abonados/55121", other, ""); w.Code != http.StatusUnprocessableEntity || !strings.Contains(w.Body.String(), "iptv_usuario_ocupado") {
		t.Fatalf("taken user: %d %s", w.Code, w.Body.String())
	}

	// The panel cannot change what Argos owns.
	s, _ := m.store.SubscriberByArgos("55120")
	if !s.Linked() || s.State != StateActive || !s.Overdue {
		t.Fatalf("linked subscriber: %+v", s)
	}

	if w := a.call(http.MethodDelete, "/integracion/abonados/55120", nil, "k7"); w.Code != http.StatusOK {
		t.Fatalf("delete: %d", w.Code)
	}
	if w := a.call(http.MethodDelete, "/integracion/abonados/55120", nil, "k8"); w.Code != http.StatusOK {
		t.Fatalf("delete again: %d", w.Code)
	}
}
