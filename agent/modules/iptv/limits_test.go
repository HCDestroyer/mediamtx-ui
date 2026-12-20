package iptv

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestTVMessagesWhenOutOfScreensOrCut(t *testing.T) {
	m, _ := newModule(t)
	m.haltOutbox()
	sub := seed(t, m, 1)
	box, _, _ := m.store.Register(Registration{MAC: "AA:BB:CC:A0:00:01", Tests: map[string]bool{"http-ts": true, "hls": true}}, "10.0.0.5")
	a := &app{t: t, h: m.Handler(), ip: "10.0.0.5"}
	a.token = a.status(a.do(http.MethodPost, "/nodo/v1/equipos", Registration{MAC: "AA:BB:CC:A0:00:01", Tests: map[string]bool{"http-ts": true, "hls": true}})).Token
	if _, err := m.store.Configure(box.ID, DeviceConfig{SubscriberID: sub.ID, Delivery: "hls"}); err != nil {
		t.Fatal(err)
	}
	meta, _ := m.store.ChannelMetas([]string{"canal-local", "noticias"})
	dev, _ := m.store.DeviceByToken(a.token)
	ticket, _ := m.streamTicket(dev.ID)
	// The one screen is in use from another address.
	if _, ok := m.screens.acquire(sub, 1, "noticias", "10.9.9.9", "10.9.9.9", "hls", nil); !ok {
		t.Fatal("first screen")
	}
	decode := func(path string) (int, map[string]any) {
		w := a.do(http.MethodGet, path, nil)
		var body map[string]any
		_ = json.Unmarshal(w.Body.Bytes(), &body)
		return w.Code, body
	}
	code, body := decode("/nodo/v1/live/" + ticket + "/" + itoa(int(meta["canal-local"].StreamID)) + ".m3u8")
	if code != http.StatusTooManyRequests || body["code"] != "pantallas_ocupadas" || !strings.Contains(body["mensaje"].(string), "1 pantalla a la vez") {
		t.Fatalf("%d %v", code, body)
	}
	// Cut: the TV is told which screen to show.
	sub.State = StateCut
	if _, err := m.store.UpdateSubscriber(sub); err != nil {
		t.Fatal(err)
	}
	code, body = decode("/nodo/v1/live/" + ticket + "/" + itoa(int(meta["canal-local"].StreamID)) + ".m3u8")
	if code != http.StatusForbidden || body["pantalla"] != ScreenPayment || !strings.Contains(body["mensaje"].(string), "suspendido") {
		t.Fatalf("%d %v", code, body)
	}
}

func TestMulticastCountsPerDevice(t *testing.T) {
	m, _ := newModule(t)
	m.haltOutbox()
	sub := seed(t, m, 2)
	meta, _ := m.store.ChannelMetas([]string{"canal-local", "noticias"})
	local, news := int(meta["canal-local"].StreamID), int(meta["noticias"].StreamID)
	box := func(mac, ip string) *app {
		d, _, _ := m.store.Register(Registration{MAC: mac, Tests: map[string]bool{"multicast": true}}, ip)
		a := &app{t: t, h: m.Handler(), ip: ip}
		a.token = a.status(a.do(http.MethodPost, "/nodo/v1/equipos", Registration{MAC: mac, Tests: map[string]bool{"multicast": true}})).Token
		if _, err := m.store.Configure(d.ID, DeviceConfig{SubscriberID: sub.ID, Delivery: "multicast"}); err != nil {
			t.Fatal(err)
		}
		return a
	}
	sala, cuarto, cocina := box("AA:BB:CC:B0:00:01", "10.0.0.5"), box("AA:BB:CC:B0:00:02", "10.0.0.5"), box("AA:BB:CC:B0:00:03", "10.0.0.5")
	if st := sala.status(sala.do(http.MethodGet, "/nodo/v1/equipo", nil)); st.Config == nil || st.Config.MulticastPermit != "/nodo/v1/equipo/multicast" {
		t.Fatalf("%+v", st.Config)
	}
	lease := func(a *app, id int) int {
		return a.do(http.MethodPost, "/nodo/v1/equipo/multicast", map[string]int{"streamId": id}).Code
	}
	if lease(sala, local) != http.StatusOK || lease(cuarto, news) != http.StatusOK {
		t.Fatal("two screens")
	}
	// Zapping on the same device keeps its one screen; renewing too.
	first, renewed := lease(sala, news), lease(sala, news)
	if first != http.StatusOK || renewed != http.StatusOK || m.screens.count(sub.ID) != 2 {
		t.Fatalf("%d screens (first %d, renewed %d)", m.screens.count(sub.ID), first, renewed)
	}
	// A third device is refused, with the TV message, even from the same address.
	w := cocina.do(http.MethodPost, "/nodo/v1/equipo/multicast", map[string]int{"streamId": local})
	if w.Code != http.StatusTooManyRequests || !strings.Contains(w.Body.String(), "pantallas_ocupadas") {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
	// One stops: the third may watch. A permit not renewed expires.
	if code := cuarto.do(http.MethodDelete, "/nodo/v1/equipo/multicast", nil).Code; code != http.StatusNoContent {
		t.Fatal(code)
	}
	if lease(cocina, local) != http.StatusOK {
		t.Fatal("freed screen")
	}
	now := m.screens.now()
	m.screens.now = func() time.Time { return now.Add(3 * time.Minute) }
	if m.screens.count(sub.ID) != 0 {
		t.Fatal("permits did not expire")
	}
	// A channel outside the lineup is refused.
	if code := lease(sala, 99999); code != http.StatusNotFound {
		t.Fatal(code)
	}
}

func TestATVThatZapsUsesOneScreenWhicheverAddress(t *testing.T) {
	sc := newScreens()
	sub := Subscriber{ID: 7, Username: "ana"}
	ips := []string{"127.0.0.1", "::1"}
	for i, ch := range []string{"a", "b", "c", "d", "e"} {
		if _, ok := sc.acquire(sub, 2, ch, ips[i%2], "device:1", "hls", nil); !ok {
			t.Fatalf("channel %s refused", ch)
		}
		if n := sc.count(sub.ID); n != 1 {
			t.Fatalf("a zapping TV holds %d screens", n)
		}
	}
	// The plan's second screen is free for another TV all along.
	if _, ok := sc.acquire(sub, 2, "a", "10.0.0.9", "device:2", "hls", nil); !ok {
		t.Fatal("the second TV was refused")
	}
	// A player by address still keeps a stream per channel.
	if _, ok := sc.acquire(sub, 2, "x", "10.0.0.20", "10.0.0.20", "hls", nil); ok {
		t.Fatal("a third stream beyond the plan")
	}
}
