package iptv

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"nodo/agent/internal/module"
)

func TestGuideFromTheEIT(t *testing.T) {
	m, f := newModule(t)
	seed(t, m, 3)
	h := m.Handler()
	start := time.Now().Add(-10 * time.Minute).Truncate(time.Second)
	f.guide = map[string][2]*module.Programme{
		"canal-local": {
			{Title: "Noticiero central", Description: "Lo del día", Lang: "spa", Start: start, Duration: time.Hour},
			{Title: "Fútbol", Lang: "spa", Start: start.Add(time.Hour), Duration: 2 * time.Hour},
		},
		// An ended present event gives way to the following one.
		"noticias": {
			{Title: "Ya terminó", Start: start.Add(-3 * time.Hour), Duration: time.Hour},
			{Title: "En curso", Start: start.Add(-2 * time.Hour), Duration: 4 * time.Hour},
		},
	}

	w := get(t, h, "/xmltv.php?username=abonado-1&password=clave-segura", "10.0.0.5")
	body := w.Body.String()
	if w.Code != http.StatusOK || !strings.Contains(body, `<title lang="es">Noticiero central</title>`) || !strings.Contains(body, "Fútbol") ||
		!strings.Contains(body, `start="`+xmltvTime(start)+`"`) || strings.Contains(body, "Ya terminó") || !strings.Contains(body, "En curso") {
		t.Fatalf("%d %s", w.Code, body)
	}

	var short struct {
		Listings []map[string]any `json:"epg_listings"`
	}
	w = get(t, h, "/player_api.php?username=abonado-1&password=clave-segura&action=get_short_epg&stream_id=1", "10.0.0.5")
	if err := json.Unmarshal(w.Body.Bytes(), &short); err != nil || len(short.Listings) != 2 {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
	if title, _ := base64.StdEncoding.DecodeString(short.Listings[0]["title"].(string)); string(title) != "Noticiero central" || short.Listings[0]["now_playing"] != float64(1) || short.Listings[1]["now_playing"] != float64(0) {
		t.Fatalf("%+v", short.Listings)
	}

	tv := &app{t: t, h: h, ip: "10.20.0.11"}
	tv.token = tv.status(tv.do(http.MethodPost, "/nodo/v1/equipos", Registration{InstallID: "instalacion-guia", Kind: "navegador"})).Token
	if w := tv.do(http.MethodGet, "/nodo/v1/guia", nil); w.Code != http.StatusForbidden {
		t.Fatalf("pending device: %d", w.Code)
	}
	tv.do(http.MethodPost, "/nodo/v1/equipo/acceso", map[string]string{"username": "abonado-1", "password": "clave-segura"})
	var g struct {
		Channels []GuideChannel `json:"channels"`
	}
	w = tv.do(http.MethodGet, "/nodo/v1/guia", nil)
	if err := json.Unmarshal(w.Body.Bytes(), &g); err != nil || len(g.Channels) != 2 {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
	c := g.Channels[0]
	if c.Key != "canal-local" || c.Now.Title != "Noticiero central" || c.Now.Start != start.Unix() || c.Now.End != start.Add(time.Hour).Unix() || c.Next.Title != "Fútbol" {
		t.Fatalf("%+v %+v %+v", c, c.Now, c.Next)
	}
	if g.Channels[1].Now.Title != "En curso" || g.Channels[1].Next != nil {
		t.Fatalf("%+v", g.Channels[1])
	}
}
