package booth

import (
	"net/http"
	"strings"

	"nodo/radioenc/playout"
)

// extraAPI answers the cart wall's, the microphone's, the events' and the broadcast log's routes.
func extraAPI(w http.ResponseWriter, r *http.Request, p *playout.Player, fail func(error)) bool {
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
		writeJSON(w, p.Mic())
	case "POST /api/mic":
		var v struct {
			On     bool   `json:"on"`
			Device string `json:"device"`
		}
		if !readJSON(w, r, &v) {
			return true
		}
		if err := p.SetMic(v.On, v.Device); err != nil {
			fail(err)
			return true
		}
		writeJSON(w, p.Mic())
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
