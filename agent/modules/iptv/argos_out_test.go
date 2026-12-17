package iptv

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"
)

// fakeArgos records the calls Nodo makes and answers with the status the test sets.
type fakeArgos struct {
	mu     sync.Mutex
	status int
	calls  []argosCall
}

type argosCall struct {
	path, key string
	signed    bool
	body      map[string]any
}

func (f *fakeArgos) handler(secret string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		ts := r.Header.Get("X-Webhook-Timestamp")
		c := argosCall{path: r.URL.Path, key: r.Header.Get("Idempotency-Key"),
			signed: r.Header.Get("X-Webhook-Signature") == Sign(secret, ts, body) && r.Header.Get("Authorization") == "Bearer tok-salida" &&
				r.Header.Get("X-Empresa-Id") == "emp-1" && r.Header.Get("X-Webhook-Id") == r.Header.Get("Idempotency-Key")}
		_ = json.Unmarshal(body, &c.body)
		f.mu.Lock()
		f.calls = append(f.calls, c)
		status := f.status
		f.mu.Unlock()
		if status == 0 {
			status = http.StatusOK
		}
		if status >= 400 {
			w.Header().Set("Content-Type", "application/problem+json")
			w.WriteHeader(status)
			_, _ = w.Write([]byte(`{"code":"servicio_no_existe","detail":"no hay servicio"}`))
			return
		}
		w.WriteHeader(status)
	})
}

func (f *fakeArgos) set(status int) { f.mu.Lock(); f.status = status; f.mu.Unlock() }
func (f *fakeArgos) got() []argosCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]argosCall(nil), f.calls...)
}

// linkedSetup makes a subscriber linked to Argos service srv-9 and points Nodo at a fake Argos.
func linkedSetup(t *testing.T) (*Module, *fakeArgos, Subscriber, *time.Time) {
	t.Helper()
	m, _ := newModule(t)
	m.haltOutbox() // the test sends by hand, on its own clock
	sub := seed(t, m, 3)
	sub.ArgosService, sub.ArgosClient = "srv-9", "cli-4"
	sub, err := m.store.UpdateSubscriber(sub)
	if err != nil {
		t.Fatal(err)
	}
	f := &fakeArgos{}
	srv := httptest.NewServer(f.handler("secreto-salida"))
	t.Cleanup(srv.Close)
	c := m.config()
	c.Argos.URL, c.Argos.OutToken, c.Argos.OutSecret, c.Argos.CompanyID = srv.URL, "tok-salida", "secreto-salida", "emp-1"
	if _, err := m.setConfig(c); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	m.store.now = func() time.Time { return now }
	return m, f, sub, &now
}

func TestDeviceNoticesReachArgos(t *testing.T) {
	m, f, sub, _ := linkedSetup(t)
	ctx := context.Background()
	reg := Registration{MAC: "AA:BB:CC:70:00:01", Kind: "android_tv", Serial: "SN-77"}
	d, _, err := m.store.Register(reg, "10.0.0.5")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.store.Configure(d.ID, DeviceConfig{SubscriberID: sub.ID}); err != nil {
		t.Fatal(err)
	}
	if _, err := m.store.Configure(d.ID, DeviceConfig{SubscriberID: sub.ID, Label: "Sala", Kids: true}); err != nil {
		t.Fatal(err)
	}
	if v := m.view(sub, true); len(v.Equipos) != 1 || v.Equipos[0].EquipoID != d.ID || *v.Equipos[0].MAC != "AA:BB:CC:70:00:01" || v.Equipos[0].HabilitadoEn == nil {
		t.Fatalf("reconciliation does not see the device: %+v", v.Equipos)
	}
	if err := m.store.DeleteDevice(d.ID); err != nil {
		t.Fatal(err)
	}
	if v := m.view(sub, true); len(v.Equipos) != 0 {
		t.Fatal("a revoked device is not reported")
	}
	m.sendDue(ctx)
	calls := f.got()
	if len(calls) != 3 {
		t.Fatalf("%d calls: %+v", len(calls), calls)
	}
	for i, want := range []string{ActEnabled, ActConfigured, ActRevoked} {
		c := calls[i]
		if c.path != "/iptv/abonados/srv-9/equipos" || !c.signed || c.body["accion"] != want || c.body["mac"] != "AA:BB:CC:70:00:01" ||
			c.body["serie"] != "SN-77" || c.body["modo"] != ModeSTB || c.body["tipo"] != "android_tv" || c.body["cliente_id"] != "cli-4" {
			t.Fatalf("call %d: %+v", i, c)
		}
	}
	if calls[0].key == calls[1].key {
		t.Fatal("idempotency keys repeat")
	}
	v, _ := m.store.Outbox()
	if v.Pending != 0 || v.Failed != 0 || v.SentDay != 3 {
		t.Fatalf("%+v", v)
	}

	// A phone has no MAC: it goes as null. A home subscriber's devices are not reported.
	phone, _, _ := m.store.Register(Registration{InstallID: "telefono-0001", Kind: "ios"}, "10.0.0.6")
	if _, err := m.store.Configure(phone.ID, DeviceConfig{SubscriberID: sub.ID}); err != nil {
		t.Fatal(err)
	}
	other, _ := m.store.CreateSubscriber(Subscriber{Username: "solo-nodo", Password: "clave-segura-2"}, true)
	box, _, _ := m.store.Register(Registration{MAC: "AA:BB:CC:70:00:02"}, "10.0.0.7")
	if _, err := m.store.Configure(box.ID, DeviceConfig{SubscriberID: other.ID}); err != nil {
		t.Fatal(err)
	}
	m.sendDue(ctx)
	if calls = f.got(); len(calls) != 4 || calls[3].body["mac"] != nil || calls[3].body["modo"] != ModeApp {
		t.Fatalf("%+v", calls)
	}
}

func TestNoticesRetryInOrder(t *testing.T) {
	m, f, sub, now := linkedSetup(t)
	ctx := context.Background()
	f.set(http.StatusServiceUnavailable)
	d, _, _ := m.store.Register(Registration{MAC: "AA:BB:CC:70:00:03"}, "10.0.0.5")
	if _, err := m.store.Configure(d.ID, DeviceConfig{SubscriberID: sub.ID}); err != nil {
		t.Fatal(err)
	}
	m.reportFirstLogin(sub) // another subscriber path: not held by the device notice
	if _, err := m.store.Configure(d.ID, DeviceConfig{SubscriberID: sub.ID, Label: "Sala"}); err != nil {
		t.Fatal(err)
	}
	m.sendDue(ctx)
	// The first device notice failed; the second waits behind it. The first login went (and failed) on its own.
	if calls := f.got(); len(calls) != 2 || calls[0].body["accion"] != ActEnabled || calls[1].path != "/iptv/abonados/srv-9/primer-ingreso" {
		t.Fatalf("%+v", calls)
	}
	v, _ := m.store.Outbox()
	if v.Pending != 3 || v.Items[2].LastError == "" || v.Items[0].Attempts != 0 { // newest first: the held notice was never tried
		t.Fatalf("%+v", v)
	}
	// Not due yet: nothing is sent. A minute later Argos is back and everything goes, in order.
	m.sendDue(ctx)
	if len(f.got()) != 2 {
		t.Fatal("retried too soon")
	}
	f.set(http.StatusOK)
	*now = now.Add(61 * time.Second)
	m.sendDue(ctx)
	calls := f.got()
	if len(calls) != 5 || calls[2].body["accion"] != ActEnabled || calls[3].path != "/iptv/abonados/srv-9/primer-ingreso" || calls[4].body["accion"] != ActConfigured {
		t.Fatalf("%+v", calls)
	}
	if calls[0].key != calls[2].key {
		t.Fatal("a retry must keep its idempotency key")
	}
}

func TestAskArgosForAPassword(t *testing.T) {
	m, f, sub, _ := linkedSetup(t)
	if err := m.requestNewPassword(sub, "nodo"); err != nil {
		t.Fatal(err)
	}
	m.sendDue(context.Background())
	calls := f.got()
	if len(calls) != 1 || calls[0].path != "/iptv/abonados/srv-9/restablecer-credenciales" || !calls[0].signed || calls[0].body["contrasena"] != nil {
		t.Fatalf("%+v", calls)
	}
	own, _ := m.store.CreateSubscriber(Subscriber{Username: "solo-nodo", Password: "clave-segura-2"}, true)
	if err := m.requestNewPassword(own, "nodo"); err == nil {
		t.Fatal("a subscriber of Nodo has no password in Argos")
	}
}

func TestRefusedNoticeStopsUntilRetried(t *testing.T) {
	m, f, sub, _ := linkedSetup(t)
	ctx := context.Background()
	f.set(http.StatusUnprocessableEntity)
	d, _, _ := m.store.Register(Registration{MAC: "AA:BB:CC:70:00:04"}, "10.0.0.5")
	if _, err := m.store.Configure(d.ID, DeviceConfig{SubscriberID: sub.ID}); err != nil {
		t.Fatal(err)
	}
	m.sendDue(ctx)
	v, _ := m.store.Outbox()
	if v.Failed != 1 || v.Pending != 0 || v.Items[0].LastError != "HTTP 422 servicio_no_existe no hay servicio" {
		t.Fatalf("%+v", v)
	}
	f.set(http.StatusOK)
	if n, _ := m.store.RetryFailed(); n != 1 {
		t.Fatal("nothing to retry")
	}
	m.sendDue(ctx)
	if v, _ = m.store.Outbox(); v.Failed != 0 || v.Pending != 0 || len(f.got()) != 2 {
		t.Fatalf("%+v", v)
	}
}
