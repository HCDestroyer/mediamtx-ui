package iptv

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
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
	// The one screen is in use from another address.
	if _, ok := m.screens.acquire(sub, 1, "noticias", "10.9.9.9", "hls", nil); !ok {
		t.Fatal("first screen")
	}
	decode := func(path string) (int, map[string]any) {
		w := a.do(http.MethodGet, path, nil)
		var body map[string]any
		_ = json.Unmarshal(w.Body.Bytes(), &body)
		return w.Code, body
	}
	code, body := decode("/nodo/v1/live/" + a.token + "/" + itoa(int(meta["canal-local"].StreamID)) + ".m3u8")
	if code != http.StatusTooManyRequests || body["code"] != "pantallas_ocupadas" || !strings.Contains(body["mensaje"].(string), "1 pantalla a la vez") {
		t.Fatalf("%d %v", code, body)
	}
	// Cut: the TV is told which screen to show.
	sub.State = StateCut
	if _, err := m.store.UpdateSubscriber(sub); err != nil {
		t.Fatal(err)
	}
	code, body = decode("/nodo/v1/live/" + a.token + "/" + itoa(int(meta["canal-local"].StreamID)) + ".m3u8")
	if code != http.StatusForbidden || body["pantalla"] != ScreenPayment || !strings.Contains(body["mensaje"].(string), "suspendido") {
		t.Fatalf("%d %v", code, body)
	}
}
