package booth

import (
	"context"
	"net/http"
	"strings"

	"nodo/radioenc/engine"
)

// What a phone of the remote control may do: drive the air. The stations' passwords, the outputs, the network, the
// copies and the program itself stay on the computer.

// phoneRoutes are the paths a phone may use, with "*" at the end for everything under one.
var phoneRoutes = map[string][]string{
	"GET": {"/api/state", "/api/settings", "/api/devices", "/api/monitor", "/api/talk", "/api/auto*", "/api/library*", "/api/carts", "/api/mic",
		"/api/events", "/api/clocks", "/api/ident", "/api/time", "/api/lists*", "/api/ads*", "/api/relays"},
	"POST": {"/api/onair", "/api/title", "/api/talk", "/api/talk/audio", "/api/auto*", "/api/carts*", "/api/mic", "/api/mic/mute", "/api/mic/levels", "/api/lists*", "/api/ads*",
		"/api/library/scan", "/api/library/categories"},
	"PUT": {"/api/monitor", "/api/auto*", "/api/carts", "/api/library/marks", "/api/library/category", "/api/events", "/api/clocks", "/api/ident", "/api/time", "/api/lists",
		"/api/ads", "/api/relays"},
	"DELETE": {"/api/talk", "/api/auto*", "/api/lists", "/api/relays", "/api/library/categories"},
}

func phoneMay(method, path string) bool {
	for _, p := range phoneRoutes[method] {
		if under, ok := strings.CutSuffix(p, "*"); ok && (path == under || strings.HasPrefix(path, under+"/")) || path == p {
			return true
		}
	}
	return false
}

// phoneSigned is the phone whose token a request carries.
func (s *Server) phoneSigned(r *http.Request) *Phone {
	c, err := r.Cookie(cookieName)
	if err != nil {
		return nil
	}
	return s.b.phoneOf(c.Value)
}

func (s *Server) serveFromPhone(w http.ResponseWriter, r *http.Request) {
	if !strings.HasPrefix(r.URL.Path, "/api/") {
		http.FileServerFS(s.ui).ServeHTTP(w, r)
		return
	}
	if s.pairAPI(w, r) {
		return
	}
	p := s.phoneSigned(r)
	if p == nil {
		http.Error(w, "this phone is not paired", http.StatusUnauthorized)
		return
	}
	switch {
	case r.Method == http.MethodGet && r.URL.Path == "/api/settings":
		set := s.b.Settings()
		outs := make([]engine.Output, len(set.Outputs))
		for i, o := range set.Outputs {
			o.URL = o.Redacted()
			outs[i] = o
		}
		writeJSON(w, Settings{Config: engine.Config{Input: set.Input, Station: set.Station, Outputs: outs, Process: set.Process}, Title: set.Title, TitleFixed: set.TitleFixed})
	case r.Method == http.MethodPost && r.URL.Path == "/api/input/auto": // the one setting it changes: put the automation on the air
		set := s.b.Settings()
		set.Input = AutoInput
		if err := s.b.Apply(set); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		writeJSON(w, map[string]bool{"ok": true})
	case phoneMay(r.Method, r.URL.Path):
		s.api(w, r.WithContext(context.WithValue(r.Context(), phoneKey{}, p)))
	default:
		http.Error(w, "that is done on the computer", http.StatusForbidden)
	}
}
