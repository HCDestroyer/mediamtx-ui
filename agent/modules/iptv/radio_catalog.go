package iptv

import (
	"strconv"
	"strings"
)

// Radio stations in the catalog file. A station goes with its address (the operator's to give: another node of
// the same operator plays the same stations), its packages by the file's package ids, which an import turns into
// the packages of the same name here. A file of a node from before the radios has no "radios": it leaves the
// stations here alone, even in replace mode.

// CatalogRadio is a station of the file.
type CatalogRadio struct {
	Name     string  `json:"name"`
	URL      string  `json:"url"`
	Logo     string  `json:"logo,omitempty"`
	Genre    string  `json:"genre,omitempty"`
	Kids     bool    `json:"kids,omitempty"`
	Packages []int64 `json:"packages"`
	Active   bool    `json:"active"`
	Pos      int     `json:"pos"`
}

func (s *Store) exportRadios(doc *CatalogDocument) error {
	list, err := s.Radios()
	if err != nil {
		return err
	}
	doc.Radios = make([]CatalogRadio, 0, len(list))
	for _, r := range list {
		doc.Radios = append(doc.Radios, CatalogRadio{Name: r.Name, URL: r.URL, Logo: r.Logo, Genre: r.Genre, Kids: r.Kids,
			Packages: r.Packages, Active: r.Active, Pos: r.Pos})
	}
	return nil
}

// radios applies the file's stations: one with the same address, or else the same name, is changed; the others
// are added. In replace mode the stations the file does not name go.
func (im *catalogImport) radios(doc CatalogDocument) error {
	if doc.Radios == nil {
		return nil
	}
	fileNames := map[int64]string{}
	for _, p := range doc.Packages {
		fileNames[p.ID] = strings.ToLower(clean(p.Name, 80))
	}
	pkgs, err := im.names(`SELECT id, name FROM packages`)
	if err != nil {
		return err
	}
	here := map[string]int64{}
	for id, name := range pkgs {
		here[strings.ToLower(name)] = id
	}
	type local struct {
		id                           int64
		name, url, logo, genre, pkgs string
		kids, active, pos            int
	}
	var stations []local
	rows, err := im.tx.Query(`SELECT id, name, url, logo, genre, kids, packages, active, pos FROM radio_stations`)
	if err != nil {
		return err
	}
	for rows.Next() {
		var l local
		if err := rows.Scan(&l.id, &l.name, &l.url, &l.logo, &l.genre, &l.kids, &l.pkgs, &l.active, &l.pos); err != nil {
			rows.Close()
			return err
		}
		stations = append(stations, l)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	keep := map[int64]bool{}
	b := func(v bool) int {
		if v {
			return 1
		}
		return 0
	}
	for _, r := range doc.Radios {
		name, addr := clean(r.Name, 80), strings.TrimSpace(r.URL)
		if name == "" || len(addr) > 500 || !validRadioURL(addr) || r.Pos < 0 || r.Pos > 100000 {
			im.rep.Radios.Skipped++
			im.rep.warn("radio %q: a name and an http(s) address are needed; left out", r.Name)
			continue
		}
		var ids []string
		for _, p := range r.Packages {
			if id, ok := here[fileNames[p]]; ok && fileNames[p] != "" {
				ids = append(ids, strconv.FormatInt(id, 10))
			}
		}
		if len(r.Packages) > 0 && len(ids) == 0 {
			// Without its packages it would reach every subscriber.
			im.rep.Radios.Skipped++
			im.rep.warn("radio %q: none of its packages is here; left out", r.Name)
			continue
		}
		want := local{name: name, url: addr, logo: clean(r.Logo, 500), genre: clean(r.Genre, 40), pkgs: strings.Join(ids, ","),
			kids: b(r.Kids), active: b(r.Active), pos: r.Pos}
		found := -1
		for i, l := range stations {
			if !keep[l.id] && l.url == addr {
				found = i
				break
			}
		}
		for i, l := range stations {
			if found < 0 && !keep[l.id] && strings.EqualFold(l.name, name) {
				found = i
			}
		}
		if found < 0 {
			res, err := im.tx.Exec(`INSERT INTO radio_stations (name, url, logo, genre, kids, packages, active, pos, created, updated)
				VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, want.name, want.url, want.logo, want.genre, want.kids, want.pkgs, want.active, want.pos, im.now, im.now)
			if err != nil {
				return err
			}
			id, _ := res.LastInsertId()
			keep[id] = true
			im.rep.Radios.Created++
			continue
		}
		l := stations[found]
		keep[l.id] = true
		want.id = l.id
		if l == want {
			im.rep.Radios.Unchanged++
			continue
		}
		if _, err := im.tx.Exec(`UPDATE radio_stations SET name = ?, url = ?, logo = ?, genre = ?, kids = ?, packages = ?, active = ?, pos = ?, updated = ?
			WHERE id = ?`, want.name, want.url, want.logo, want.genre, want.kids, want.pkgs, want.active, want.pos, im.now, l.id); err != nil {
			return err
		}
		im.rep.Radios.Updated++
	}
	if !im.opt.Replace {
		return nil
	}
	for _, l := range stations {
		if keep[l.id] {
			continue
		}
		if _, err := im.tx.Exec(`DELETE FROM radio_stations WHERE id = ?`, l.id); err != nil {
			return err
		}
		im.rep.Radios.Removed++
	}
	return nil
}
