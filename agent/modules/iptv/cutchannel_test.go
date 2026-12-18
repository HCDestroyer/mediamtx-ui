package iptv

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"testing"
)

// A subscriber cut for not paying keeps the operator's channel, and only that one, whatever its package has.
func TestACutSubscriberKeepsOnlyTheOperatorsChannel(t *testing.T) {
	m, _ := newModule(t)
	b, err := m.store.PutBouquet(Bouquet{Name: "Local", Channels: []string{"canal-local"}})
	if err != nil {
		t.Fatal(err)
	}
	p, err := m.store.PutPackage(Package{Name: "Mínimo", Screens: 1, Bouquets: []int64{b.ID}, Active: true})
	if err != nil {
		t.Fatal(err)
	}
	sub, err := m.store.CreateSubscriber(Subscriber{Username: "corte-1", Password: "clave-segura", PackageID: p.ID}, true)
	if err != nil {
		t.Fatal(err)
	}
	metas, err := m.store.ChannelMetas([]string{"canal-local", "noticias"})
	if err != nil {
		t.Fatal(err)
	}
	local, news := metas["canal-local"].StreamID, metas["noticias"].StreamID
	if local == 0 || news == 0 {
		t.Fatalf("stream ids %+v", metas)
	}

	a := &app{t: t, h: m.Handler(), ip: "10.20.0.9"}
	st := a.status(a.do(http.MethodPost, "/nodo/v1/equipos", Registration{MAC: "aa-bb-cc-00-00-09", Kind: "navegador", Tests: map[string]bool{"hls": true}}))
	a.token = st.Token
	if _, err := m.store.Configure(st.ID, DeviceConfig{SubscriberID: sub.ID}); err != nil {
		t.Fatal(err)
	}
	type lineup struct {
		Watch    bool         `json:"watch"`
		Cut      bool         `json:"cut"`
		Channels []AppChannel `json:"channels"`
	}
	read := func() lineup {
		var l lineup
		w := a.do(http.MethodGet, "/nodo/v1/canales", nil)
		if w.Code != http.StatusOK {
			t.Fatalf("lineup %d %s", w.Code, w.Body.String())
		}
		_ = json.Unmarshal(w.Body.Bytes(), &l)
		return l
	}
	play := func(l lineup, id int64) int {
		for _, c := range l.Channels {
			if c.ID == id {
				u := c.Deliveries[len(c.Deliveries)-1].URL
				return a.do(http.MethodGet, u[strings.Index(u, "/nodo/v1/"):], nil).Code
			}
		}
		// Not in the lineup: ask with a URL built from a channel that is.
		u := l.Channels[0].Deliveries[0].URL
		u = u[strings.Index(u, "/nodo/v1/"):strings.LastIndexByte(u, '/')+1] + strconv.FormatInt(id, 10) + ".m3u8"
		return a.do(http.MethodGet, u, nil).Code
	}

	// Cut with no operator's channel: nothing at all, as before.
	sub.State = StateCut
	if _, err := m.store.UpdateSubscriber(sub); err != nil {
		t.Fatal(err)
	}
	if l := read(); l.Watch || l.Cut || len(l.Channels) != 0 {
		t.Fatalf("cut without a channel: %+v", l)
	}

	// With one, outside the package: the lineup holds it alone, it plays, the package's channel does not.
	c := m.config()
	c.CutChannel = news
	if _, err := m.setConfig(c); err != nil {
		t.Fatal(err)
	}
	l := read()
	if l.Watch || !l.Cut || len(l.Channels) != 1 || l.Channels[0].ID != news {
		t.Fatalf("cut lineup %+v", l)
	}
	if code := play(l, news); code != http.StatusOK {
		t.Fatalf("operator's channel: %d", code)
	}
	if code := play(l, local); code != http.StatusForbidden {
		t.Fatalf("package channel while cut: %d", code)
	}

	// Back to active: the package again, and the operator's channel is not added to it.
	sub.State = StateActive
	if _, err := m.store.UpdateSubscriber(sub); err != nil {
		t.Fatal(err)
	}
	if l = read(); !l.Watch || l.Cut || len(l.Channels) != 1 || l.Channels[0].ID != local {
		t.Fatalf("active lineup %+v", l)
	}
	if code := play(l, news); code != http.StatusNotFound {
		t.Fatalf("operator's channel while active and outside the package: %d", code)
	}

	// Gone (baja) is not a cut: no channel.
	sub.State = StateGone
	if _, err := m.store.UpdateSubscriber(sub); err != nil {
		t.Fatal(err)
	}
	if l = read(); l.Cut || len(l.Channels) != 0 {
		t.Fatalf("gone lineup %+v", l)
	}
	c.CutChannel = -1
	if _, err := m.setConfig(c); err == nil {
		t.Fatal("a negative stream id was accepted")
	}
}
