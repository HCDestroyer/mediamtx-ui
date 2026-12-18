package iptv

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"nodo/agent/internal/module"
)

func TestGuideKeyMatchesNamesLoosely(t *testing.T) {
	for in, want := range map[string]string{"Canal Local HD": "canallocal", "canal-local": "canallocal", "Noticias 24": "noticias24", "Teleñiño FHD": "telenino", "HD": "hd"} {
		if got := guideKey(in); got != want {
			t.Errorf("guideKey(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestImportedGuideFillsTheWeek(t *testing.T) {
	m, _ := newModule(t)
	seed(t, m, 3)
	if _, err := m.store.SetChannelMeta(ChannelMeta{ServiceID: "noticias", EPGID: "N24.gt"}); err != nil {
		t.Fatal(err)
	}
	now := time.Now().Truncate(time.Minute)
	at := func(d time.Duration) string { return now.Add(d).Format("20060102150405 -0700") }
	doc := `<?xml version="1.0" encoding="UTF-8"?>
<tv>
  <channel id="local.es"><display-name>Canal Local</display-name></channel>
  <channel id="N24.gt"><display-name>Otro nombre</display-name></channel>
  <channel id="foreign"><display-name>Canal ajeno</display-name></channel>
  <programme start="` + at(-30*time.Minute) + `" stop="` + at(30*time.Minute) + `" channel="local.es"><title lang="es">Matutino</title><desc>Noticias de la mañana</desc></programme>
  <programme start="` + at(30*time.Minute) + `" stop="` + at(90*time.Minute) + `" channel="local.es"><title>Cocina</title></programme>
  <programme start="` + at(26*time.Hour) + `" stop="` + at(27*time.Hour) + `" channel="local.es"><title>Mañana</title></programme>
  <programme start="` + at(20*24*time.Hour) + `" stop="` + at(20*24*time.Hour+time.Hour) + `" channel="local.es"><title>Demasiado lejos</title></programme>
  <programme start="` + at(-time.Hour) + `" stop="` + at(time.Hour) + `" channel="N24.gt"><title>Edición central</title></programme>
  <programme start="` + at(0) + `" stop="` + at(time.Hour) + `" channel="foreign"><title>No es nuestro</title></programme>
</tv>`
	base := `<?xml version="1.0" encoding="UTF-8"?>
<tv>
  <channel id="local.es"><display-name>Canal Local</display-name></channel>
  <programme start="` + at(-30*time.Minute) + `" stop="` + at(45*time.Minute) + `" channel="local.es"><title>De la base</title></programme>
</tv>`
	var gz bytes.Buffer
	zw := gzip.NewWriter(&gz)
	_, _ = zw.Write([]byte(doc))
	_ = zw.Close()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/broken" {
			http.Error(w, "no", http.StatusBadGateway)
			return
		}
		if r.URL.Path == "/base" { // a base guide with only one of the channels
			_, _ = w.Write([]byte(base))
			return
		}
		_, _ = w.Write(gz.Bytes())
	}))
	defer srv.Close()

	if _, err := m.setConfig(Config{GuideSources: []string{"ftp://x"}}); err == nil {
		t.Fatal("only http(s) guides")
	}
	cfg := m.config()
	cfg.GuideSources = []string{srv.URL + "/guide.xml.gz", srv.URL + "/broken"}
	if _, err := m.setConfig(cfg); err != nil {
		t.Fatal(err)
	}
	m.importGuide(context.Background())
	st := m.guideState()
	if st.Channels != 2 || st.Programmes != 4 || len(st.Sources) != 2 || st.Sources[0].Programmes != 4 || st.Sources[1].Error == "" {
		t.Fatalf("state %+v", st)
	}

	// No EIT: the imported guide gives now and next, and the whole day ahead.
	now1, next1 := m.nowNext("canal-local")
	if now1 == nil || now1.Title != "Matutino" || next1 == nil || next1.Title != "Cocina" {
		t.Fatalf("now %+v next %+v", now1, next1)
	}
	h := m.Handler()
	w := get(t, h, "/xmltv.php?username=abonado-1&password=clave-segura", "10.0.0.5")
	body := w.Body.String()
	if !strings.Contains(body, "Mañana") || !strings.Contains(body, "Edición central") || strings.Contains(body, "Demasiado lejos") || strings.Contains(body, "No es nuestro") {
		t.Fatalf("xmltv: %s", body)
	}
	var short struct {
		Listings []map[string]any `json:"epg_listings"`
	}
	w = get(t, h, "/player_api.php?username=abonado-1&password=clave-segura&action=get_short_epg&stream_id=1&limit=2", "10.0.0.5")
	if err := json.Unmarshal(w.Body.Bytes(), &short); err != nil || len(short.Listings) != 2 {
		t.Fatalf("short epg: %s", w.Body.String())
	}

	tv := &app{t: t, h: h, ip: "10.20.0.11"}
	tv.token = tv.status(tv.do(http.MethodPost, "/nodo/v1/equipos", Registration{InstallID: "instalacion-guia", Kind: "navegador"})).Token
	tv.do(http.MethodPost, "/nodo/v1/equipo/acceso", map[string]string{"username": "abonado-1", "password": "clave-segura"})
	var g ChannelGuide
	w = tv.do(http.MethodGet, "/nodo/v1/guia/canal-local?horas=48", nil)
	if err := json.Unmarshal(w.Body.Bytes(), &g); err != nil || len(g.Programmes) != 3 || g.Programmes[0].Title != "Matutino" {
		t.Fatalf("channel guide: %d %s", w.Code, w.Body.String())
	}
	w = tv.do(http.MethodGet, "/nodo/v1/guia/canal-local", nil)
	if _ = json.Unmarshal(w.Body.Bytes(), &g); len(g.Programmes) != 2 {
		t.Fatalf("24 h by default: %s", w.Body.String())
	}
	if w := tv.do(http.MethodGet, "/nodo/v1/guia/oculto", nil); w.Code != http.StatusNotFound {
		t.Fatalf("a channel outside the lineup: %d", w.Code)
	}

	// Every source failing keeps the guide there was.
	cfg.GuideSources = []string{srv.URL + "/broken"}
	if _, err := m.setConfig(cfg); err != nil {
		t.Fatal(err)
	}
	m.importGuide(context.Background())
	if n, _ := m.store.Schedule("canal-local", now, now.Add(48*time.Hour)); len(n) != 3 {
		t.Fatalf("a failed import should keep the guide, have %d", len(n))
	}

	// The first source is the base: a channel it has keeps only its programmes; the next ones fill the rest.
	cfg.GuideSources = []string{srv.URL + "/base", srv.URL + "/guide.xml.gz"}
	if _, err := m.setConfig(cfg); err != nil {
		t.Fatal(err)
	}
	m.importGuide(context.Background())
	st = m.guideState()
	if len(st.Sources) != 2 || st.Sources[0].Channels != 1 || st.Sources[1].Channels != 1 || st.Channels != 2 {
		t.Fatalf("base and extra: %+v", st)
	}
	if n, _ := m.store.Schedule("canal-local", now.Add(-time.Hour), now.Add(48*time.Hour)); len(n) != 1 || n[0].Title != "De la base" {
		t.Fatalf("the base wins for its channels: %+v", n)
	}
}

func TestGuideStateListsAreNeverNull(t *testing.T) {
	m, _ := newModule(t)
	w := httptest.NewRecorder()
	m.getGuide(w, httptest.NewRequest(http.MethodGet, "/api/v1/iptv/guide", nil))
	if body := w.Body.String(); !strings.Contains(body, `"sources":[]`) || strings.Contains(body, `"unmatched":null`) {
		t.Fatalf("a node with no guide answers empty lists, not null: %s", body)
	}
}

func TestSignalScheduleFillsChannelsWithoutAnImportedGuide(t *testing.T) {
	m, f := newModule(t)
	now := m.store.now()
	f.mu.Lock()
	f.sched = map[string][]module.Programme{"noticias": {
		{Title: "Matutino", Start: now.Add(-30 * time.Minute), Duration: time.Hour},
		{Title: "Mediodía", Start: now.Add(30 * time.Minute), Duration: time.Hour},
		{Title: "Pasado mañana", Start: now.Add(48 * time.Hour), Duration: time.Hour},
	}}
	f.mu.Unlock()

	titles := func(ps []module.Programme) string {
		var s []string
		for _, p := range ps {
			s = append(s, p.Title)
		}
		return strings.Join(s, ", ")
	}
	if got := titles(m.programmes("noticias", 0)); got != "Matutino, Mediodía, Pasado mañana" {
		t.Fatalf("the signal's week: %q", got)
	}
	if now, next := m.nowNext("noticias"); now == nil || now.Title != "Matutino" || next == nil || next.Title != "Mediodía" {
		t.Fatalf("now and next from the signal's schedule: %+v %+v", now, next)
	}
	st := m.guideView()
	if st.Channels != 0 || st.Signal != 1 || strings.Join(st.Unmatched, ",") != "Canal Local HD" {
		t.Fatalf("%+v", st)
	}

	// An imported guide for the channel wins over its signal's.
	if err := m.store.ReplaceGuide([]epgRow{{channel: "noticias", title: "Del proveedor", start: now.Add(-10 * time.Minute).Unix(), stop: now.Add(time.Hour).Unix()}}); err != nil {
		t.Fatal(err)
	}
	if got := titles(m.programmes("noticias", 0)); got != "Del proveedor" {
		t.Fatalf("the imported guide should win: %q", got)
	}
	if st := m.guideView(); st.Channels != 1 || st.Signal != 0 {
		t.Fatalf("%+v", st)
	}
}
