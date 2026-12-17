package iptv

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func TestScreenFor(t *testing.T) {
	for _, c := range []struct {
		sub  Subscriber
		want string
	}{
		{Subscriber{State: StatePending}, ScreenInstall},
		{Subscriber{State: StateActive}, ""},
		{Subscriber{State: StateActive, Overdue: true}, ScreenReminder},
		{Subscriber{State: StateCut}, ScreenPayment},
		{Subscriber{State: StateGone}, ScreenNoAccess},
		{Subscriber{State: StateCut, Kind: KindSite}, ""},
	} {
		if got := screenFor(c.sub); got != c.want {
			t.Errorf("%+v: %q, want %q", c.sub, got, c.want)
		}
	}
}

func TestPaymentScreenReadsArgos(t *testing.T) {
	m, _ := newModule(t)
	m.haltOutbox()
	sub := seed(t, m, 2)
	sub.ArgosService, sub.ArgosClient, sub.State = "srv-31", "cli-2", StateCut
	sub, err := m.store.UpdateSubscriber(sub)
	if err != nil {
		t.Fatal(err)
	}
	var calls atomic.Int32
	var down atomic.Bool
	argos := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if down.Load() || r.URL.Path != "/iptv/abonados/srv-31/estado-cuenta" || r.Method != http.MethodGet ||
			r.Header.Get("X-Webhook-Signature") != Sign("secreto-salida", r.Header.Get("X-Webhook-Timestamp"), nil) {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		_, _ = w.Write([]byte(`{"saldo": 45000.50, "moneda": "COP", "referencia_pago": "REF-31",
			"enlace_pago": "https://pagos.example.com/r/31",
			"facturas_vencidas": [{"numero": "F-100", "total": 22500.25, "vencimiento": "2026-11-30"}, {"numero": "F-101", "total": 23000.25, "vencimiento": "2026-12-15"}]}`))
	}))
	t.Cleanup(argos.Close)
	c := m.config()
	c.SupportPhone = "601 555 0101"
	c.Argos.URL, c.Argos.OutToken, c.Argos.OutSecret = argos.URL, "tok-salida", "secreto-salida"
	if _, err := m.setConfig(c); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	m.store.now = func() time.Time { return now }

	box, _, _ := m.store.Register(Registration{MAC: "AA:BB:CC:90:00:01"}, "10.0.0.5")
	a := &app{t: t, h: m.Handler(), ip: "10.0.0.5"}
	st := a.status(a.do(http.MethodPost, "/nodo/v1/equipos", Registration{MAC: "AA:BB:CC:90:00:01"}))
	a.token = st.Token
	if _, err := m.store.Configure(box.ID, DeviceConfig{SubscriberID: sub.ID}); err != nil {
		t.Fatal(err)
	}
	st = a.status(a.do(http.MethodGet, "/nodo/v1/equipo", nil))
	if st.Account == nil || st.Account.Screen != ScreenPayment || st.Account.Statement != "/nodo/v1/equipo/cuenta" {
		t.Fatalf("%+v", st.Account)
	}
	account := func() Statement {
		t.Helper()
		w := a.do(http.MethodGet, "/nodo/v1/equipo/cuenta", nil)
		var s Statement
		if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &s) != nil {
			t.Fatalf("%d %s", w.Code, w.Body.String())
		}
		return s
	}
	s := account()
	if s.Screen != ScreenPayment || s.Balance != "45000.50" || s.Currency != "COP" || s.Reference != "REF-31" || s.PaymentLink != "https://pagos.example.com/r/31" ||
		len(s.Invoices) != 2 || s.Invoices[0].Number != "F-100" || s.Invoices[0].Total != "22500.25" || s.Support != "601 555 0101" || s.Stale {
		t.Fatalf("%+v", s)
	}
	// Kept a few minutes: the TV asking again does not reach Argos.
	account()
	if calls.Load() != 1 {
		t.Fatalf("%d calls", calls.Load())
	}
	// Argos down after the cache expires: the last answer, marked stale.
	down.Store(true)
	now = now.Add(6 * time.Minute)
	if s = account(); !s.Stale || s.Balance != "45000.50" || calls.Load() != 2 {
		t.Fatalf("%+v", s)
	}
	// Paid: Argos sends activo, the screen goes away and Argos is not asked.
	sub, _ = m.store.Subscriber(sub.ID)
	sub.State = StateActive
	if _, err := m.store.UpdateSubscriber(sub); err != nil {
		t.Fatal(err)
	}
	now = now.Add(6 * time.Minute)
	if s = account(); s.Screen != "" || s.Balance != "" || calls.Load() != 2 {
		t.Fatalf("%+v", s)
	}
}

func TestPaymentScreenOfNodo(t *testing.T) {
	m, _ := newModule(t)
	sub := seed(t, m, 2)
	sub.State, sub.ExpiresAt = StateCut, 1797000000
	sub, _ = m.store.UpdateSubscriber(sub)
	s := m.statement(t.Context(), sub)
	if s.Screen != ScreenPayment || s.ExpiresAt != 1797000000 || s.Unavailable || len(s.Invoices) != 0 {
		t.Fatalf("%+v", s)
	}
	// A bad link from Argos never reaches the TV's QR code.
	if validLink("javascript:alert(1)") || validLink("http://pagos.example.com") || !validLink("https://pagos.example.com/x") {
		t.Fatal("validLink")
	}
}
