package nodosvc

import (
	"encoding/json"
	"net/http"
	"regexp"
	"time"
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
	// saveDelay gathers the apps' connections into one write: many TVs turning on at once write the state once.
	saveDelay = 30 * time.Second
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
	m.saveSoon()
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

// saveSoon writes the state within saveDelay, once for everything counted meanwhile. The caller holds mu.
func (m *Module) saveSoon() {
	m.dirty = true
	if m.saveTimer != nil {
		return
	}
	m.saveTimer = time.AfterFunc(saveDelay, func() {
		m.mu.Lock()
		defer m.mu.Unlock()
		m.saveTimer = nil
		m.flush()
	})
}

// flush writes what is still pending. The caller holds mu.
func (m *Module) flush() {
	if !m.dirty {
		return
	}
	if err := m.save(); err != nil {
		m.log.Warn("could not save the apps' use", "error", err)
	}
}

// Close writes the use still pending when the agent stops.
func (m *Module) Close() {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.saveTimer != nil {
		m.saveTimer.Stop()
		m.saveTimer = nil
	}
	m.flush()
}

func writeAppsJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
