// Radio stations: the operator's list of radios for Nodo Play's «Radio» section. Each one is an audio stream at an
// address only this Nodo knows (Icecast, SHOUTcast, a plain HTTP stream or a .pls/.m3u that points to one); the TVs
// listen through this Nodo (radio_relay.go), so a viewer never sees the address.
package iptv

import (
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"nodo/agent/internal/httpx"
)

// RadioStation is one radio of the list.
type RadioStation struct {
	ID    int64  `json:"id"`
	Name  string `json:"name"`
	URL   string `json:"url"`            // the stream's address, never sent to the TVs
	Logo  string `json:"logo,omitempty"` // a gallery logo (/nodo/v1/logos/…) or an outside address, as a channel's
	Genre string `json:"genre,omitempty"`
	// Kids: the station is fit for kids mode; a TV in kids mode lists only these.
	Kids bool `json:"kids,omitempty"`
	// Packages are the packages that carry it; none means every subscriber.
	Packages []int64 `json:"packages"`
	Active   bool    `json:"active"`
	Pos      int     `json:"pos"` // its place in the list (lower first)
}

const radioStationsTable = `CREATE TABLE radio_stations (
	id INTEGER PRIMARY KEY,
	name TEXT NOT NULL,
	url TEXT NOT NULL,
	logo TEXT NOT NULL DEFAULT '',
	genre TEXT NOT NULL DEFAULT '',
	kids INTEGER NOT NULL DEFAULT 0,
	packages TEXT NOT NULL DEFAULT '',
	active INTEGER NOT NULL DEFAULT 1,
	pos INTEGER NOT NULL DEFAULT 0,
	created INTEGER NOT NULL,
	updated INTEGER NOT NULL
);`

const radioCols = `id, name, url, logo, genre, kids, packages, active, pos`

func scanRadio(sc interface{ Scan(...any) error }) (RadioStation, error) {
	var r RadioStation
	var kids, active int
	var pkgs string
	err := sc.Scan(&r.ID, &r.Name, &r.URL, &r.Logo, &r.Genre, &kids, &pkgs, &active, &r.Pos)
	r.Kids, r.Active = kids == 1, active == 1
	r.Packages = []int64{}
	for _, p := range strings.Split(pkgs, ",") {
		if id, err := strconv.ParseInt(p, 10, 64); err == nil && id > 0 {
			r.Packages = append(r.Packages, id)
		}
	}
	return r, err
}

// Radios lists the stations in their order.
func (s *Store) Radios() ([]RadioStation, error) {
	rows, err := s.db.Query(`SELECT ` + radioCols + ` FROM radio_stations ORDER BY pos, name, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []RadioStation{}
	for rows.Next() {
		r, err := scanRadio(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// Radio returns one station.
func (s *Store) Radio(id int64) (RadioStation, error) {
	r, err := scanRadio(s.db.QueryRow(`SELECT `+radioCols+` FROM radio_stations WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return r, ErrNotFound
	}
	return r, err
}

// validRadioURL checks a stream address: http or https, with a host.
func validRadioURL(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != "" && u.User == nil
}

// PutRadio adds a station (ID 0) or changes one.
func (s *Store) PutRadio(r RadioStation) (RadioStation, error) {
	r.Name, r.URL, r.Logo, r.Genre = clean(r.Name, 80), strings.TrimSpace(r.URL), clean(r.Logo, 500), clean(r.Genre, 40)
	switch {
	case r.Name == "":
		return r, fmt.Errorf("%w: the station needs a name", ErrInvalid)
	case len(r.URL) > 500 || !validRadioURL(r.URL):
		return r, fmt.Errorf("%w: the stream address is http:// or https:// with a server", ErrInvalid)
	case r.Pos < 0 || r.Pos > 100000:
		return r, fmt.Errorf("%w: bad position", ErrInvalid)
	}
	var pkgs []string
	seen := map[int64]bool{}
	for _, p := range r.Packages {
		if p <= 0 || seen[p] {
			continue
		}
		if _, err := s.Package(p); err != nil {
			return r, fmt.Errorf("%w: package %d does not exist", ErrInvalid, p)
		}
		seen[p] = true
		pkgs = append(pkgs, strconv.FormatInt(p, 10))
	}
	now := s.now().Unix()
	b := func(v bool) int {
		if v {
			return 1
		}
		return 0
	}
	if r.ID == 0 {
		res, err := s.db.Exec(`INSERT INTO radio_stations (name, url, logo, genre, kids, packages, active, pos, created, updated)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, r.Name, r.URL, r.Logo, r.Genre, b(r.Kids), strings.Join(pkgs, ","), b(r.Active), r.Pos, now, now)
		if err != nil {
			return r, err
		}
		if r.ID, err = res.LastInsertId(); err != nil {
			return r, err
		}
		return s.Radio(r.ID)
	}
	res, err := s.db.Exec(`UPDATE radio_stations SET name = ?, url = ?, logo = ?, genre = ?, kids = ?, packages = ?, active = ?, pos = ?, updated = ?
		WHERE id = ?`, r.Name, r.URL, r.Logo, r.Genre, b(r.Kids), strings.Join(pkgs, ","), b(r.Active), r.Pos, now, r.ID)
	if err != nil {
		return r, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return r, ErrNotFound
	}
	return s.Radio(r.ID)
}

// DeleteRadio removes a station.
func (s *Store) DeleteRadio(id int64) error {
	res, err := s.db.Exec(`DELETE FROM radio_stations WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// For says whether a subscriber hears the station: an active one, in the subscriber's package or in every one.
func (r RadioStation) For(sub Subscriber) bool {
	if !r.Active {
		return false
	}
	if len(r.Packages) == 0 {
		return true
	}
	for _, p := range r.Packages {
		if p == sub.PackageID {
			return true
		}
	}
	return false
}

// ---- the panel ----

func (m *Module) radioRoutes(mux *http.ServeMux, op, tech func(http.HandlerFunc) http.HandlerFunc) {
	mux.HandleFunc("GET /api/v1/iptv/radios", tech(m.listRadios))
	mux.HandleFunc("POST /api/v1/iptv/radios", op(m.putRadio))
	mux.HandleFunc("PUT /api/v1/iptv/radios/{id}", op(m.putRadio))
	mux.HandleFunc("DELETE /api/v1/iptv/radios/{id}", op(m.deleteRadio))
	mux.HandleFunc("POST /api/v1/iptv/radios/{id}/probe", op(m.probeRadio))
}

func (m *Module) listRadios(w http.ResponseWriter, _ *http.Request) {
	v, err := m.store.Radios()
	if err != nil {
		fail(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, v)
}

func (m *Module) putRadio(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var st RadioStation
	if !httpx.DecodeBodyMax(w, r, &st, 16<<10) {
		return
	}
	st.ID = id
	st, err := m.store.PutRadio(st)
	if err != nil {
		fail(w, err)
		return
	}
	m.radio.forget(st.ID) // the address may have changed: resolve it again
	httpx.WriteJSON(w, http.StatusOK, st)
}

func (m *Module) deleteRadio(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if err := m.store.DeleteRadio(id); err != nil {
		fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// probeRadio tries the station from this Nodo, as a TV would hear it: whether it answers and in what format.
func (m *Module) probeRadio(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	st, err := m.store.Radio(id)
	if err != nil {
		fail(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, m.probeStream(r.Context(), st.URL))
}

// ---- the TV ----

// TVRadio is what a device gets of a station: its name, picture and the address to hear it through this Nodo.
type TVRadio struct {
	ID    int64  `json:"id"`
	Key   string `json:"key"` // stable, for the last station heard
	Name  string `json:"name"`
	Logo  string `json:"logo,omitempty"`
	Genre string `json:"genre,omitempty"`
	Kids  bool   `json:"kids,omitempty"`
	URL   string `json:"url"`
}

// deviceRadios answers GET /nodo/v1/radios: the stations the device's subscriber hears. An account that cannot watch
// (cut, expired, a device not enabled) gets an empty list, and the TV hides the section.
func (m *Module) deviceRadios(w http.ResponseWriter, r *http.Request) {
	d, ok := m.device(w, r, bearer(r))
	if !ok {
		return
	}
	out := struct {
		Radios []TVRadio `json:"radios"`
	}{Radios: []TVRadio{}}
	if d.State == DevEnabled {
		if sub, err := m.store.Subscriber(d.SubscriberID); err == nil && m.store.CanWatch(sub) && m.onSite(sub, r) {
			list, err := m.store.Radios()
			if err != nil {
				problem(w, http.StatusInternalServerError, "error", "server error")
				return
			}
			ticket, err := m.streamTicket(d.ID)
			if err != nil {
				problem(w, http.StatusInternalServerError, "error", "server error")
				return
			}
			base := publicOrigin(r) + deviceAPI + "/radio/" + ticket + "/"
			mono := m.config().MonoLogos
			for _, st := range list {
				if !st.For(sub) {
					continue
				}
				id := strconv.FormatInt(st.ID, 10)
				out.Radios = append(out.Radios, TVRadio{ID: st.ID, Key: "radio:" + id, Name: st.Name, Logo: logoURL(r, st.Logo, mono),
					Genre: st.Genre, Kids: st.Kids, URL: base + id})
			}
		}
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, out)
}
