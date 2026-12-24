package iptv

import (
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"time"

	"nodo/agent/internal/audit"
	"nodo/agent/internal/httpx"
	"nodo/agent/internal/module"
)

// The catalog file moves the lineup between installations: categories, channels (stream id, category, guide id,
// logo), bouquets in order, the packages Nodo owns, the logo gallery with its pictures and the radio stations. It never carries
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
	// Radios is absent in the files of nodes from before the radios (radio_catalog.go).
	Radios []CatalogRadio `json:"radios"`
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
	Radios     CatalogCounts    `json:"radios"`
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
	if err := lrows.Err(); err != nil {
		return doc, err
	}
	return doc, s.exportRadios(&doc)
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
	steps = append(steps, im.radios)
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
		Message: fmt.Sprintf("IPTV catalog exported: %d categories, %d channels, %d bouquets, %d packages, %d logos, %d radios",
			len(doc.Categories), len(doc.Channels), len(doc.Bouquets), len(doc.Packages), len(doc.Logos), len(doc.Radios))})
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
				"packages " + count(rep.Packages), "logos " + count(rep.Logos), "radios " + count(rep.Radios)}})
		m.radio.forgetAll() // a station's address may have changed
	}
	httpx.WriteJSON(w, http.StatusOK, rep)
}
