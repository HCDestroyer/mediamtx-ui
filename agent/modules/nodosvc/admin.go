package nodosvc

import (
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"nodo/agent/internal/httpx"
	"nodo/agent/internal/module"
)

// Routes adds the public API the Nodo call and the panel's API, for administrators only: the catalog, the licenses,
// the Nodo seen and the use are the business.
func (m *Module) Routes(r module.Router) {
	m.publicRoutes(r.Mux)
	m.appsRoutes(r.Mux)
	const base = "/api/v1/service"
	r.Mux.HandleFunc("GET "+base+"/settings", r.Admin(m.getSettings))
	r.Mux.HandleFunc("PUT "+base+"/settings", r.Admin(m.putSettings))
	r.Mux.HandleFunc("GET "+base+"/catalog", r.Admin(m.listCatalog))
	r.Mux.HandleFunc("POST "+base+"/catalog", r.Admin(m.postEntry))
	r.Mux.HandleFunc("PUT "+base+"/catalog/{id}", r.Admin(m.putEntry))
	r.Mux.HandleFunc("DELETE "+base+"/catalog/{id}", r.Admin(m.deleteEntry))
	r.Mux.HandleFunc("PUT "+base+"/catalog/{id}/logo", r.Admin(m.putLogo))
	r.Mux.HandleFunc("DELETE "+base+"/catalog/{id}/logo", r.Admin(m.deleteLogo))
	r.Mux.HandleFunc("GET "+base+"/catalog/{id}/logo", r.Admin(m.publicLogo))
	r.Mux.HandleFunc("GET "+base+"/licenses", r.Admin(m.listLicenses))
	r.Mux.HandleFunc("POST "+base+"/licenses", r.Admin(m.postLicense))
	r.Mux.HandleFunc("PUT "+base+"/licenses/{id}", r.Admin(m.putLicense))
	r.Mux.HandleFunc("DELETE "+base+"/licenses/{id}", r.Admin(m.deleteLicense))
	r.Mux.HandleFunc("POST "+base+"/licenses/{id}/rotate", r.Admin(m.rotateLicense))
	r.Mux.HandleFunc("GET "+base+"/nodos", r.Admin(m.listSeen))
	r.Mux.HandleFunc("DELETE "+base+"/nodos/{license}/{nodo}", r.Admin(m.forgetSeen))
	r.Mux.HandleFunc("GET "+base+"/usage", r.Admin(m.listUsage))
	r.Mux.HandleFunc("GET "+base+"/apps/check", r.Admin(m.adminAppsCheck))
}

func fail(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, ErrInvalid):
		httpx.WriteError(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, ErrNotFound):
		httpx.WriteError(w, http.StatusNotFound, err.Error())
	default:
		httpx.WriteError(w, http.StatusInternalServerError, err.Error())
	}
}

// ---- settings ----

type settingsView struct {
	Settings
	PublicKey string `json:"publicKey"`
}

func (m *Module) getSettings(w http.ResponseWriter, _ *http.Request) {
	m.mu.Lock()
	defer m.mu.Unlock()
	httpx.WriteJSON(w, http.StatusOK, settingsView{Settings: m.st.Settings, PublicKey: m.PublicKey()})
}

func (m *Module) putSettings(w http.ResponseWriter, r *http.Request) {
	var s Settings
	if !httpx.DecodeBodyMax(w, r, &s, 4<<10) {
		return
	}
	s.PublicURL = strings.TrimRight(strings.TrimSpace(s.PublicURL), "/")
	if s.PublicURL != "" {
		u, err := cleanServer(s.PublicURL)
		if err != nil || !strings.HasPrefix(s.PublicURL, "http") {
			fail(w, fmt.Errorf("%w: the public address is https://<domain>", ErrInvalid))
			return
		}
		s.PublicURL = u
	}
	if s.AuthDays < 0 || s.AuthDays > 60 {
		fail(w, fmt.Errorf("%w: an authorization lasts 1 to 60 days", ErrInvalid))
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.st.Settings = s
	if err := m.save(); err != nil {
		fail(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, settingsView{Settings: s, PublicKey: m.PublicKey()})
}

// ---- catalog ----

// entryView is a catalog entry with how many licenses see it and how many Nodo have it authorized now.
type entryView struct {
	Entry
	Licenses int `json:"licenses"`
	Nodos    int `json:"nodos"`
}

func (m *Module) listCatalog(w http.ResponseWriter, _ *http.Request) {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := m.now().Unix()
	out := make([]entryView, 0, len(m.st.Catalog))
	for _, e := range m.st.Catalog {
		v := entryView{Entry: e}
		for _, l := range m.st.Licenses {
			if visible(l, e) {
				v.Licenses++
			}
		}
		for _, s := range m.st.Seen {
			if s.Servers[e.ID] > now {
				v.Nodos++
			}
		}
		out = append(out, v)
	}
	sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name) })
	httpx.WriteJSON(w, http.StatusOK, out)
}

type entryInput struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Server  string `json:"server"`
	Blocked bool   `json:"blocked"`
	Apps    bool   `json:"apps"`
}

func (m *Module) cleanEntry(in entryInput) (Entry, error) {
	e := Entry{ID: strings.TrimSpace(in.ID), Name: cleanText(in.Name, 80), Blocked: in.Blocked, Apps: in.Apps}
	if e.Name == "" {
		return e, fmt.Errorf("%w: the name is missing", ErrInvalid)
	}
	srv, err := cleanServer(in.Server)
	if err != nil {
		return e, err
	}
	e.Server = srv
	return e, nil
}

func (m *Module) postEntry(w http.ResponseWriter, r *http.Request) {
	var in entryInput
	if !httpx.DecodeBodyMax(w, r, &in, 4<<10) {
		return
	}
	e, err := m.cleanEntry(in)
	if err != nil {
		fail(w, err)
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if e.ID == "" {
		e.ID = randomID(4)
	}
	if !idRe.MatchString(e.ID) {
		fail(w, fmt.Errorf("%w: the id is 1 to 40 letters, digits, - or _", ErrInvalid))
		return
	}
	if _, dup := m.entry(e.ID); dup {
		fail(w, fmt.Errorf("%w: there is already a server %s", ErrInvalid, e.ID))
		return
	}
	for _, o := range m.st.Catalog {
		if o.Server == e.Server {
			fail(w, fmt.Errorf("%w: %s is already in the catalog as %s", ErrInvalid, e.Server, o.Name))
			return
		}
	}
	e.Created = m.now().Unix()
	m.st.Catalog = append(m.st.Catalog, e)
	if err := m.save(); err != nil {
		fail(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, e)
}

func (m *Module) putEntry(w http.ResponseWriter, r *http.Request) {
	var in entryInput
	if !httpx.DecodeBodyMax(w, r, &in, 4<<10) {
		return
	}
	e, err := m.cleanEntry(in)
	if err != nil {
		fail(w, err)
		return
	}
	id := r.PathValue("id")
	m.mu.Lock()
	defer m.mu.Unlock()
	i := slices.IndexFunc(m.st.Catalog, func(x Entry) bool { return x.ID == id })
	if i < 0 {
		fail(w, fmt.Errorf("%w: server %s", ErrNotFound, id))
		return
	}
	for _, o := range m.st.Catalog {
		if o.ID != id && o.Server == e.Server {
			fail(w, fmt.Errorf("%w: %s is already in the catalog as %s", ErrInvalid, e.Server, o.Name))
			return
		}
	}
	old := m.st.Catalog[i]
	old.Name, old.Server, old.Blocked, old.Apps = e.Name, e.Server, e.Blocked, e.Apps
	m.st.Catalog[i] = old
	if err := m.save(); err != nil {
		fail(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, old)
}

// deleteEntry takes a server out of the catalog: the Nodo that have it lose it at their next daily check.
func (m *Module) deleteEntry(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	m.mu.Lock()
	defer m.mu.Unlock()
	i := slices.IndexFunc(m.st.Catalog, func(x Entry) bool { return x.ID == id })
	if i < 0 {
		fail(w, fmt.Errorf("%w: server %s", ErrNotFound, id))
		return
	}
	m.st.Catalog = slices.Delete(m.st.Catalog, i, i+1)
	for j := range m.st.Licenses {
		m.st.Licenses[j].Servers = slices.DeleteFunc(m.st.Licenses[j].Servers, func(s string) bool { return s == id })
	}
	_ = os.Remove(filepath.Join(m.dir, logoDir, id))
	if err := m.save(); err != nil {
		fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// putLogo takes the image in base64, {"data": "..."} (PNG, JPEG, WebP, GIF or SVG, up to 128 KiB).
func (m *Module) putLogo(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var in struct {
		Data string `json:"data"`
	}
	if !httpx.DecodeBodyMax(w, r, &in, logoMax*2) {
		return
	}
	data, err := base64.StdEncoding.DecodeString(in.Data)
	if err != nil || len(data) == 0 || len(data) > logoMax {
		fail(w, fmt.Errorf("%w: the logo is an image of up to 128 KiB", ErrInvalid))
		return
	}
	mime := http.DetectContentType(data)
	if strings.Contains(string(data[:min(len(data), 512)]), "<svg") {
		mime = "image/svg+xml"
	}
	if !strings.HasPrefix(mime, "image/") {
		fail(w, fmt.Errorf("%w: the logo is not an image", ErrInvalid))
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	i := slices.IndexFunc(m.st.Catalog, func(x Entry) bool { return x.ID == id })
	if i < 0 {
		fail(w, fmt.Errorf("%w: server %s", ErrNotFound, id))
		return
	}
	dir := filepath.Join(m.dir, logoDir)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		fail(w, err)
		return
	}
	if err := os.WriteFile(filepath.Join(dir, id), data, 0o600); err != nil {
		fail(w, err)
		return
	}
	m.st.Catalog[i].Logo = mime
	if err := m.save(); err != nil {
		fail(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, m.st.Catalog[i])
}

func (m *Module) deleteLogo(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	m.mu.Lock()
	defer m.mu.Unlock()
	i := slices.IndexFunc(m.st.Catalog, func(x Entry) bool { return x.ID == id })
	if i < 0 {
		fail(w, fmt.Errorf("%w: server %s", ErrNotFound, id))
		return
	}
	_ = os.Remove(filepath.Join(m.dir, logoDir, id))
	m.st.Catalog[i].Logo = ""
	if err := m.save(); err != nil {
		fail(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, m.st.Catalog[i])
}

// ---- licenses ----

// licenseView is a license without its hash, with its Nodo; Key only right after it is made or rotated.
type licenseView struct {
	License
	Hash  string `json:"hash,omitempty"`
	Key   string `json:"key,omitempty"`
	Nodos int    `json:"nodos"`
}

func (m *Module) view(l License, key string) licenseView {
	return licenseView{License: l, Key: key, Nodos: m.nodosOf(l.ID)}
}

func (m *Module) listLicenses(w http.ResponseWriter, _ *http.Request) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]licenseView, 0, len(m.st.Licenses))
	for _, l := range m.st.Licenses {
		out = append(out, m.view(l, ""))
	}
	sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i].Client) < strings.ToLower(out[j].Client) })
	httpx.WriteJSON(w, http.StatusOK, out)
}

type licenseInput struct {
	Client     string       `json:"client"`
	Servers    []string     `json:"servers"`
	MaxServers int          `json:"maxServers"`
	MaxNodos   int          `json:"maxNodos"`
	Until      int64        `json:"until"`
	Suspended  bool         `json:"suspended"`
	Note       string       `json:"note"`
	Radio      *RadioPlan   `json:"radio"`
	Bonding    *BondingPlan `json:"bonding"`
}

func (m *Module) applyLicense(l *License, in licenseInput) error {
	l.Client, l.Note = cleanText(in.Client, 80), cleanText(in.Note, 200)
	if l.Client == "" {
		return fmt.Errorf("%w: the client is missing", ErrInvalid)
	}
	if in.MaxServers < 0 || in.MaxServers > 1000 || in.MaxNodos < 0 || in.MaxNodos > 10000 || in.Until < 0 {
		return fmt.Errorf("%w: limits out of range", ErrInvalid)
	}
	servers := []string{}
	for _, id := range in.Servers {
		if _, ok := m.entry(id); !ok {
			return fmt.Errorf("%w: server %s is not in the catalog", ErrInvalid, id)
		}
		if !slices.Contains(servers, id) {
			servers = append(servers, id)
		}
	}
	l.Servers, l.MaxServers, l.MaxNodos, l.Until, l.Suspended = servers, in.MaxServers, in.MaxNodos, in.Until, in.Suspended
	l.Radio = nil
	if r := in.Radio; r != nil {
		if r.Stations < 0 || r.Stations > 10000 || r.Listeners < 0 || r.Listeners > 10000000 || r.Outputs < 0 || r.Outputs > 10000 {
			return fmt.Errorf("%w: radio limits out of range", ErrInvalid)
		}
		p := *r
		l.Radio = &p
	}
	l.Bonding = nil
	if b := in.Bonding; b != nil {
		if b.Streams < 0 || b.Streams > 10000 {
			return fmt.Errorf("%w: bonding limits out of range", ErrInvalid)
		}
		p := *b
		l.Bonding = &p
	}
	return nil
}

func (m *Module) postLicense(w http.ResponseWriter, r *http.Request) {
	var in licenseInput
	if !httpx.DecodeBodyMax(w, r, &in, 16<<10) {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	key := newLicenseKey()
	l := License{ID: randomID(4), Hash: hashKey(key), Hint: key[len(key)-4:], Created: m.now().Unix()}
	if err := m.applyLicense(&l, in); err != nil {
		fail(w, err)
		return
	}
	m.st.Licenses = append(m.st.Licenses, l)
	if err := m.save(); err != nil {
		fail(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, m.view(l, key))
}

func (m *Module) licenseIndex(id string) int {
	return slices.IndexFunc(m.st.Licenses, func(x License) bool { return x.ID == id })
}

func (m *Module) putLicense(w http.ResponseWriter, r *http.Request) {
	var in licenseInput
	if !httpx.DecodeBodyMax(w, r, &in, 16<<10) {
		return
	}
	id := r.PathValue("id")
	m.mu.Lock()
	defer m.mu.Unlock()
	i := m.licenseIndex(id)
	if i < 0 {
		fail(w, fmt.Errorf("%w: license %s", ErrNotFound, id))
		return
	}
	l := m.st.Licenses[i]
	if err := m.applyLicense(&l, in); err != nil {
		fail(w, err)
		return
	}
	m.st.Licenses[i] = l
	if err := m.save(); err != nil {
		fail(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, m.view(l, ""))
}

// rotateLicense gives the license a new key: the old one stops answering at once (the Nodo keep what is authorized
// until it expires, and need the new key in their panel).
func (m *Module) rotateLicense(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	m.mu.Lock()
	defer m.mu.Unlock()
	i := m.licenseIndex(id)
	if i < 0 {
		fail(w, fmt.Errorf("%w: license %s", ErrNotFound, id))
		return
	}
	key := newLicenseKey()
	m.st.Licenses[i].Hash, m.st.Licenses[i].Hint = hashKey(key), key[len(key)-4:]
	if err := m.save(); err != nil {
		fail(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, m.view(m.st.Licenses[i], key))
}

func (m *Module) deleteLicense(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	m.mu.Lock()
	defer m.mu.Unlock()
	i := m.licenseIndex(id)
	if i < 0 {
		fail(w, fmt.Errorf("%w: license %s", ErrNotFound, id))
		return
	}
	m.st.Licenses = slices.Delete(m.st.Licenses, i, i+1)
	m.st.Seen = slices.DeleteFunc(m.st.Seen, func(s Seen) bool { return s.License == id })
	if err := m.save(); err != nil {
		fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ---- Nodo and use ----

func (m *Module) listSeen(w http.ResponseWriter, _ *http.Request) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := append([]Seen{}, m.st.Seen...) // [] when empty, never null: the panel reads a list
	sort.Slice(out, func(i, j int) bool { return out[i].Last > out[j].Last })
	httpx.WriteJSON(w, http.StatusOK, out)
}

// forgetSeen frees a license's place for a Nodo that will not come back (a replaced server).
func (m *Module) forgetSeen(w http.ResponseWriter, r *http.Request) {
	lic, nodo := r.PathValue("license"), r.PathValue("nodo")
	m.mu.Lock()
	defer m.mu.Unlock()
	i, ok := m.seen(lic, nodo)
	if !ok {
		fail(w, fmt.Errorf("%w: Nodo %s", ErrNotFound, nodo))
		return
	}
	m.st.Seen = slices.Delete(m.st.Seen, i, i+1)
	if err := m.save(); err != nil {
		fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// listUsage is the use of the last ?days= days (default 31), by day, license, Nodo and server.
func (m *Module) listUsage(w http.ResponseWriter, r *http.Request) {
	days := 31
	if v := r.URL.Query().Get("days"); v != "" {
		if _, err := fmt.Sscanf(v, "%d", &days); err != nil || days < 1 || days > usageDays {
			fail(w, fmt.Errorf("%w: days is 1 to %d", ErrInvalid, usageDays))
			return
		}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	from := m.now().AddDate(0, 0, -(days - 1)).Format("2006-01-02")
	out := []Usage{}
	for _, u := range m.st.Usage {
		if u.Day >= from {
			out = append(out, u)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Day > out[j].Day })
	httpx.WriteJSON(w, http.StatusOK, out)
}
