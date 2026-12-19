package iptv

import (
	"bytes"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"
)

// app sends requests the way the Nodo app does.
type app struct {
	t     *testing.T
	h     http.Handler
	ip    string
	token string
}

func (a *app) do(method, path string, body any) *httptest.ResponseRecorder {
	a.t.Helper()
	var data []byte
	if body != nil {
		data, _ = json.Marshal(body)
	}
	r := httptest.NewRequest(method, path, bytes.NewReader(data))
	r.RemoteAddr = a.ip + ":41000"
	if a.token != "" {
		r.Header.Set("Authorization", "Bearer "+a.token)
	}
	w := httptest.NewRecorder()
	a.h.ServeHTTP(w, r)
	return w
}

func (a *app) status(w *httptest.ResponseRecorder) DeviceStatus {
	a.t.Helper()
	var st DeviceStatus
	if err := json.Unmarshal(w.Body.Bytes(), &st); err != nil {
		a.t.Fatalf("%d %s", w.Code, w.Body.String())
	}
	return st
}

func TestNormalizeMACAndCode(t *testing.T) {
	for _, in := range []string{"aa:bb:cc:dd:ee:01", "AA-BB-CC-DD-EE-01", "aabb.ccdd.ee01", "aabbccddee01"} {
		if got, err := NormalizeMAC(in); err != nil || got != "AA:BB:CC:DD:EE:01" {
			t.Fatalf("%s -> %s %v", in, got, err)
		}
	}
	for _, bad := range []string{"", "aa:bb", "00:00:00:00:00:00", "zz:bb:cc:dd:ee:ff"} {
		if _, err := NormalizeMAC(bad); err == nil {
			t.Fatalf("%q accepted", bad)
		}
	}
	c := newCode()
	if len(c) != 9 || c[4] != '-' || strings.ContainsAny(c, "01OILSB58") || NormalizeCode(strings.ToLower(strings.ReplaceAll(c, "-", ""))) != c {
		t.Fatalf("code %q", c)
	}
}

func TestSiteDescriptorIsSigned(t *testing.T) {
	m, _ := newModule(t)
	a := &app{t: t, h: m.Handler(), ip: "10.20.0.5"}
	w := a.do(http.MethodGet, "/nodo/v1/sitio", nil)
	if w.Code != http.StatusOK {
		t.Fatal(w.Code)
	}
	key, _ := m.siteKey()
	sig, _ := base64.StdEncoding.DecodeString(w.Header().Get("X-Nodo-Signature"))
	if !ed25519.Verify(key.Public().(ed25519.PublicKey), w.Body.Bytes(), sig) {
		t.Fatal("bad signature")
	}
	var d SiteDescriptor
	_ = json.Unmarshal(w.Body.Bytes(), &d)
	if d.API != "/nodo/v1" || d.Recommended != "http-ts" || d.Multicast != nil || d.Key != keyID(key.Public().(ed25519.PublicKey)) {
		t.Fatalf("%+v", d)
	}
	// The operator's key replaces the node's own, and survives a restart.
	seed := bytes.Repeat([]byte{7}, 32)
	if _, err := m.importKey(base64.StdEncoding.EncodeToString(seed)); err != nil {
		t.Fatal(err)
	}
	m.key = nil
	again, _ := m.siteKey()
	if !bytes.Equal(again.Seed(), seed) {
		t.Fatal("imported key not kept")
	}
	if _, err := m.importKey("corto"); !errors.Is(err, ErrInvalid) {
		t.Fatal("bad key accepted")
	}
}

func TestDeviceWaitsThenWatches(t *testing.T) {
	m, _ := newModule(t)
	sub := seed(t, m, 1) // one screen: three devices at most
	a := &app{t: t, h: m.Handler(), ip: "10.20.0.7"}

	w := a.do(http.MethodPost, "/nodo/v1/equipos", Registration{MAC: "aa-bb-cc-00-00-01", Kind: "android_tv", Model: "X96", Tests: map[string]bool{"multicast": false, "http-ts": true, "hls": true}})
	if w.Code != http.StatusCreated {
		t.Fatalf("register: %d %s", w.Code, w.Body.String())
	}
	st := a.status(w)
	if st.State != DevPending || st.Token == "" || st.MAC != "AA:BB:CC:00:00:01" || !strings.Contains(st.Message, st.Code) || st.Config != nil {
		t.Fatalf("%+v", st)
	}
	a.token = st.Token
	if w := a.do(http.MethodGet, "/nodo/v1/canales", nil); w.Code != http.StatusForbidden {
		t.Fatalf("channels while waiting: %d", w.Code)
	}
	// Registering again while waiting keeps the code and gives a new token; the old one stops working.
	again := a.status(a.do(http.MethodPost, "/nodo/v1/equipos", Registration{MAC: "AA:BB:CC:00:00:01", Kind: "android_tv", Tests: map[string]bool{"multicast": false, "http-ts": true, "hls": true}}))
	if again.Code != st.Code || again.Token == st.Token {
		t.Fatalf("re-register %+v", again)
	}
	if w := a.do(http.MethodGet, "/nodo/v1/equipo", nil); w.Code != http.StatusUnauthorized {
		t.Fatalf("old token: %d", w.Code)
	}
	a.token = again.Token

	// The operator cannot pick a delivery the device did not pass, then enables it.
	if _, err := m.store.Configure(st.ID, DeviceConfig{SubscriberID: sub.ID, Delivery: "multicast"}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("untested delivery accepted: %v", err)
	}
	d, err := m.store.Configure(st.ID, DeviceConfig{SubscriberID: sub.ID, Label: "Sala", StartChannel: "noticias"})
	if err != nil || d.State != DevEnabled || d.Delivery != "http-ts" || d.Fallback != "hls" || d.Mode != ModeSTB {
		t.Fatalf("configure %+v %v", d, err)
	}
	st = a.status(a.do(http.MethodGet, "/nodo/v1/equipo", nil))
	if st.Config == nil || st.Config.Delivery != "http-ts" || st.Config.Label != "Sala" || st.Config.StartChannel == 0 || st.Account == nil || !st.Account.Watch {
		t.Fatalf("enabled status %+v %+v", st.Config, st.Account)
	}

	// The package's start channel fills in for a device without one, and "always" comes from the package.
	noticias := st.Config.StartChannel
	if !m.hasChannel("canal-local") || m.hasChannel("no-such-channel") {
		t.Fatal("hasChannel")
	}
	if _, err := m.store.SetPackageStart(sub.PackageID, "canal-local", true); err != nil {
		t.Fatal(err)
	}
	st = a.status(a.do(http.MethodGet, "/nodo/v1/equipo", nil))
	if st.Config.StartChannel != noticias || !st.Config.StartAlways {
		t.Fatalf("device channel should win, package always should apply: %+v", st.Config)
	}
	if _, err := m.store.Configure(st.ID, DeviceConfig{SubscriberID: sub.ID, Label: "Sala"}); err != nil {
		t.Fatal(err)
	}
	st = a.status(a.do(http.MethodGet, "/nodo/v1/equipo", nil))
	if st.Config.StartChannel == 0 || st.Config.StartChannel == noticias {
		t.Fatalf("package start channel not used: %+v", st.Config)
	}
	if p, err := m.store.SetPackageStart(sub.PackageID, "", true); err != nil || p.StartAlways || p.StartChannel != "" {
		t.Fatalf("clearing the start channel: %+v %v", p, err)
	}

	// The lineup has every way to receive each channel; the stream URLs carry the token and play.
	w = a.do(http.MethodGet, "/nodo/v1/canales", nil)
	var lineup struct {
		Version  string       `json:"version"`
		Status   string       `json:"status"`
		Web      string       `json:"web"`
		Channels []AppChannel `json:"channels"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &lineup)
	if w.Code != http.StatusOK || len(lineup.Channels) != 2 || lineup.Version == "" {
		t.Fatalf("lineup %d %s", w.Code, w.Body.String())
	}
	first := lineup.Channels[0]
	if first.Key != "canal-local" || first.LCN != 2 || !reflect.DeepEqual(first.Audio, []string{"spa", "eng"}) ||
		!reflect.DeepEqual(first.Subtitles, []string{"spa"}) || lineup.Channels[1].Audio == nil {
		t.Fatalf("channel model %+v / %+v", first, lineup.Channels[1])
	}
	if !strings.Contains(w.Body.String(), `"apiVersion":1`) {
		t.Fatal(w.Body.String())
	}
	ts := lineup.Channels[0].Deliveries[0]
	// The URL carries a ticket, never the device's token.
	if ts.Type != "http-ts" || !strings.Contains(ts.URL, "/nodo/v1/live/t") || strings.Contains(ts.URL, a.token) {
		t.Fatalf("delivery %+v", ts)
	}
	path := ts.URL[strings.Index(ts.URL, "/nodo/v1/"):]
	tok := a.token
	a.token = ""
	if w := a.do(http.MethodGet, path, nil); w.Code != http.StatusOK || !strings.HasPrefix(w.Body.String(), "TS:canal-local:abonado-1") {
		t.Fatalf("stream %d %s", w.Code, w.Body.String())
	}
	hls := lineup.Channels[1].Deliveries[1].URL
	hlsPath := hls[strings.Index(hls, "/nodo/v1/"):]
	if w := a.do(http.MethodGet, hlsPath, nil); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "/7.ts") {
		t.Fatalf("hls %d %s", w.Code, w.Body.String())
	}
	segPath := strings.TrimSuffix(hlsPath, ".m3u8") + "/7.ts"
	if w := a.do(http.MethodGet, segPath, nil); w.Code != http.StatusOK || w.Body.String() != "SEG:noticias/7.ts" {
		t.Fatalf("segment %d %s", w.Code, w.Body.String())
	}
	a.token = tok
	// Unchanged lineup: 304.
	r := httptest.NewRequest(http.MethodGet, "/nodo/v1/canales", nil)
	r.Header.Set("Authorization", "Bearer "+tok)
	r.Header.Set("If-None-Match", `"`+lineup.Version+`"`)
	rw := httptest.NewRecorder()
	a.h.ServeHTTP(rw, r)
	if rw.Code != http.StatusNotModified {
		t.Fatalf("etag: %d", rw.Code)
	}
	// Kids mode turned on in the panel changes the lineup's status print, so a TV checking only the lineup
	// notices and asks /equipo again.
	if lineup.Status == "" {
		t.Fatal("lineup without a status print")
	}
	if lineup.Web == "" || lineup.Web != webTVVersion {
		t.Fatalf("lineup names web app %q, the server carries %q", lineup.Web, webTVVersion)
	}
	if _, err := m.store.Configure(st.ID, DeviceConfig{SubscriberID: sub.ID, Label: "Sala", Kids: true}); err != nil {
		t.Fatal(err)
	}
	var kids AppLineup
	if w := a.do(http.MethodGet, "/nodo/v1/canales", nil); w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &kids) != nil ||
		kids.Status == lineup.Status || kids.Version == lineup.Version {
		t.Fatalf("kids mode did not change the lineup: %d %q %q", w.Code, kids.Status, lineup.Status)
	}
	if _, err := m.store.Configure(st.ID, DeviceConfig{SubscriberID: sub.ID, Label: "Sala"}); err != nil {
		t.Fatal(err)
	}

	// Live events: the lineup names where to listen, with a ticket; a new message comes as "mensajes" and kids mode
	// switched on as "estado", within seconds.
	if !strings.Contains(kids.Events, "/nodo/v1/eventos?t=t") || strings.Contains(kids.Events, a.token) {
		t.Fatalf("events url %q", kids.Events)
	}
	srv := httptest.NewServer(m.Handler())
	defer srv.Close()
	resp, err := http.Get(srv.URL + kids.Events[strings.Index(kids.Events, "/nodo/v1/"):])
	if err != nil || resp.StatusCode != http.StatusOK || resp.Header.Get("Content-Type") != "text/event-stream" {
		t.Fatalf("events: %v %+v", err, resp)
	}
	defer resp.Body.Close()
	lines := make(chan string, 16)
	go func() {
		buf := make([]byte, 512)
		for {
			n, err := resp.Body.Read(buf)
			if n > 0 {
				lines <- string(buf[:n])
			}
			if err != nil {
				close(lines)
				return
			}
		}
	}()
	await := func(event string) {
		t.Helper()
		deadline := time.After(8 * time.Second)
		for {
			select {
			case s, ok := <-lines:
				if !ok {
					t.Fatalf("the stream ended waiting for %s", event)
				}
				if strings.Contains(s, "event: "+event) {
					return
				}
			case <-deadline:
				t.Fatalf("no %s event", event)
			}
		}
	}
	if _, err := m.store.PutMessage(Message{Kind: MsgBanner, Title: "Nuevo canal", Active: true}); err != nil {
		t.Fatal(err)
	}
	await("mensajes")
	if _, err := m.store.Configure(st.ID, DeviceConfig{SubscriberID: sub.ID, Label: "Sala", Kids: true}); err != nil {
		t.Fatal(err)
	}
	await("estado")
	if _, err := m.store.Configure(st.ID, DeviceConfig{SubscriberID: sub.ID, Label: "Sala"}); err != nil {
		t.Fatal(err)
	}
	if w := a.do(http.MethodGet, "/nodo/v1/eventos?t=tnotaticket", nil); w.Code != http.StatusUnauthorized {
		t.Fatalf("a bad ticket: %d", w.Code)
	}

	// A single-time message is offered until the device says it showed it, then never again to that device.
	once, err := m.store.PutMessage(Message{Kind: MsgReminder, Title: "Corte programado", Once: true, MaxPerDay: 5, Active: true})
	if err != nil || once.MaxPerDay != 1 {
		t.Fatalf("once: %v %+v", err, once)
	}
	offered := func() bool {
		t.Helper()
		var out struct{ Messages []TVMessage }
		if w := a.do(http.MethodGet, "/nodo/v1/mensajes", nil); w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &out) != nil {
			t.Fatalf("messages: %d", w.Code)
		}
		for _, x := range out.Messages {
			if x.ID == once.ID {
				if !x.Once {
					t.Fatal("the TV is not told the message is single-time")
				}
				return true
			}
		}
		return false
	}
	if !offered() {
		t.Fatal("single-time message not offered")
	}
	if w := a.do(http.MethodPost, fmt.Sprintf("/nodo/v1/mensajes/%d/visto", once.ID), nil); w.Code != http.StatusNoContent {
		t.Fatalf("visto: %d", w.Code)
	}
	if offered() {
		t.Fatal("single-time message offered again after it was shown")
	}
	if got, _ := m.store.Message(once.ID); got.Reach != 1 || got.Shown != 1 {
		t.Fatalf("reach %+v", got)
	}

	// The same MAC without the token is refused and noted; deleting the device frees it.
	other := &app{t: t, h: m.Handler(), ip: "10.99.0.1"}
	if w := other.do(http.MethodPost, "/nodo/v1/equipos", Registration{MAC: "aabbcc000001"}); w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "mac_en_uso") {
		t.Fatalf("copied MAC: %d %s", w.Code, w.Body.String())
	}
	d, _ = m.store.Device(st.ID)
	if d.Conflicts != 1 || d.ConflictIP != "10.99.0.1" {
		t.Fatalf("conflict not noted %+v", d)
	}
	if err := m.store.DeleteDevice(st.ID); err != nil {
		t.Fatal(err)
	}
	if w := a.do(http.MethodGet, path, nil); w.Code != http.StatusUnauthorized {
		t.Fatalf("revoked token still streams: %d", w.Code)
	}
	if w := other.do(http.MethodPost, "/nodo/v1/equipos", Registration{MAC: "aabbcc000001"}); w.Code != http.StatusCreated {
		t.Fatalf("freed MAC: %d", w.Code)
	}
}

func TestPresetMACEnablesItself(t *testing.T) {
	m, _ := newModule(t)
	sub := seed(t, m, 1)
	if _, err := m.store.Preset("AA:BB:CC:00:00:09", DeviceConfig{SubscriberID: sub.ID, Label: "Hab. 204", Delivery: "multicast"}); err != nil {
		t.Fatal(err)
	}
	if _, err := m.store.Preset("aa:bb:cc:00:00:09", DeviceConfig{SubscriberID: sub.ID}); !errors.Is(err, ErrExists) {
		t.Fatalf("repeated MAC: %v", err)
	}
	a := &app{t: t, h: m.Handler(), ip: "10.20.0.9"}
	st := a.status(a.do(http.MethodPost, "/nodo/v1/equipos", Registration{MAC: "aa:bb:cc:00:00:09", Kind: "android_tv", Tests: map[string]bool{"multicast": true, "http-ts": true, "hls": true}}))
	if st.State != DevEnabled || st.Config == nil || st.Config.Delivery != "multicast" || st.Config.Label != "Hab. 204" {
		t.Fatalf("%+v %+v", st, st.Config)
	}
	// A preset box that did not pass the chosen delivery gets one it can use.
	if _, err := m.store.Preset("AA:BB:CC:00:00:0A", DeviceConfig{SubscriberID: sub.ID, Delivery: "multicast"}); err != nil {
		t.Fatal(err)
	}
	st = a.status(a.do(http.MethodPost, "/nodo/v1/equipos", Registration{MAC: "AA:BB:CC:00:00:0A", Tests: map[string]bool{"multicast": false, "http-ts": true}}))
	if st.Config == nil || st.Config.Delivery != "http-ts" {
		t.Fatalf("%+v", st.Config)
	}
	// The limit: one screen gives three devices; the third preset is the last.
	if _, err := m.store.Preset("AA:BB:CC:00:00:0B", DeviceConfig{SubscriberID: sub.ID}); err != nil {
		t.Fatal(err)
	}
	if _, err := m.store.Preset("AA:BB:CC:00:00:0C", DeviceConfig{SubscriberID: sub.ID}); !errors.Is(err, ErrLimit) {
		t.Fatalf("over the limit: %v", err)
	}
}

func TestShortcutAndPairing(t *testing.T) {
	m, _ := newModule(t)
	seed(t, m, 3)
	tv := &app{t: t, h: m.Handler(), ip: "10.20.0.11"}
	st := tv.status(tv.do(http.MethodPost, "/nodo/v1/equipos", Registration{InstallID: "instalacion-tv-1", Kind: "ios"}))
	tv.token = st.Token
	// Five wrong passwords lock the shortcut.
	for i := 0; i < 5; i++ {
		if w := tv.do(http.MethodPost, "/nodo/v1/equipo/acceso", map[string]string{"username": "abonado-1", "password": "mala-clave"}); w.Code != http.StatusUnauthorized {
			t.Fatalf("try %d: %d", i, w.Code)
		}
	}
	if w := tv.do(http.MethodPost, "/nodo/v1/equipo/acceso", map[string]string{"username": "abonado-1", "password": "clave-segura"}); w.Code != http.StatusTooManyRequests {
		t.Fatalf("not locked: %d", w.Code)
	}
	m.limits = newDeviceLimits()
	w := tv.do(http.MethodPost, "/nodo/v1/equipo/acceso", map[string]string{"username": "abonado-1", "password": "clave-segura"})
	st = tv.status(w)
	if st.State != DevEnabled || st.Config.Delivery != "hls" || st.Config.Mode != ModeApp {
		t.Fatalf("shortcut: %d %+v", w.Code, st.Config)
	}

	// A second TV is paired from the subscriber's phone with its code.
	tv2 := &app{t: t, h: m.Handler(), ip: "10.20.0.12"}
	st2 := tv2.status(tv2.do(http.MethodPost, "/nodo/v1/equipos", Registration{MAC: "AA:BB:CC:00:00:22", Kind: "webos"}))
	phone := &app{t: t, h: m.Handler(), ip: "10.30.0.2"}
	if w := phone.do(http.MethodPost, "/nodo/v1/emparejar", map[string]string{"code": "ZZZZ-9999", "username": "abonado-1", "password": "clave-segura"}); w.Code != http.StatusNotFound {
		t.Fatalf("unknown code: %d", w.Code)
	}
	w = phone.do(http.MethodPost, "/nodo/v1/emparejar", map[string]string{"code": strings.ToLower(st2.Code), "username": "abonado-1", "password": "clave-segura", "label": "Dormitorio"})
	if w.Code != http.StatusOK {
		t.Fatalf("pair: %d %s", w.Code, w.Body.String())
	}
	tv2.token = st2.Token
	st2 = tv2.status(tv2.do(http.MethodGet, "/nodo/v1/equipo", nil))
	if st2.State != DevEnabled || st2.Config.Label != "Dormitorio" || st2.Config.Mode != ModeSTB || st2.Config.Delivery != "http-ts" {
		t.Fatalf("paired %+v", st2.Config)
	}
	if list, _ := m.store.Devices(DeviceFilter{State: DevEnabled}); len(list) != 2 || list[0].Username != "abonado-1" {
		t.Fatalf("list %+v", list)
	}
}

func TestWirelessGetsUnicast(t *testing.T) {
	m, _ := newModule(t)
	sub := seed(t, m, 3)
	if _, err := m.setConfig(Config{WirelessNetworks: []string{"100.64.0.0/10"}, MulticastNetworks: []string{"10.20.0.0/16", "100.64.0.0/10"}}); err != nil {
		t.Fatal(err)
	}
	tests := map[string]bool{"multicast": true, "http-ts": true, "hls": true}

	// From a wireless network: HTTP-TS then HLS, though the box reached multicast; the app is told its link.
	radio := &app{t: t, h: m.Handler(), ip: "100.64.3.9"}
	st := radio.status(radio.do(http.MethodPost, "/nodo/v1/equipos", Registration{MAC: "AA:BB:CC:60:00:01", Kind: "android_tv", Tests: tests}))
	d, err := m.store.Configure(st.ID, DeviceConfig{SubscriberID: sub.ID})
	if err != nil || d.Delivery != "http-ts" || d.Fallback != "hls" {
		t.Fatalf("wireless %+v %v", d, err)
	}
	radio.token = st.Token
	if st = radio.status(radio.do(http.MethodGet, "/nodo/v1/equipo", nil)); st.Config.Link != AccessWireless {
		t.Fatalf("link %q", st.Config.Link)
	}

	// From the fiber network: multicast.
	fiber := &app{t: t, h: m.Handler(), ip: "10.20.4.4"}
	st = fiber.status(fiber.do(http.MethodPost, "/nodo/v1/equipos", Registration{MAC: "AA:BB:CC:60:00:02", Kind: "android_tv", Tests: tests}))
	if d, _ = m.store.Configure(st.ID, DeviceConfig{SubscriberID: sub.ID}); d.Delivery != "multicast" {
		t.Fatalf("fiber %+v", d)
	}

	// The subscriber's setting wins over the network: set to wireless, a fiber-network box gets unicast too.
	sub.Access = AccessWireless
	if _, err := m.store.UpdateSubscriber(sub); err != nil {
		t.Fatal(err)
	}
	if d, _ = m.store.Configure(st.ID, DeviceConfig{SubscriberID: sub.ID}); d.Delivery != "http-ts" {
		t.Fatalf("subscriber setting %+v", d)
	}
	// The operator can still choose multicast by hand.
	if d, err = m.store.Configure(st.ID, DeviceConfig{SubscriberID: sub.ID, Delivery: "multicast"}); err != nil || d.Delivery != "multicast" {
		t.Fatalf("by hand %+v %v", d, err)
	}
	sub.Access = "satelite"
	if _, err := m.store.UpdateSubscriber(sub); !errors.Is(err, ErrInvalid) {
		t.Fatal("unknown access accepted")
	}
}

func TestAccountDefaultsSetUpTheShortcut(t *testing.T) {
	m, _ := newModule(t)
	sub := seed(t, m, 3)
	if _, err := m.store.SetDeviceDefaults(sub.ID, DeviceDefaults{Mode: "tv"}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("bad mode: %v", err)
	}
	if _, err := m.store.SetDeviceDefaults(sub.ID, DeviceDefaults{Mode: ModeSTB, Delivery: "http-ts", Fallback: "hls"}); err != nil {
		t.Fatal(err)
	}
	// An Android box that tested everything starts as the account says, not multicast first.
	box := &app{t: t, h: m.Handler(), ip: "10.20.0.31"}
	box.token = box.status(box.do(http.MethodPost, "/nodo/v1/equipos", Registration{MAC: "AA:BB:CC:00:00:31", Kind: "android_tv",
		Tests: map[string]bool{"multicast": true, "http-ts": true, "hls": true}})).Token
	st := box.status(box.do(http.MethodPost, "/nodo/v1/equipo/acceso", map[string]string{"username": "abonado-1", "password": "clave-segura"}))
	if st.State != DevEnabled || st.Config.Mode != ModeSTB || st.Config.Delivery != "http-ts" || st.Config.Fallback != "hls" {
		t.Fatalf("%+v", st.Config)
	}
	// An iPhone cannot use HTTP-TS: it gets HLS, and the mode stays the account's.
	ios := &app{t: t, h: m.Handler(), ip: "10.20.0.32"}
	ios.token = ios.status(ios.do(http.MethodPost, "/nodo/v1/equipos", Registration{InstallID: "instalacion-ios-31", Kind: "ios"})).Token
	st = ios.status(ios.do(http.MethodPost, "/nodo/v1/equipo/acceso", map[string]string{"username": "abonado-1", "password": "clave-segura"}))
	if st.Config.Delivery != "hls" || st.Config.Fallback != "" || st.Config.Mode != ModeSTB {
		t.Fatalf("%+v", st.Config)
	}
	// Argos's updates leave the defaults alone.
	cur, _ := m.store.Subscriber(sub.ID)
	cur.Name = "Otro nombre"
	if v, err := m.store.UpdateSubscriber(cur); err != nil || v.Defaults.Delivery != "http-ts" {
		t.Fatalf("%v %+v", err, v.Defaults)
	}
	again, _ := m.store.Subscriber(sub.ID)
	if again.Defaults.Delivery != "http-ts" {
		t.Fatalf("%+v", again.Defaults)
	}
}

func TestAccountMulticastDefaultSkipsWireless(t *testing.T) {
	d := Device{Kind: "android_tv", Tests: map[string]bool{"multicast": true, "http-ts": true, "hls": true}}
	def := DeviceDefaults{Delivery: "multicast", Fallback: "http-ts"}
	if p, f := accountDeliveries(def, d, false); p != "multicast" || f != "http-ts" {
		t.Fatal(p, f)
	}
	if p, f := accountDeliveries(def, d, true); p == "multicast" || f == "multicast" || p == "" {
		t.Fatal(p, f)
	}
}

func TestStreamTickets(t *testing.T) {
	m, _ := newModule(t)
	now := time.Unix(1_800_000_000, 0)
	m.store.now = func() time.Time { return now }
	tk, err := m.streamTicket(42)
	if err != nil {
		t.Fatal(err)
	}
	if id, ok := m.ticketDevice(tk); !ok || id != 42 {
		t.Fatal(id, ok)
	}
	// The same all day, so the lineup keeps its ETag.
	m.store.now = func() time.Time { return now.Add(time.Hour) }
	if again, _ := m.streamTicket(42); again != tk && now.Truncate(ticketDay) == now.Add(time.Hour).Truncate(ticketDay) {
		t.Fatal("the ticket changed within the day")
	}
	// Tampered or for another device: refused.
	b := []byte(tk)
	b[5] ^= 1
	if _, ok := m.ticketDevice(string(b)); ok {
		t.Fatal("a tampered ticket passed")
	}
	if _, ok := m.ticketDevice("nottoken"); ok {
		t.Fatal("junk passed")
	}
	// Two days later it has expired.
	m.store.now = func() time.Time { return now.Add(2*ticketDay + time.Second) }
	if _, ok := m.ticketDevice(tk); ok {
		t.Fatal("an expired ticket passed")
	}
}
