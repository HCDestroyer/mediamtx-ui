package nodosvc

import (
	"encoding/json"
	"net/http"
	"regexp"
)

// The packaged Nodo TV apps of LG and Samsung can open an Xtream server without a Nodo: they ask here for the servers
// of the catalog marked for the apps (name and logo only), and, once the viewer picks one, for its address. The
// address is never shown on the TV; the app needs it to reach the server itself. Each connection counts as a session
// of that server in the use, under the license "apps" and the app's kind.

const (
	// AppsLicense is the name the apps' use is kept under.
	AppsLicense = "apps"
	// appsPerMinute is what one address may ask: a TV asks for the list and connects once in a while.
	appsPerMinute = 30
)

var appKindRe = regexp.MustCompile(`^(webos|tizen)$`)

type appServer struct {
	ID   string `json:"id"`
	Name string `json:"nombre"`
	Logo string `json:"logo,omitempty"`
}

func (m *Module) appsRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/apps/servers", m.appsGate(m.appsList))
	mux.HandleFunc("GET /api/v1/apps/connect", m.appsGate(m.appsConnect))
}

// appsGate lets any page ask (a packaged app's origin is "null") and holds back an address that asks too often.
func (m *Module) appsGate(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Cache-Control", "no-store")
		m.mu.Lock()
		ok, wait := m.hit("apps:"+clientIP(r), appsPerMinute, m.now())
		m.mu.Unlock()
		if !ok {
			tooMany(w, wait)
			return
		}
		next(w, r)
	}
}

// appEntry is a catalog server the apps may open. The caller holds mu.
func (m *Module) appEntry(id string) (Entry, bool) {
	e, ok := m.entry(id)
	return e, ok && e.Apps && !e.Blocked
}

func (m *Module) appsList(w http.ResponseWriter, r *http.Request) {
	m.mu.Lock()
	base := m.base(r)
	list := []appServer{}
	for _, e := range m.st.Catalog {
		if !e.Apps || e.Blocked {
			continue
		}
		s := appServer{ID: e.ID, Name: e.Name}
		if e.Logo != "" {
			s.Logo = base + "/api/v1/relay/logos/" + e.ID
		}
		list = append(list, s)
	}
	m.mu.Unlock()
	writeAppsJSON(w, http.StatusOK, map[string]any{"servidores": list})
}

func (m *Module) appsConnect(w http.ResponseWriter, r *http.Request) {
	id, kind := r.URL.Query().Get("id"), r.URL.Query().Get("app")
	if !appKindRe.MatchString(kind) {
		kind = "tv"
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	e, ok := m.appEntry(id)
	if !idRe.MatchString(id) || !ok {
		writeAppsJSON(w, http.StatusNotFound, map[string]string{"code": "servidor_no_disponible", "mensaje": "Ese servidor ya no está disponible."})
		return
	}
	m.addAppUse(id, kind)
	if err := m.save(); err != nil {
		m.log.Warn("could not save the apps' use", "error", err)
	}
	writeAppsJSON(w, http.StatusOK, map[string]string{"id": e.ID, "nombre": e.Name, "url": e.Server})
}

// addAppUse counts a connection of an app to a server today. The caller holds mu.
func (m *Module) addAppUse(server, kind string) {
	day := m.now().Format("2006-01-02")
	for i := range m.st.Usage {
		u := &m.st.Usage[i]
		if u.Day == day && u.License == AppsLicense && u.Nodo == kind && u.Server == server {
			u.Sessions++
			return
		}
	}
	m.st.Usage = append(m.st.Usage, Usage{Day: day, License: AppsLicense, Nodo: kind, Server: server, Sessions: 1})
}

func writeAppsJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
