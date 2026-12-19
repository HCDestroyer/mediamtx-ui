package iptv

import (
	"net/http"
	"testing"
)

func TestNetTestReportAndSignOut(t *testing.T) {
	m, _ := newModule(t)
	sub := seed(t, m, 1)
	a := &app{t: t, h: m.Handler(), ip: "10.20.0.9"}
	st := a.status(a.do(http.MethodPost, "/nodo/v1/equipos", Registration{Kind: "web", InstallID: "net-test-1", Tests: map[string]bool{"hls": true}}))
	a.token = st.Token

	// The download test sends what is asked, not more; the round trip answers empty.
	if w := a.do(http.MethodGet, "/nodo/v1/prueba?kb=300", nil); w.Code != http.StatusOK || w.Body.Len() != 300<<10 {
		t.Fatalf("probe: %d %d", w.Code, w.Body.Len())
	}
	if w := a.do(http.MethodGet, "/nodo/v1/prueba", nil); w.Code != http.StatusNoContent {
		t.Fatalf("round trip: %d", w.Code)
	}
	if w := a.do(http.MethodGet, "/nodo/v1/prueba?kb=99999", nil); w.Code != http.StatusBadRequest {
		t.Fatalf("too big: %d", w.Code)
	}
	a.token = "nope"
	if w := a.do(http.MethodGet, "/nodo/v1/prueba?kb=1", nil); w.Code != http.StatusUnauthorized {
		t.Fatalf("without token: %d", w.Code)
	}
	a.token = st.Token

	// The report is kept clean and shown with the device.
	if w := a.do(http.MethodPost, "/nodo/v1/equipo/red", NetReport{DownMbps: 87.345, RTTMs: 4, JitterMs: -3, Stalls: 2, OpenMs: 1200, Opens: 5, Steady: true, Player: "nativo"}); w.Code != http.StatusNoContent {
		t.Fatalf("report: %d %s", w.Code, w.Body.String())
	}
	d, err := m.store.Device(st.ID)
	if err != nil || d.Net == nil || d.Net.DownMbps != 87.3 || d.Net.JitterMs != 0 || d.Net.Stalls != 2 || !d.Net.Steady || d.Net.At == 0 || d.Net.Player != "nativo" {
		t.Fatalf("stored report %+v %v", d.Net, err)
	}
	// A player name the panel does not know is dropped, not shown.
	if w := a.do(http.MethodPost, "/nodo/v1/equipo/red", NetReport{Player: "<b>raro</b>"}); w.Code != http.StatusNoContent {
		t.Fatalf("report: %d", w.Code)
	}
	if d, _ := m.store.Device(st.ID); d.Net == nil || d.Net.Player != "" {
		t.Fatalf("unknown player kept: %+v", d.Net)
	}

	// Signing out: only an enabled TV; it goes back to waiting with its code, and its place is free again.
	if w := a.do(http.MethodDelete, "/nodo/v1/equipo/acceso", nil); w.Code != http.StatusConflict {
		t.Fatalf("sign out while waiting: %d", w.Code)
	}
	if _, err := m.store.Configure(st.ID, DeviceConfig{SubscriberID: sub.ID}); err != nil {
		t.Fatal(err)
	}
	w := a.do(http.MethodDelete, "/nodo/v1/equipo/acceso", nil)
	out := a.status(w)
	if w.Code != http.StatusOK || out.State != DevPending || out.Code != st.Code || out.Config != nil {
		t.Fatalf("sign out: %d %+v", w.Code, out)
	}
	if d, _ := m.store.Device(st.ID); d.SubscriberID != 0 {
		t.Fatalf("still with its subscriber: %+v", d)
	}
	if w := a.do(http.MethodGet, "/nodo/v1/equipo", nil); w.Code != http.StatusOK || a.status(w).State != DevPending {
		t.Fatalf("the token keeps working while it waits: %d", w.Code)
	}
}
