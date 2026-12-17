package iptv

import (
	"errors"
	"net/http"
	"strings"
	"testing"
)

// hotel makes a site with the seeded package (one screen) and its networks.
func hotel(t *testing.T, m *Module, auto bool) Subscriber {
	t.Helper()
	pkgs, _ := m.store.Packages()
	site, err := m.store.CreateSubscriber(Subscriber{Username: "hotel-sol", Name: "Hotel Sol", Password: "clave-hotel-1", PackageID: pkgs[0].ID, Kind: KindSite}, true)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.store.PutSite(Site{SubscriberID: site.ID, Networks: []string{"10.50.0.0/16", " 10.50.7.9 "}, AutoEnable: auto, Welcome: "Bienvenido al Hotel Sol"}); err != nil {
		t.Fatal(err)
	}
	return site
}

func TestSiteRecord(t *testing.T) {
	m, _ := newModule(t)
	home := seed(t, m, 1)
	site := hotel(t, m, false)
	if _, err := m.store.PutSite(Site{SubscriberID: home.ID}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("a home became a site: %v", err)
	}
	if _, err := m.store.PutSite(Site{SubscriberID: site.ID, Networks: []string{"no-es-red"}}); !errors.Is(err, ErrInvalid) {
		t.Fatal("bad network accepted")
	}
	if _, err := m.store.PutSite(Site{SubscriberID: site.ID, AutoEnable: true}); !errors.Is(err, ErrInvalid) {
		t.Fatal("auto enable without networks accepted")
	}
	v, err := m.store.Site(site.ID)
	if err != nil || len(v.Networks) != 2 || v.Networks[1] != "10.50.7.9/32" || v.Welcome == "" {
		t.Fatalf("%+v %v", v, err)
	}
	if got, ok := m.store.SiteForIP("10.50.7.9"); !ok || got.SubscriberID != site.ID {
		t.Fatal("site not found by ip")
	}
	if _, ok := m.store.SiteForIP("10.60.0.1"); ok {
		t.Fatal("site found outside its networks")
	}
	list, _ := m.store.Sites()
	if len(list) != 1 || list[0].Name != "Hotel Sol" {
		t.Fatalf("%+v", list)
	}
}

func TestHotelRooms(t *testing.T) {
	m, _ := newModule(t)
	seed(t, m, 1)
	site := hotel(t, m, false)

	// A TV from the hotel's network waits in the hotel; the operator gives it a room.
	tv := &app{t: t, h: m.Handler(), ip: "10.50.1.20"}
	st := tv.status(tv.do(http.MethodPost, "/nodo/v1/equipos", Registration{MAC: "AA:BB:CC:50:00:01", Kind: "android_tv", Tests: map[string]bool{"multicast": true, "http-ts": true}}))
	d, _ := m.store.Device(st.ID)
	if st.State != DevPending || d.SubscriberID != site.ID {
		t.Fatalf("not placed in its site: %+v", d)
	}
	if _, err := m.store.Configure(st.ID, DeviceConfig{SubscriberID: site.ID, Room: "2/04"}); !errors.Is(err, ErrInvalid) {
		t.Fatal("bad room accepted")
	}
	if _, err := m.store.Configure(st.ID, DeviceConfig{SubscriberID: site.ID, Room: "204"}); err != nil {
		t.Fatal(err)
	}
	tv.token = st.Token
	st = tv.status(tv.do(http.MethodGet, "/nodo/v1/equipo", nil))
	if st.Config.Room != "204" || st.Config.Welcome != "Bienvenido al Hotel Sol" || st.Account.Kind != KindSite || st.Config.Delivery != "multicast" {
		t.Fatalf("%+v %+v", st.Config, st.Account)
	}

	// Room numbers are unique in a site, also for MACs entered ahead.
	if _, err := m.store.Preset("AA:BB:CC:50:00:02", DeviceConfig{SubscriberID: site.ID, Room: "204"}); !errors.Is(err, ErrExists) {
		t.Fatalf("repeated room: %v", err)
	}
	if _, err := m.store.Preset("AA:BB:CC:50:00:02", DeviceConfig{SubscriberID: site.ID, Room: "205"}); err != nil {
		t.Fatal(err)
	}
	// A site is not held to the package's screens: two rooms, one screen, both play.
	acc, _ := m.store.AccessOf(site)
	if acc.Screens != 2 {
		t.Fatalf("screens %d", acc.Screens)
	}

	// The site's TV plays only from the hotel's network.
	w := tv.do(http.MethodGet, "/nodo/v1/canales", nil)
	if w.Code != http.StatusOK {
		t.Fatalf("lineup in the hotel: %d", w.Code)
	}
	outside := &app{t: t, h: m.Handler(), ip: "190.1.2.3", token: tv.token}
	if w := outside.do(http.MethodGet, "/nodo/v1/canales", nil); w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), "fuera_del_sitio") {
		t.Fatalf("lineup outside: %d", w.Code)
	}

	// A device from elsewhere is not placed in the hotel.
	other := &app{t: t, h: m.Handler(), ip: "10.20.0.3"}
	st = other.status(other.do(http.MethodPost, "/nodo/v1/equipos", Registration{InstallID: "telefono-casa-01", Kind: "android_movil"}))
	if d, _ := m.store.Device(st.ID); d.SubscriberID != 0 {
		t.Fatal("placed in a site it is not in")
	}
}

func TestHotelEnablesItsTVs(t *testing.T) {
	m, _ := newModule(t)
	seed(t, m, 1)
	site := hotel(t, m, true)
	tv := &app{t: t, h: m.Handler(), ip: "10.50.3.3"}
	st := tv.status(tv.do(http.MethodPost, "/nodo/v1/equipos", Registration{MAC: "AA:BB:CC:50:00:09", Kind: "tizen", Tests: map[string]bool{"multicast": false, "http-ts": true, "hls": true}}))
	if st.State != DevEnabled || st.Config == nil || st.Config.Mode != ModeSTB || st.Config.Delivery != "http-ts" || st.Account.Name != "Hotel Sol" {
		t.Fatalf("%+v %+v", st, st.Config)
	}
	if v, _ := m.store.Site(site.ID); v.Rooms != 1 {
		t.Fatalf("rooms %d", v.Rooms)
	}
	// A cut site is not found by its network: its TVs wait instead of entering.
	site.State = StateCut
	if _, err := m.store.UpdateSubscriber(site); err != nil {
		t.Fatal(err)
	}
	st = tv.status(tv.do(http.MethodPost, "/nodo/v1/equipos", Registration{MAC: "AA:BB:CC:50:00:0A", Kind: "tizen"}))
	if st.State != DevPending {
		t.Fatalf("%+v", st)
	}
}
