package booth

import (
	"bytes"
	"net/http"
	"strconv"
	"strings"
	"time"

	"nodo/radioenc/playout"
)

// extraAPI answers the cart wall's, the microphone's, the events' and the broadcast log's routes.
func (b *Booth) extraAPI(w http.ResponseWriter, r *http.Request, p *playout.Player, fail func(error)) bool {
	route := r.Method + " " + r.URL.Path
	if day, ok := strings.CutPrefix(r.URL.Path, "/api/auto/log/"); ok && r.Method == http.MethodGet {
		b, err := p.LogFile(day)
		if err != nil {
			http.NotFound(w, r)
			return true
		}
		w.Header().Set("Content-Type", "text/csv; charset=utf-8")
		w.Header().Set("Content-Disposition", `attachment; filename="registro-`+day+`.csv"`)
		_, _ = w.Write(b)
		return true
	}
	switch route {
	case "GET /api/library/wave":
		v, err := p.Wave(r.URL.Query().Get("path"))
		if err != nil {
			fail(err)
			return true
		}
		writeJSON(w, v)
	case "GET /api/library/preview":
		q := r.URL.Query()
		num := func(name string) float64 {
			v, _ := strconv.ParseFloat(q.Get(name), 64)
			return v
		}
		b, err := p.Preview(r.Context(), q.Get("path"),
			playout.Clip{From: num("from"), Len: num("len"), Trim: num("trim"), Mix: num("mix"), Out: num("out")})
		if err != nil {
			fail(err)
			return true
		}
		w.Header().Set("Content-Type", "audio/wav")
		w.Header().Set("Cache-Control", "no-store")
		http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(b))
	case "PUT /api/library/marks":
		var v struct {
			Path  string         `json:"path"`
			Marks *playout.Marks `json:"marks"` // null goes back to the measured ones
		}
		if !readJSON(w, r, &v) {
			return true
		}
		t, err := p.SetMarks(v.Path, v.Marks)
		if err != nil {
			fail(err)
			return true
		}
		writeJSON(w, t)
	case "GET /api/auto/log":
		writeJSON(w, map[string][]string{"days": p.LogDays()})
	case "GET /api/carts":
		writeJSON(w, p.Carts())
	case "PUT /api/carts":
		var v struct {
			Pages []playout.CartPage `json:"pages"`
		}
		if !readJSON(w, r, &v) {
			return true
		}
		if err := p.SetCarts(v.Pages); err != nil {
			fail(err)
			return true
		}
		writeJSON(w, p.Carts())
	case "POST /api/carts/play":
		var v struct{ Page, Key int }
		if !readJSON(w, r, &v) {
			return true
		}
		if err := p.PlayCart(v.Page, v.Key); err != nil {
			fail(err)
			return true
		}
		writeJSON(w, p.Carts())
	case "POST /api/carts/stop":
		p.StopCarts()
		writeJSON(w, p.Carts())
	case "GET /api/mic":
		writeJSON(w, b.micView(p))
	case "POST /api/mic":
		var v struct {
			On     bool   `json:"on"`
			Test   bool   `json:"test"` // open, and not on the air
			Device string `json:"device"`
		}
		if !readJSON(w, r, &v) {
			return true
		}
		open := func() error { return p.SetMic(v.On, v.Device) }
		if v.Test {
			open = func() error { return p.TestMic(v.Device) }
		}
		if err := open(); err != nil {
			fail(err)
			return true
		}
		writeJSON(w, b.micView(p))
	case "POST /api/mic/mute":
		var v struct{ Muted bool }
		if !readJSON(w, r, &v) {
			return true
		}
		p.MuteMic(v.Muted)
		writeJSON(w, b.micView(p))
	case "POST /api/mic/levels":
		v := p.MicSettings() // what is left out stays
		if !readJSON(w, r, &v) {
			return true
		}
		if err := p.SetMicSettings(v); err != nil {
			fail(err)
			return true
		}
		writeJSON(w, b.micView(p))
	case "GET /api/clocks":
		writeJSON(w, p.Clocks())
	case "PUT /api/clocks":
		var v struct {
			Clocks []playout.Clock `json:"clocks"`
		}
		if !readJSON(w, r, &v) {
			return true
		}
		if err := p.SetClocks(v.Clocks); err != nil {
			fail(err)
			return true
		}
		writeJSON(w, p.Clocks())
	case "POST /api/auto/relay":
		var v struct {
			URL     string `json:"url"`
			Minutes int    `json:"minutes"`
			Now     bool   `json:"now"`
		}
		if !readJSON(w, r, &v) {
			return true
		}
		if err := p.Relay(v.URL, v.Minutes, v.Now); err != nil {
			fail(err)
			return true
		}
		writeJSON(w, p.Status())
	case "GET /api/relays":
		writeJSON(w, p.RelayStations())
	case "PUT /api/relays":
		var v playout.RelayStation
		if !readJSON(w, r, &v) {
			return true
		}
		if _, err := p.SaveRelayStation(v); err != nil {
			fail(err)
			return true
		}
		writeJSON(w, p.RelayStations())
	case "DELETE /api/relays":
		var v struct {
			ID string `json:"id"`
		}
		if !readJSON(w, r, &v) {
			return true
		}
		if err := p.DeleteRelayStation(v.ID); err != nil {
			fail(err)
			return true
		}
		writeJSON(w, p.RelayStations())
	case "GET /api/ident":
		writeJSON(w, p.Ident())
	case "PUT /api/ident":
		var v playout.Ident
		if !readJSON(w, r, &v) {
			return true
		}
		if err := p.SetIdent(v); err != nil {
			fail(err)
			return true
		}
		writeJSON(w, p.Ident())
	case "GET /api/time":
		writeJSON(w, p.TimeVoice())
	case "PUT /api/time":
		var v playout.TimeVoice
		if !readJSON(w, r, &v) {
			return true
		}
		if err := p.SetTimeVoice(v); err != nil {
			fail(err)
			return true
		}
		writeJSON(w, p.TimeVoice())
	case "GET /api/events":
		writeJSON(w, p.Events())
	case "PUT /api/events":
		var v struct {
			Events []playout.Event `json:"events"`
		}
		if !readJSON(w, r, &v) {
			return true
		}
		if v.Events == nil {
			v.Events = []playout.Event{}
		}
		if err := p.SetEvents(v.Events); err != nil {
			fail(err)
			return true
		}
		writeJSON(w, p.Events())
	default:
		return false
	}
	return true
}
