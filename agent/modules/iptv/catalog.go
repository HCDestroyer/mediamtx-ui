package iptv

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"nodo/agent/internal/audit"
	"nodo/agent/internal/httpx"
	"nodo/agent/internal/module"
)

// The catalog file moves the lineup between installations: categories, channels (stream id, category, guide id,
// logo), bouquets in order, the packages Nodo owns and the logo gallery with its pictures. It never carries
// subscribers, devices, collections, Argos data or secrets: what an operator would hand to another node.

// CatalogFormat names the file; CatalogVersion is its layout.
const (
	CatalogFormat  = "nodo-iptv-catalog"
	CatalogVersion = 1
)

// maxCatalogImport is room for a large gallery: every logo is up to maxLogo, a third more in base64.
const maxCatalogImport = 160 << 20

// CatalogDocument is the file.
type CatalogDocument struct {
	Format     string           `json:"format"`
	Version    int              `json:"version"`
	Exported   time.Time        `json:"exported"`
	Categories []Category       `json:"categories"`
	Channels   []CatalogChannel `json:"channels"`
	Bouquets   []Bouquet        `json:"bouquets"`
	Packages   []CatalogPackage `json:"packages"`
	Logos      []CatalogLogo    `json:"logos"`
}

// CatalogChannel is a channel's data with the service's name, to find the service on a node with other ids.
type CatalogChannel struct {
	ChannelMeta
	Name string `json:"name,omitempty"`
}

// CatalogPackage is a package as Nodo defines it: no Argos plan, company or version (Argos sends its own).
type CatalogPackage struct {
	ID           int64   `json:"id"`
	Name         string  `json:"name"`
	Screens      int     `json:"screens"`
	MaxDevices   int     `json:"maxDevices"`
	Active       bool    `json:"active"`
	Bouquets     []int64 `json:"bouquets"`
	StartChannel string  `json:"startChannel,omitempty"`
	StartAlways  bool    `json:"startAlways,omitempty"`
	Price        int64   `json:"price"`
}

// CatalogLogo is a picture of the gallery; Data goes as base64.
type CatalogLogo struct {
	Name string `json:"name"`
	Hash string `json:"hash"`
	Data []byte `json:"data"`
}

// CatalogOptions say how a file is applied.
type CatalogOptions struct {
	DryRun bool
	// Replace makes the catalog equal to the file: what is not in it goes (except what subscribers or Argos use).
	Replace bool
	// ByName pairs a channel whose service id does not exist here with the service of the most similar name.
	ByName bool
	// Packages applies the file's packages; off, the packages here stay as they are.
	Packages bool
}

// CatalogCounts is what happened to one kind of item.
type CatalogCounts struct {
	Created   int `json:"created"`
	Updated   int `json:"updated"`
	Unchanged int `json:"unchanged"`
	Skipped   int `json:"skipped"`
	Removed   int `json:"removed"`
}

// CatalogMatch is a channel of the file given to a service with another id, by its name.
type CatalogMatch struct {
	ServiceID   string `json:"serviceId"` // in the file
	Name        string `json:"name"`
	Service     string `json:"service"` // here
	ServiceName string `json:"serviceName"`
	Score       int    `json:"score"` // percent
}

// CatalogMissing is a channel of the file whose service is not here: left out.
type CatalogMissing struct {
	ServiceID string `json:"serviceId"`
	Name      string `json:"name"`
}

// CatalogReport is the answer of an import, the same for a dry run.
type CatalogReport struct {
	DryRun     bool             `json:"dryRun"`
	Mode       string           `json:"mode"`
	Categories CatalogCounts    `json:"categories"`
	Channels   CatalogCounts    `json:"channels"`
	Bouquets   CatalogCounts    `json:"bouquets"`
	Packages   CatalogCounts    `json:"packages"`
	Logos      CatalogCounts    `json:"logos"`
	Matched    []CatalogMatch   `json:"matched"`
	Missing    []CatalogMissing `json:"missing"`
	Warnings   []string         `json:"warnings"`
}

func (r *CatalogReport) warn(format string, args ...any) {
	if len(r.Warnings) < 500 {
		r.Warnings = append(r.Warnings, fmt.Sprintf(format, args...))
	}
}

// Check refuses a file that is not a catalog of a layout this node reads.
func (d CatalogDocument) Check() error {
	if d.Format != CatalogFormat {
		return fmt.Errorf("%w: this is not a Nodo IPTV catalog file", ErrInvalid)
	}
	if d.Version < 1 || d.Version > CatalogVersion {
		return fmt.Errorf("%w: catalog version %d is not supported (this node reads up to %d)", ErrInvalid, d.Version, CatalogVersion)
	}
	return nil
}

// ExportCatalog writes the catalog. services are the node's services (id → name); a channel of a service that no
// longer exists is left out. Nil services takes every channel.
func (s *Store) ExportCatalog(services map[string]string) (CatalogDocument, error) {
	doc := CatalogDocument{Format: CatalogFormat, Version: CatalogVersion, Exported: s.now().UTC().Truncate(time.Second),
		Channels: []CatalogChannel{}, Packages: []CatalogPackage{}, Logos: []CatalogLogo{}}
	var err error
	if doc.Categories, err = s.Categories(); err != nil {
		return doc, err
	}
	if doc.Bouquets, err = s.Bouquets(); err != nil {
		return doc, err
	}
	rows, err := s.db.Query(`SELECT service_id, stream_id, category_id, epg_id, logo FROM channels ORDER BY stream_id`)
	if err != nil {
		return doc, err
	}
	for rows.Next() {
		var c CatalogChannel
		if err := rows.Scan(&c.ServiceID, &c.StreamID, &c.CategoryID, &c.EPGID, &c.Logo); err != nil {
			rows.Close()
			return doc, err
		}
		if services != nil {
			name, ok := services[c.ServiceID]
			if !ok {
				continue
			}
			c.Name = name
		}
		doc.Channels = append(doc.Channels, c)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return doc, err
	}
	pkgs, err := s.Packages()
	if err != nil {
		return doc, err
	}
	for _, p := range pkgs {
		if p.ArgosPlan != "" {
			continue // Argos's: the other node's Argos sends its own
		}
		doc.Packages = append(doc.Packages, CatalogPackage{ID: p.ID, Name: p.Name, Screens: p.Screens, MaxDevices: p.MaxDevices,
			Active: p.Active, Bouquets: p.Bouquets, StartChannel: p.StartChannel, StartAlways: p.StartAlways, Price: p.Price})
	}
	lrows, err := s.db.Query(`SELECT name, hash, data FROM logos ORDER BY name COLLATE NOCASE, id`)
	if err != nil {
		return doc, err
	}
	defer lrows.Close()
	for lrows.Next() {
		var l CatalogLogo
		if err := lrows.Scan(&l.Name, &l.Hash, &l.Data); err != nil {
			return doc, err
		}
		doc.Logos = append(doc.Logos, l)
	}
	return doc, lrows.Err()
}

// pairChannels decides which service here each channel of the file goes to: the same id, or (byName) the service
// of the most similar name among those no other channel of the file has.
func pairChannels(doc CatalogDocument, services map[string]string, byName bool, rep *CatalogReport) map[string]string {
	to := map[string]string{}
	taken := map[string]bool{}
	var left []CatalogChannel
	seen := map[string]bool{}
	for _, c := range doc.Channels {
		if c.ServiceID == "" || seen[c.ServiceID] {
			continue
		}
		seen[c.ServiceID] = true
		if _, ok := services[c.ServiceID]; ok {
			to[c.ServiceID] = c.ServiceID
			taken[c.ServiceID] = true
			continue
		}
		left = append(left, c)
	}
	if byName && len(left) > 0 {
		free := map[string]string{}
		for id, name := range services {
			if !taken[id] {
				free[id] = name
			}
		}
		names := make([]string, len(left))
		for i, c := range left {
			names[i] = c.Name
			if names[i] == "" {
				names[i] = c.ServiceID
			}
		}
		for _, p := range matchSimilar(names, free) {
			c := left[p.stream]
			to[c.ServiceID] = p.service
			rep.Matched = append(rep.Matched, CatalogMatch{ServiceID: c.ServiceID, Name: names[p.stream], Service: p.service,
				ServiceName: services[p.service], Score: int(p.score*100 + 0.5)})
		}
	}
	for _, c := range left {
		if _, ok := to[c.ServiceID]; !ok {
			rep.Missing = append(rep.Missing, CatalogMissing{ServiceID: c.ServiceID, Name: c.Name})
		}
	}
	return to
}

// ImportCatalog applies a catalog file. Categories, bouquets and packages are matched by name (the ids here stay;
// a new one takes the file's id when it is free); channels go to their service, by id or by name. Everything runs
// in one transaction: a dry run rolls it back, so its report is exactly what applying would do.
func (s *Store) ImportCatalog(doc CatalogDocument, services map[string]string, opt CatalogOptions) (CatalogReport, error) {
	rep := CatalogReport{DryRun: opt.DryRun, Mode: "merge", Matched: []CatalogMatch{}, Missing: []CatalogMissing{}, Warnings: []string{}}
	if opt.Replace {
		rep.Mode = "replace"
	}
	if err := doc.Check(); err != nil {
		return rep, err
	}
	pair := pairChannels(doc, services, opt.ByName, &rep)
	rep.Channels.Skipped = len(rep.Missing)

	tx, err := s.db.Begin()
	if err != nil {
		return rep, err
	}
	defer tx.Rollback()
	im := catalogImport{tx: tx, opt: opt, rep: &rep, pair: pair, now: s.now().Unix()}
	steps := []func(CatalogDocument) error{im.logos, im.categories, im.channels, im.bouquets}
	if opt.Packages {
		steps = append(steps, im.packages)
	}
	if opt.Replace {
		steps = append(steps, im.removeRest)
	}
	for _, step := range steps {
		if err := step(doc); err != nil {
			return rep, err
		}
	}
	if opt.DryRun {
		return rep, nil
	}
	return rep, s.commit(tx)
}

// catalogImport carries an import's transaction and what earlier steps learned.
type catalogImport struct {
	tx   *sql.Tx
	opt  CatalogOptions
	rep  *CatalogReport
	pair map[string]string // service in the file → service here
	now  int64

	logoHash map[string]string // hash in the file → hash here (the same unless the file lied)
	catMap   map[int64]int64   // category id in the file → here
	bqMap    map[int64]int64
	keepCats map[int64]bool // categories here the file names
	keepBqs  map[int64]bool
	keepPkgs map[int64]bool
	chans    map[string]bool // services here the file's channels went to
}

func (im *catalogImport) logos(doc CatalogDocument) error {
	im.logoHash = map[string]string{}
	for _, l := range doc.Logos {
		if len(l.Data) == 0 || len(l.Data) > maxLogo {
			im.rep.Logos.Skipped++
			im.rep.warn("logo %q: empty or larger than %d KB, left out", l.Name, maxLogo>>10)
			continue
		}
		mime := http.DetectContentType(l.Data)
		if !messageImageTypes[mime] {
			im.rep.Logos.Skipped++
			im.rep.warn("logo %q: not a PNG, JPEG or WebP, left out", l.Name)
			continue
		}
		sum := sha256.Sum256(l.Data)
		hash := hex.EncodeToString(sum[:16])
		if l.Hash != "" && l.Hash != hash {
			im.rep.warn("logo %q: its bytes do not match the hash in the file; kept by its bytes", l.Name)
		}
		if l.Hash != "" {
			im.logoHash[l.Hash] = hash
		}
		im.logoHash[hash] = hash
		res, err := im.tx.Exec(`INSERT INTO logos(name, mime, hash, data, created) VALUES (?, ?, ?, ?, ?) ON CONFLICT(hash) DO NOTHING`,
			logoName(l.Name), mime, hash, l.Data, im.now)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n > 0 {
			im.rep.Logos.Created++
		} else {
			im.rep.Logos.Unchanged++ // the same picture is here already: one copy
		}
	}
	return nil
}

// claimByName finds the row here of the same name (case aside) not claimed yet.
func claimByName(here map[int64]string, claimed map[int64]bool, name string) (int64, bool) {
	var ids []int64
	for id, n := range here {
		if !claimed[id] && strings.EqualFold(n, name) {
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		return 0, false
	}
	sort.Slice(ids, func(a, b int) bool { return ids[a] < ids[b] })
	claimed[ids[0]] = true
	return ids[0], true
}

// names reads id → name of a table.
func (im *catalogImport) names(query string) (map[int64]string, error) {
	rows, err := im.tx.Query(query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]string{}
	for rows.Next() {
		var id int64
		var name string
		if err := rows.Scan(&id, &name); err != nil {
			return nil, err
		}
		out[id] = name
	}
	return out, rows.Err()
}

// insertKeepingID inserts a row with the file's id when it is free here, or a new one.
func (im *catalogImport) insertKeepingID(table string, fileID int64, cols string, args ...any) (int64, error) {
	marks := strings.TrimSuffix(strings.Repeat("?, ", len(args)), ", ")
	if fileID > 0 {
		var n int
		if err := im.tx.QueryRow(`SELECT COUNT(*) FROM `+table+` WHERE id = ?`, fileID).Scan(&n); err != nil {
			return 0, err
		}
		if n == 0 {
			_, err := im.tx.Exec(`INSERT INTO `+table+`(id, `+cols+`) VALUES(?, `+marks+`)`, append([]any{fileID}, args...)...)
			return fileID, err
		}
	}
	res, err := im.tx.Exec(`INSERT INTO `+table+`(`+cols+`) VALUES(`+marks+`)`, args...)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

func (im *catalogImport) categories(doc CatalogDocument) error {
	im.catMap, im.keepCats = map[int64]int64{}, map[int64]bool{}
	here, err := im.names(`SELECT id, name FROM categories`)
	if err != nil {
		return err
	}
	for _, c := range doc.Categories {
		name := clean(c.Name, 80)
		if name == "" {
			im.rep.Categories.Skipped++
			continue
		}
		if id, ok := claimByName(here, im.keepCats, name); ok {
			var sortN, kids int
			if err := im.tx.QueryRow(`SELECT sort, kids FROM categories WHERE id = ?`, id).Scan(&sortN, &kids); err != nil {
				return err
			}
			im.catMap[c.ID] = id
			if sortN == c.Sort && kids == b2i(c.Kids) && here[id] == name {
				im.rep.Categories.Unchanged++
				continue
			}
			if _, err := im.tx.Exec(`UPDATE categories SET name = ?, sort = ?, kids = ? WHERE id = ?`, name, c.Sort, b2i(c.Kids), id); err != nil {
				return err
			}
			im.rep.Categories.Updated++
			continue
		}
		id, err := im.insertKeepingID("categories", c.ID, "name, sort, kids", name, c.Sort, b2i(c.Kids))
		if err != nil {
			return err
		}
		im.catMap[c.ID], im.keepCats[id] = id, true
		im.rep.Categories.Created++
	}
	return nil
}

// channelLogo is the file's logo as it goes here: a gallery logo by the hash it was stored with, an outside address
// as it is.
func (im *catalogImport) channelLogo(logo string) (string, bool) {
	logo = clean(logo, 500)
	switch {
	case logo == "":
		return "", true
	case strings.HasPrefix(logo, "http://") || strings.HasPrefix(logo, "https://"):
		return logo, true
	case isGalleryLogo(logo):
		if h, ok := im.logoHash[strings.TrimPrefix(logo, logoPrefix)]; ok {
			return logoPath(h), true
		}
		var n int
		// Not in the file, but maybe here already (the same picture).
		if err := im.tx.QueryRow(`SELECT COUNT(*) FROM logos WHERE hash = ?`, strings.TrimPrefix(logo, logoPrefix)).Scan(&n); err == nil && n > 0 {
			return logo, true
		}
	}
	return "", false
}

func (im *catalogImport) channels(doc CatalogDocument) error {
	im.chans = map[string]bool{}
	type want struct {
		svc  string
		name string
		sid  int64
		cat  int64
		epg  string
		logo string
	}
	var list []want
	for _, c := range doc.Channels {
		svc, ok := im.pair[c.ServiceID]
		if !ok || im.chans[svc] {
			continue
		}
		im.chans[svc] = true
		w := want{svc: svc, name: c.Name, sid: c.StreamID, epg: clean(c.EPGID, 120)}
		if w.name == "" {
			w.name = svc
		}
		if c.CategoryID != 0 {
			if id, ok := im.catMap[c.CategoryID]; ok {
				w.cat = id
			} else {
				im.rep.warn("channel %q: its category is not in the file; left without category", w.name)
			}
		}
		logo, ok := im.channelLogo(c.Logo)
		if !ok {
			im.rep.warn("channel %q: its logo is not in the file; left without logo", w.name)
		}
		w.logo = logo
		list = append(list, w)
	}

	// What is here now.
	type meta struct {
		sid       int64
		cat       int64
		epg, logo string
	}
	cur := map[string]meta{}
	holder := map[int64]string{}
	rows, err := im.tx.Query(`SELECT service_id, stream_id, category_id, epg_id, logo FROM channels`)
	if err != nil {
		return err
	}
	for rows.Next() {
		var svc string
		var m meta
		if err := rows.Scan(&svc, &m.sid, &m.cat, &m.epg, &m.logo); err != nil {
			rows.Close()
			return err
		}
		cur[svc], holder[m.sid] = m, svc
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}

	// Stream ids are what players save favourites by: each channel takes the file's, unless a channel here that the
	// file does not name has it. Replace moves that one to a new id; merge leaves both as they are.
	wanted := map[int64]string{}
	displaced := map[string]bool{}
	for i := range list {
		w := &list[i]
		if w.sid <= 0 {
			w.sid = 0
			continue
		}
		if other, dup := wanted[w.sid]; dup {
			im.rep.warn("channels %q and %q have the same stream id %d in the file; %q keeps its own", other, w.name, w.sid, w.name)
			w.sid = 0
			continue
		}
		if h, ok := holder[w.sid]; ok && h != w.svc && !im.chans[h] {
			if !im.opt.Replace {
				im.rep.warn("channel %q: stream id %d belongs to another channel here; it keeps its own", w.name, w.sid)
				w.sid = 0
				continue
			}
			displaced[h] = true
		}
		wanted[w.sid] = w.svc
	}
	// Out of the way first: every channel that moves goes to a negative id, unique as the positive one was.
	for svc, m := range cur {
		if im.chans[svc] || displaced[svc] {
			if _, err := im.tx.Exec(`UPDATE channels SET stream_id = ? WHERE service_id = ?`, -m.sid, svc); err != nil {
				return err
			}
		}
	}
	// New ids go above every id here, the moved ones included, so a moved channel can always take its old id back.
	var next int64
	if err := im.tx.QueryRow(`SELECT COALESCE(MAX(ABS(stream_id)), 0) FROM channels`).Scan(&next); err != nil {
		return err
	}
	for sid := range wanted {
		next = max(next, sid)
	}
	used := func(sid int64) bool { _, ok := wanted[sid]; return ok }
	// A channel without a wanted id keeps its old one when it is still free.
	settle := func(svc string) int64 {
		if m, ok := cur[svc]; ok && m.sid > 0 && !used(m.sid) {
			wanted[m.sid] = svc
			return m.sid
		}
		next++
		wanted[next] = svc
		return next
	}
	for i := range list {
		w := &list[i]
		if w.sid == 0 {
			w.sid = settle(w.svc)
		}
		old, had := cur[w.svc]
		if had {
			if _, err := im.tx.Exec(`UPDATE channels SET stream_id = ?, category_id = ?, epg_id = ?, logo = ? WHERE service_id = ?`,
				w.sid, w.cat, w.epg, w.logo, w.svc); err != nil {
				return err
			}
		} else if _, err := im.tx.Exec(`INSERT INTO channels(service_id, stream_id, category_id, epg_id, logo) VALUES(?, ?, ?, ?, ?)`,
			w.svc, w.sid, w.cat, w.epg, w.logo); err != nil {
			return err
		}
		switch {
		case !had:
			im.rep.Channels.Created++
		case old.sid == w.sid && old.cat == w.cat && old.epg == w.epg && old.logo == w.logo:
			im.rep.Channels.Unchanged++
		default:
			im.rep.Channels.Updated++
		}
	}
	for svc := range displaced {
		sid := settle(svc)
		if _, err := im.tx.Exec(`UPDATE channels SET stream_id = ? WHERE service_id = ?`, sid, svc); err != nil {
			return err
		}
		im.rep.warn("channel %s here gave up stream id %d to the file's channel and now has %d", svc, cur[svc].sid, sid)
	}
	return nil
}

func (im *catalogImport) bouquets(doc CatalogDocument) error {
	im.bqMap, im.keepBqs = map[int64]int64{}, map[int64]bool{}
	here, err := im.names(`SELECT id, name FROM bouquets`)
	if err != nil {
		return err
	}
	for _, b := range doc.Bouquets {
		name := clean(b.Name, 80)
		if name == "" {
			im.rep.Bouquets.Skipped++
			continue
		}
		var chans []string
		seen := map[string]bool{}
		for _, svc := range b.Channels {
			if to, ok := im.pair[svc]; ok && !seen[to] {
				seen[to] = true
				chans = append(chans, to)
			}
		}
		id, matched := claimByName(here, im.keepBqs, name)
		if matched {
			var sortN int
			if err := im.tx.QueryRow(`SELECT sort FROM bouquets WHERE id = ?`, id).Scan(&sortN); err != nil {
				return err
			}
			old, err := im.serviceList(`SELECT service_id FROM bouquet_channels WHERE bouquet_id = ? ORDER BY pos`, id)
			if err != nil {
				return err
			}
			im.bqMap[b.ID] = id
			if sortN == b.Sort && here[id] == name && strings.Join(old, "\x00") == strings.Join(chans, "\x00") {
				im.rep.Bouquets.Unchanged++
				continue
			}
			if _, err := im.tx.Exec(`UPDATE bouquets SET name = ?, sort = ? WHERE id = ?`, name, b.Sort, id); err != nil {
				return err
			}
			im.rep.Bouquets.Updated++
		} else {
			if id, err = im.insertKeepingID("bouquets", b.ID, "name, sort", name, b.Sort); err != nil {
				return err
			}
			im.bqMap[b.ID], im.keepBqs[id] = id, true
			im.rep.Bouquets.Created++
		}
		if _, err := im.tx.Exec(`DELETE FROM bouquet_channels WHERE bouquet_id = ?`, id); err != nil {
			return err
		}
		for pos, svc := range chans {
			if _, err := im.tx.Exec(`INSERT INTO bouquet_channels(bouquet_id, service_id, pos) VALUES(?, ?, ?)`, id, svc, pos); err != nil {
				return err
			}
		}
	}
	return nil
}

func (im *catalogImport) serviceList(query string, id int64) ([]string, error) {
	rows, err := im.tx.Query(query, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var v string
		if err := rows.Scan(&v); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func (im *catalogImport) packages(doc CatalogDocument) error {
	im.keepPkgs = map[int64]bool{}
	here, err := im.names(`SELECT id, name FROM packages`)
	if err != nil {
		return err
	}
	argos := map[int64]bool{}
	rows, err := im.tx.Query(`SELECT id FROM packages WHERE argos_plan IS NOT NULL`)
	if err != nil {
		return err
	}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		argos[id] = true
	}
	rows.Close()
	for _, p := range doc.Packages {
		name := clean(p.Name, 80)
		if name == "" || p.Screens < 1 || p.Screens > 500 || p.MaxDevices < 0 || p.MaxDevices > 1000 || p.Price < 0 {
			im.rep.Packages.Skipped++
			im.rep.warn("package %q: name, screens, devices or price out of range; left out", p.Name)
			continue
		}
		var bqs []int64
		for _, b := range dedup(p.Bouquets) {
			if to, ok := im.bqMap[b]; ok {
				bqs = append(bqs, to)
			} else {
				im.rep.warn("package %q: one of its bouquets is not in the file; left out of it", name)
			}
		}
		start := ""
		if p.StartChannel != "" {
			if to, ok := im.pair[p.StartChannel]; ok {
				start = to
			} else {
				im.rep.warn("package %q: its start channel is not here; it has none", name)
			}
		}
		always := p.StartAlways && start != ""
		id, matched := claimByName(here, im.keepPkgs, name)
		if matched && argos[id] {
			im.rep.Packages.Skipped++
			im.rep.warn("package %q belongs to Argos here; left as it is", name)
			continue
		}
		if matched {
			var cur CatalogPackage
			var active, alw int
			if err := im.tx.QueryRow(`SELECT screens, max_devices, active, start_channel, start_always, price FROM packages WHERE id = ?`, id).
				Scan(&cur.Screens, &cur.MaxDevices, &active, &cur.StartChannel, &alw, &cur.Price); err != nil {
				return err
			}
			oldBqs, err := im.idList(`SELECT bouquet_id FROM package_bouquets WHERE package_id = ? ORDER BY pos`, id)
			if err != nil {
				return err
			}
			if cur.Screens == p.Screens && cur.MaxDevices == p.MaxDevices && (active == 1) == p.Active && cur.StartChannel == start &&
				(alw == 1) == always && cur.Price == p.Price && here[id] == name && fmt.Sprint(oldBqs) == fmt.Sprint(bqs) {
				im.rep.Packages.Unchanged++
				continue
			}
			if _, err := im.tx.Exec(`UPDATE packages SET name = ?, screens = ?, max_devices = ?, active = ?, start_channel = ?, start_always = ?, price = ? WHERE id = ?`,
				name, p.Screens, p.MaxDevices, b2i(p.Active), start, b2i(always), p.Price, id); err != nil {
				return err
			}
			im.rep.Packages.Updated++
		} else {
			if id, err = im.insertKeepingID("packages", p.ID, "name, screens, max_devices, active, start_channel, start_always, price",
				name, p.Screens, p.MaxDevices, b2i(p.Active), start, b2i(always), p.Price); err != nil {
				return err
			}
			im.keepPkgs[id] = true
			im.rep.Packages.Created++
		}
		if _, err := im.tx.Exec(`DELETE FROM package_bouquets WHERE package_id = ?`, id); err != nil {
			return err
		}
		for pos, b := range bqs {
			if _, err := im.tx.Exec(`INSERT INTO package_bouquets(package_id, bouquet_id, pos) VALUES(?, ?, ?)`, id, b, pos); err != nil {
				return err
			}
		}
	}
	return nil
}

func (im *catalogImport) idList(query string, args ...any) ([]int64, error) {
	rows, err := im.tx.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []int64{}
	for rows.Next() {
		var v int64
		if err := rows.Scan(&v); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// removeRest makes the catalog equal to the file. What subscribers or Argos still use stays, with a warning: a
// package a subscriber has, a bouquet a subscriber or a remaining package has.
func (im *catalogImport) removeRest(doc CatalogDocument) error {
	if im.opt.Packages {
		ids, err := im.idList(`SELECT id FROM packages WHERE argos_plan IS NULL`)
		if err != nil {
			return err
		}
		for _, id := range ids {
			if im.keepPkgs[id] {
				continue
			}
			var name string
			var used int
			if err := im.tx.QueryRow(`SELECT name, (SELECT COUNT(*) FROM subscribers WHERE package_id = packages.id) FROM packages WHERE id = ?`, id).Scan(&name, &used); err != nil {
				return err
			}
			if used > 0 {
				im.rep.Packages.Skipped++
				im.rep.warn("package %q is not in the file but %d subscribers have it; kept", name, used)
				continue
			}
			if _, err := im.tx.Exec(`DELETE FROM packages WHERE id = ?`, id); err != nil {
				return err
			}
			im.rep.Packages.Removed++
		}
	}
	ids, err := im.idList(`SELECT id FROM bouquets`)
	if err != nil {
		return err
	}
	for _, id := range ids {
		if im.keepBqs[id] {
			continue
		}
		var name string
		var used int
		if err := im.tx.QueryRow(`SELECT name, (SELECT COUNT(*) FROM subscriber_bouquets WHERE bouquet_id = bouquets.id) +
			(SELECT COUNT(*) FROM package_bouquets WHERE bouquet_id = bouquets.id) FROM bouquets WHERE id = ?`, id).Scan(&name, &used); err != nil {
			return err
		}
		if used > 0 {
			im.rep.Bouquets.Skipped++
			im.rep.warn("bouquet %q is not in the file but packages or subscribers use it; kept", name)
			continue
		}
		if _, err := im.tx.Exec(`DELETE FROM bouquets WHERE id = ?`, id); err != nil {
			return err
		}
		im.rep.Bouquets.Removed++
	}
	// Channels the file does not name lose its data; their stream ids stay (players' favourites).
	rows, err := im.tx.Query(`SELECT service_id FROM channels WHERE category_id != 0 OR epg_id != '' OR logo != ''`)
	if err != nil {
		return err
	}
	var clear []string
	for rows.Next() {
		var svc string
		if err := rows.Scan(&svc); err != nil {
			rows.Close()
			return err
		}
		if !im.chans[svc] {
			clear = append(clear, svc)
		}
	}
	rows.Close()
	for _, svc := range clear {
		if _, err := im.tx.Exec(`UPDATE channels SET category_id = 0, epg_id = '', logo = '' WHERE service_id = ?`, svc); err != nil {
			return err
		}
		im.rep.Channels.Removed++
	}
	ids, err = im.idList(`SELECT id FROM categories`)
	if err != nil {
		return err
	}
	for _, id := range ids {
		if im.keepCats[id] {
			continue
		}
		if _, err := im.tx.Exec(`DELETE FROM categories WHERE id = ?`, id); err != nil {
			return err
		}
		if _, err := im.tx.Exec(`UPDATE channels SET category_id = 0 WHERE category_id = ?`, id); err != nil {
			return err
		}
		im.rep.Categories.Removed++
	}
	keep := map[string]bool{}
	for _, h := range im.logoHash {
		keep[h] = true
	}
	lrows, err := im.tx.Query(`SELECT hash FROM logos`)
	if err != nil {
		return err
	}
	var drop []string
	for lrows.Next() {
		var h string
		if err := lrows.Scan(&h); err != nil {
			lrows.Close()
			return err
		}
		if !keep[h] {
			drop = append(drop, h)
		}
	}
	lrows.Close()
	for _, h := range drop {
		if _, err := im.tx.Exec(`UPDATE channels SET logo = '' WHERE logo = ?`, logoPath(h)); err != nil {
			return err
		}
		if _, err := im.tx.Exec(`DELETE FROM logos WHERE hash = ?`, h); err != nil {
			return err
		}
		im.rep.Logos.Removed++
	}
	return nil
}

// ---- HTTP ----

// serviceNames is the node's services, id → name; nil before the core gave them.
func (m *Module) serviceNames() map[string]string {
	if m.streams == nil {
		return nil
	}
	out := map[string]string{}
	for _, c := range m.streams.Channels() {
		out[c.ID] = c.Name
	}
	return out
}

func requestHost(r *http.Request) string {
	if h, _, err := net.SplitHostPort(r.RemoteAddr); err == nil {
		return h
	}
	return r.RemoteAddr
}

// exportCatalog answers GET /api/v1/iptv/catalog/export with the catalog as a file.
func (m *Module) exportCatalog(w http.ResponseWriter, r *http.Request) {
	doc, err := m.store.ExportCatalog(m.serviceNames())
	if err != nil {
		fail(w, err)
		return
	}
	m.audit.Add(audit.Entry{Kind: audit.KindChange, Actor: module.Actor(r.Context()), IP: requestHost(r), Action: "iptv.catalog.export",
		Message: fmt.Sprintf("IPTV catalog exported: %d categories, %d channels, %d bouquets, %d packages, %d logos",
			len(doc.Categories), len(doc.Channels), len(doc.Bouquets), len(doc.Packages), len(doc.Logos))})
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Disposition", `attachment; filename="nodo-catalogo-`+time.Now().UTC().Format("2006-01-02")+`.json"`)
	httpx.WriteJSON(w, http.StatusOK, doc)
}

// importCatalog answers POST /api/v1/iptv/catalog/import?dryRun=1&mode=merge|replace&confirm=1&byName=1&packages=0
// with the file as the body. dryRun only reports; replace needs confirm=1.
func (m *Module) importCatalog(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	opt := CatalogOptions{DryRun: q.Get("dryRun") == "1", ByName: q.Get("byName") == "1", Packages: q.Get("packages") != "0"}
	switch q.Get("mode") {
	case "", "merge":
	case "replace":
		opt.Replace = true
	default:
		httpx.WriteError(w, http.StatusBadRequest, "mode must be merge or replace")
		return
	}
	if opt.Replace && !opt.DryRun && q.Get("confirm") != "1" {
		httpx.WriteError(w, http.StatusBadRequest, "replacing the catalog needs confirm=1")
		return
	}
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxCatalogImport))
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "could not read the file: "+err.Error())
		return
	}
	var doc CatalogDocument
	if err := json.Unmarshal(data, &doc); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid JSON: "+err.Error())
		return
	}
	services := m.serviceNames()
	if services == nil {
		services = map[string]string{}
	}
	rep, err := m.store.ImportCatalog(doc, services, opt)
	if err != nil {
		fail(w, err)
		return
	}
	if !opt.DryRun {
		count := func(c CatalogCounts) string {
			return "created " + strconv.Itoa(c.Created) + ", updated " + strconv.Itoa(c.Updated) + ", removed " + strconv.Itoa(c.Removed)
		}
		m.audit.Add(audit.Entry{Kind: audit.KindChange, Actor: module.Actor(r.Context()), IP: requestHost(r), Action: "iptv.catalog.import",
			Message: fmt.Sprintf("IPTV catalog imported (%s): %d channels left out", rep.Mode, len(rep.Missing)),
			Detail: []string{"categories " + count(rep.Categories), "channels " + count(rep.Channels), "bouquets " + count(rep.Bouquets),
				"packages " + count(rep.Packages), "logos " + count(rep.Logos)}})
	}
	httpx.WriteJSON(w, http.StatusOK, rep)
}
