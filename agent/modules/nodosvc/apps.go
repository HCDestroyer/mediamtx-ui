package nodosvc

import (
	"encoding/json"
	"net"
	"net/http"
	"regexp"
	"strings"
	"time"
)

// The packaged Nodo TV apps of LG and Samsung can open an Xtream server without a Nodo. The viewer types the server's
// address (an IP or a domain, with its port); the app asks here whether that server is enabled for the apps, and only
// then signs in. Nothing lists the catalog: an address that is not enabled only learns that. Each server the apps
// open counts as a session in the use, under the license "apps" and the app's kind.

const (
	// AppsLicense is the name the apps' use is kept under.
	AppsLicense = "apps"
	// appsPerMinute is what one address may ask: a TV checks its server when it starts or the viewer types one.
	appsPerMinute = 30
	// saveDelay gathers the apps' connections into one write: many TVs turning on at once write the state once.
	saveDelay = 30 * time.Second
)

var appKindRe = regexp.MustCompile(`^(webos|tizen|windows)$`)

func (m *Module) appsRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/apps/check", m.appsGate(m.appsCheck))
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

// hostPort splits a cleaned server address; port is the scheme's own when the address names none.
func hostPort(server string) (host, port string, named bool) {
	scheme, rest, _ := strings.Cut(server, "://")
	if h, p, err := net.SplitHostPort(rest); err == nil {
		return strings.Trim(h, "[]"), p, true
	}
	if scheme == "https" {
		return strings.Trim(rest, "[]"), "443", false
	}
	return strings.Trim(rest, "[]"), "80", false
}

// appServer finds the enabled server an address names: the same host and port, or, when the viewer typed no port,
// the only enabled server on that host. The caller holds mu.
func (m *Module) appServer(raw string) (Entry, bool) {
	server, err := cleanServer(raw)
	if err != nil {
		return Entry{}, false
	}
	host, port, named := hostPort(server)
	var same []Entry
	for _, e := range m.st.Catalog {
		if !e.Apps || e.Blocked {
			continue
		}
		h, p, _ := hostPort(e.Server)
		if h != host {
			continue
		}
		if p == port {
			return e, true
		}
		same = append(same, e)
	}
	if !named && len(same) == 1 {
		return same[0], true
	}
	return Entry{}, false
}

// appsCheck answers whether the server typed in an app is enabled; if it is, with its name and its address as the
// catalog has it (scheme and port included), which the app then uses.
func (m *Module) appsCheck(w http.ResponseWriter, r *http.Request) {
	raw, kind := r.URL.Query().Get("server"), r.URL.Query().Get("app")
	if !appKindRe.MatchString(kind) {
		kind = "tv"
	}
	if len(raw) > 300 {
		raw = ""
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	e, ok := m.appServer(raw)
	if !ok {
		writeAppsJSON(w, http.StatusOK, map[string]any{"disponible": false, "code": "sin_licencia",
			"mensaje": "Ese servidor no tiene una licencia activa de Nodo. Consulte a su proveedor."})
		return
	}
	m.addAppUse(e.ID, kind)
	m.saveSoon()
	writeAppsJSON(w, http.StatusOK, map[string]any{"disponible": true, "id": e.ID, "nombre": e.Name, "url": e.Server})
}

// adminAppsCheck tells the operator what an app would find for an address, without counting any use: for support,
// when a viewer says the app does not let them in.
func (m *Module) adminAppsCheck(w http.ResponseWriter, r *http.Request) {
	raw := r.URL.Query().Get("server")
	m.mu.Lock()
	e, ok := m.appServer(raw)
	m.mu.Unlock()
	out := map[string]any{"disponible": ok}
	if ok {
		out["id"], out["nombre"], out["url"] = e.ID, e.Name, e.Server
	}
	writeAppsJSON(w, http.StatusOK, out)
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
