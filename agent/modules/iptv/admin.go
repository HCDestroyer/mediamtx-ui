package iptv

import (
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"nodo/agent/internal/httpx"
	"nodo/agent/internal/module"
)

// Routes adds /api/v1/iptv: the panel's management of categories, channels, bouquets, packages and subscribers.
// Subscriber data is sensitive even to read, so every route needs at least the front desk (support): it reads the
// catalog and manages subscribers, their TVs and who is watching; the catalog, Argos and the listener stay with
// operators and admins.
func (m *Module) Routes(r module.Router) {
	op := r.Operator
	sup := r.Support
	if sup == nil {
		sup = op
	}
	// tech is for what the field technician needs to install and check a TV: the TVs, their quality, who is
	// watching, and reading the subscribers, channels and packages to find and set them up.
	tech := r.Tech
	if tech == nil {
		tech = sup
	}
	r.Mux.HandleFunc("GET /api/v1/iptv/config", tech(m.getConfig))
	r.Mux.HandleFunc("PUT /api/v1/iptv/config", r.Admin(m.putConfig))
	r.Mux.HandleFunc("GET /api/v1/iptv/relay-catalog", r.Admin(m.getRelayCatalog))
	r.Mux.HandleFunc("POST /api/v1/iptv/argos/secrets", r.Admin(m.rotateArgos))
	r.Mux.HandleFunc("GET /api/v1/iptv/summary", tech(m.summary))
	r.Mux.HandleFunc("GET /api/v1/iptv/sessions", tech(m.sessions))
	r.Mux.HandleFunc("DELETE /api/v1/iptv/sessions/{id}", tech(m.kickSessions))

	r.Mux.HandleFunc("GET /api/v1/iptv/channels", tech(m.listChannels))
	r.Mux.HandleFunc("GET /api/v1/iptv/logos", tech(m.listLogos))
	r.Mux.HandleFunc("POST /api/v1/iptv/logos", op(m.postLogos))
	r.Mux.HandleFunc("POST /api/v1/iptv/logos/auto", op(m.postAutoLogos))
	r.Mux.HandleFunc("PUT /api/v1/iptv/logos/{id}", op(m.putLogo))
	r.Mux.HandleFunc("DELETE /api/v1/iptv/logos/{id}", op(m.deleteLogo))
	// The panel shows the gallery from its own server: the pictures are open, an <img> sends no token.
	r.Mux.HandleFunc("GET /api/v1/iptv/logo-files/{hash}", m.serveLogo)
	r.Mux.HandleFunc("PUT /api/v1/iptv/channels/{id}", op(m.putChannel))

	r.Mux.HandleFunc("GET /api/v1/iptv/categories", tech(m.listCategories))
	r.Mux.HandleFunc("POST /api/v1/iptv/categories", op(m.putCategory))
	r.Mux.HandleFunc("PUT /api/v1/iptv/categories/{id}", op(m.putCategory))
	r.Mux.HandleFunc("DELETE /api/v1/iptv/categories/{id}", op(m.deleteCategory))

	r.Mux.HandleFunc("GET /api/v1/iptv/bouquets", tech(m.listBouquets))
	r.Mux.HandleFunc("POST /api/v1/iptv/bouquets", op(m.putBouquet))
	r.Mux.HandleFunc("PUT /api/v1/iptv/bouquets/{id}", op(m.putBouquet))
	r.Mux.HandleFunc("DELETE /api/v1/iptv/bouquets/{id}", op(m.deleteBouquet))

	r.Mux.HandleFunc("GET /api/v1/iptv/packages", tech(m.listPackages))
	r.Mux.HandleFunc("POST /api/v1/iptv/packages", op(m.putPackage))
	r.Mux.HandleFunc("PUT /api/v1/iptv/packages/{id}", op(m.putPackage))
	r.Mux.HandleFunc("DELETE /api/v1/iptv/packages/{id}", op(m.deletePackage))
	r.Mux.HandleFunc("PUT /api/v1/iptv/packages/{id}/start", op(m.putPackageStart))
	r.Mux.HandleFunc("PUT /api/v1/iptv/packages/{id}/price", op(m.putPackagePrice))
	r.Mux.HandleFunc("GET /api/v1/iptv/packages/{id}/groups", tech(m.groupsOf))

	r.Mux.HandleFunc("GET /api/v1/iptv/subscribers", tech(m.listSubscribers))
	r.Mux.HandleFunc("POST /api/v1/iptv/subscribers", sup(m.createSubscriber))
	r.Mux.HandleFunc("GET /api/v1/iptv/subscribers/{id}", tech(m.getSubscriber))
	r.Mux.HandleFunc("PUT /api/v1/iptv/subscribers/{id}", sup(m.updateSubscriber))
	r.Mux.HandleFunc("POST /api/v1/iptv/subscribers/{id}/password", sup(m.setPassword))
	r.Mux.HandleFunc("DELETE /api/v1/iptv/subscribers/{id}", sup(m.deleteSubscriber))
	r.Mux.HandleFunc("GET /api/v1/iptv/blocks/hits", sup(func(w http.ResponseWriter, _ *http.Request) { httpx.WriteJSON(w, http.StatusOK, m.blocks.report()) }))
	r.Mux.HandleFunc("GET /api/v1/iptv/subscribers/{id}/lists", sup(m.getLists))
	r.Mux.HandleFunc("POST /api/v1/iptv/subscribers/{id}/lists/key", sup(m.rotateListKey))
	r.Mux.HandleFunc("GET /api/v1/iptv/subscribers/{id}/lists/file", sup(m.getListFile))
	r.Mux.HandleFunc("GET /api/v1/iptv/subscribers/{id}/billing", sup(m.getBilling))
	r.Mux.HandleFunc("PUT /api/v1/iptv/subscribers/{id}/billing", sup(m.putBilling))
	r.Mux.HandleFunc("POST /api/v1/iptv/subscribers/{id}/movements", sup(m.addMovement))
	r.Mux.HandleFunc("GET /api/v1/iptv/billing/report", sup(m.getReport))

	r.Mux.HandleFunc("POST /api/v1/iptv/import", r.Admin(m.importLines))
	// The catalog file (catalog.go): categories, channels, bouquets, packages and logos, never subscribers or secrets.
	r.Mux.HandleFunc("GET /api/v1/iptv/catalog/export", r.Admin(m.exportCatalog))
	r.Mux.HandleFunc("POST /api/v1/iptv/catalog/import", r.Admin(m.importCatalog))

	r.Mux.HandleFunc("GET /api/v1/iptv/devices", tech(m.listDevices))
	r.Mux.HandleFunc("POST /api/v1/iptv/devices", tech(m.presetDevice))
	r.Mux.HandleFunc("POST /api/v1/iptv/devices/import", op(m.importDevices))
	r.Mux.HandleFunc("PUT /api/v1/iptv/devices/{id}", tech(m.configureDevice))
	r.Mux.HandleFunc("DELETE /api/v1/iptv/devices/{id}", tech(m.deleteDevice))
	r.Mux.HandleFunc("POST /api/v1/iptv/subscribers/{id}/argos-password", sup(m.askArgosPassword))
	r.Mux.HandleFunc("POST /api/v1/iptv/subscribers/{id}/link", op(m.linkSubscriber))
	r.Mux.HandleFunc("GET /api/v1/iptv/argos/sync", op(m.getSync))
	r.Mux.HandleFunc("POST /api/v1/iptv/argos/sync", op(m.syncNow))
	r.Mux.HandleFunc("GET /api/v1/iptv/argos/outbox", op(m.getOutbox))
	r.Mux.HandleFunc("POST /api/v1/iptv/argos/outbox/retry", op(m.retryOutbox))
	r.Mux.HandleFunc("GET /api/v1/iptv/sites", tech(m.listSites))
	r.Mux.HandleFunc("PUT /api/v1/iptv/sites/{id}", op(m.putSite))
	r.Mux.HandleFunc("GET /api/v1/iptv/site-key", op(m.getSiteKey))
	m.messageRoutes(r.Mux, op, sup)
	m.resellerRoutes(r.Mux, op, r.Reseller)
	r.Mux.HandleFunc("GET /api/v1/iptv/quality", tech(m.qualityHistory))
	r.Mux.HandleFunc("GET /api/v1/iptv/audience", op(m.getAudience))
	r.Mux.HandleFunc("GET /api/v1/iptv/audience/now", op(m.getLiveAudience))
	r.Mux.HandleFunc("GET /api/v1/iptv/availability", tech(m.getAvailability))
	r.Mux.HandleFunc("GET /api/v1/iptv/alerts", r.Admin(m.getAlerts))
	r.Mux.HandleFunc("POST /api/v1/iptv/alerts/test", r.Admin(m.testAlert))
	r.Mux.HandleFunc("GET /api/v1/iptv/guide", tech(m.getGuide))
	r.Mux.HandleFunc("POST /api/v1/iptv/guide/refresh", op(m.refreshGuide))
	r.Mux.HandleFunc("GET /api/v1/iptv/app", tech(m.getApp))
	r.Mux.HandleFunc("PUT /api/v1/iptv/app", op(m.putApp))
	r.Mux.HandleFunc("DELETE /api/v1/iptv/app", op(m.deleteApp))
	r.Mux.HandleFunc("PUT /api/v1/iptv/site-key", r.Admin(m.putSiteKey))
}

func fail(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, ErrNotFound):
		httpx.WriteError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, ErrExists), errors.Is(err, ErrInUse):
		httpx.WriteError(w, http.StatusConflict, err.Error())
	case errors.Is(err, ErrInvalid):
		httpx.WriteError(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, ErrService):
		httpx.WriteError(w, http.StatusForbidden, err.Error())
	case errors.Is(err, ErrArgos):
		httpx.WriteError(w, http.StatusBadGateway, err.Error())
	default:
		httpx.WriteError(w, http.StatusInternalServerError, err.Error())
	}
}

func pathID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	v := r.PathValue("id")
	if v == "" {
		return 0, true
	}
	id, err := strconv.ParseInt(v, 10, 64)
	if err != nil || id <= 0 {
		httpx.WriteError(w, http.StatusBadRequest, "bad id")
		return 0, false
	}
	return id, true
}

// hidden is the configuration as the panel reads it: the secrets are "set" or empty, never the values.
func hidden(c Config) Config {
	mask := func(s string) string {
		if s == "" {
			return ""
		}
		return "set"
	}
	c.Argos.Token, c.Argos.Secret, c.Argos.OutToken, c.Argos.OutSecret = mask(c.Argos.Token), mask(c.Argos.Secret), mask(c.Argos.OutToken), mask(c.Argos.OutSecret)
	c.Alerts.TelegramToken = mask(c.Alerts.TelegramToken)
	c.License = mask(c.License)
	return c
}

// getRelayCatalog is the Nodo service's catalog for the saved license, asked now; when the service does not answer,
// the last one it gave, with the reason.
func (m *Module) getRelayCatalog(w http.ResponseWriter, r *http.Request) {
	out := map[string]any{}
	list, err := m.fetchCatalog(r.Context(), m.config().License)
	if err != nil {
		list = m.catalogItems()
		out["error"] = err.Error()
	}
	// The logos go inside (small pictures): the panel's <img> cannot send the admin's credentials.
	type item struct {
		ID   string `json:"id"`
		Name string `json:"name"`
		Logo string `json:"logo,omitempty"`
	}
	items := make([]item, 0, len(list))
	for _, c := range list {
		it := item{ID: c.ID, Name: c.Name}
		if mime, data, ok := m.relayLogo(c.ID); ok {
			it.Logo = "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(data)
		}
		items = append(items, it)
	}
	out["servers"] = items
	httpx.WriteJSON(w, http.StatusOK, out)
}

// serveRelayLogo answers the copy of a catalog server's logo (panel and TVs).
func serveRelayLogo(m *Module, w http.ResponseWriter, r *http.Request) {
	mime, data, ok := m.relayLogo(r.PathValue("id"))
	if !ok {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", mime)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'")
	w.Header().Set("Cache-Control", "max-age=3600")
	_, _ = w.Write(data)
}

// shownConfig is the settings as the panel sees them: secrets hidden, and the relay servers' authorizations.
func (m *Module) shownConfig(c Config) Config {
	out := hidden(c)
	out.XtreamRelayState = m.relayStates(c.XtreamRelay)
	return out
}

func (m *Module) getConfig(w http.ResponseWriter, _ *http.Request) {
	httpx.WriteJSON(w, http.StatusOK, m.shownConfig(m.config()))
}

// putConfig saves the settings. The token and secret Nodo generates keep their values ("set" or empty in the
// body changes nothing); the token and secret Argos gives Nodo are replaced only when a new value comes.
func (m *Module) putConfig(w http.ResponseWriter, r *http.Request) {
	var c Config
	if !httpx.DecodeBodyMax(w, r, &c, 1<<18) { // room for the bank's QR picture
		return
	}
	cur := m.config()
	c.Argos.Token, c.Argos.Secret = cur.Argos.Token, cur.Argos.Secret
	if c.Argos.OutToken == "" || c.Argos.OutToken == "set" {
		c.Argos.OutToken = cur.Argos.OutToken
	}
	if c.Argos.OutSecret == "" || c.Argos.OutSecret == "set" {
		c.Argos.OutSecret = cur.Argos.OutSecret
	}
	switch c.Alerts.TelegramToken { // "set" keeps the bot's token, "-" takes it away
	case "set":
		c.Alerts.TelegramToken = cur.Alerts.TelegramToken
	case "-":
		c.Alerts.TelegramToken = ""
	}
	switch c.License { // "set" or empty keeps the license, "-" takes it away
	case "set", "":
		c.License = cur.License
	case "-":
		c.License = ""
	}
	// A new server for the web app's relay is authorized by the Nodo service before it is saved.
	relay, err := cleanCatalogIDs(c.XtreamRelay)
	if err != nil {
		fail(w, err)
		return
	}
	// Servers come only from the Nodo service's catalog: nobody types an address.
	for _, s := range relay {
		if !slices.Contains(cur.XtreamRelay, s) && !m.inCatalog(s) {
			fail(w, fmt.Errorf("%w: %s is not in the Nodo service's list; choose the server from the list", ErrInvalid, s))
			return
		}
	}
	if err := m.authorizeRelay(r.Context(), strings.TrimSpace(c.License), cur.XtreamRelay, relay); err != nil {
		fail(w, err)
		return
	}
	c, err = m.setConfig(c)
	if err != nil {
		fail(w, err)
		return
	}
	m.forgetRelay(c.XtreamRelay)
	if c.License != cur.License {
		m.kickService()
	}
	httpx.WriteJSON(w, http.StatusOK, m.shownConfig(c))
}

// rotateArgos generates a new token and signing secret for Argos → Nodo and shows them this once, to copy into
// the Nodo connector of Argos.
func (m *Module) rotateArgos(w http.ResponseWriter, _ *http.Request) {
	c := m.config()
	c.Argos.Token, c.Argos.Secret = randomSecret(), randomSecret()
	c, err := m.setConfig(c)
	if err != nil {
		fail(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]string{"token": c.Argos.Token, "secret": c.Argos.Secret})
}

// Summary is the numbers the panel shows on top.
type Summary struct {
	Subscribers int         `json:"subscribers"`
	Active      int         `json:"active"`
	Overdue     int         `json:"overdue"`
	Cut         int         `json:"cut"`
	Pending     int         `json:"pending"`
	Linked      int         `json:"linked"` // to Argos
	Streams     int         `json:"streams"`
	Listening   bool        `json:"listening"`
	Ports       []PortState `json:"ports,omitempty"`
	// Devices of the app: waiting to be enabled, and enabled or preset.
	DevicesPending int `json:"devicesPending"`
	Devices        int `json:"devices"`
	// Zones whose TVs look worse in the last two days than in the week before.
	ZonesWorse int `json:"zonesWorse,omitempty"`
}

func (m *Module) summary(w http.ResponseWriter, _ *http.Request) {
	var s Summary
	err := m.store.db.QueryRow(`SELECT COUNT(*),
		COALESCE(SUM(state = 'activo'), 0), COALESCE(SUM(state = 'activo' AND overdue = 1), 0),
		COALESCE(SUM(state = 'corte'), 0), COALESCE(SUM(state = 'pendiente'), 0),
		COALESCE(SUM(argos_service IS NOT NULL), 0) FROM subscribers`).Scan(&s.Subscribers, &s.Active, &s.Overdue, &s.Cut, &s.Pending, &s.Linked)
	if err != nil {
		fail(w, err)
		return
	}
	s.Streams = len(m.screens.list())
	if counts, err := m.store.DeviceCounts(); err == nil {
		s.DevicesPending, s.Devices = counts[DevPending], counts[DevEnabled]+counts[DevPreset]
	}
	if worse, err := m.store.WorseZones(time.Now()); err == nil {
		s.ZonesWorse = len(worse)
	}
	m.mu.Lock()
	s.Listening = m.server != nil
	s.Ports = m.ports
	m.mu.Unlock()
	httpx.WriteJSON(w, http.StatusOK, s)
}

func (m *Module) sessions(w http.ResponseWriter, _ *http.Request) {
	httpx.WriteJSON(w, http.StatusOK, m.screens.list())
}

// kickSessions ends every stream of a subscriber; the player may connect again if the subscriber can still watch.
func (m *Module) kickSessions(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	m.screens.kick(id)
	w.WriteHeader(http.StatusNoContent)
}

// AdminChannel is a service with what the module adds to it.
type AdminChannel struct {
	ChannelMeta
	Name    string `json:"name"`
	Number  int    `json:"number,omitempty"`
	Running bool   `json:"running"`
	Hidden  bool   `json:"hidden"`
}

func (m *Module) listChannels(w http.ResponseWriter, _ *http.Request) {
	if m.streams == nil {
		httpx.WriteJSON(w, http.StatusOK, []AdminChannel{})
		return
	}
	chans := m.streams.Channels()
	ids := make([]string, len(chans))
	for i, c := range chans {
		ids[i] = c.ID
	}
	metas, err := m.store.ChannelMetas(ids)
	if err != nil {
		fail(w, err)
		return
	}
	out := make([]AdminChannel, 0, len(chans))
	for _, c := range chans {
		out = append(out, AdminChannel{ChannelMeta: metas[c.ID], Name: c.Name, Number: c.Number, Running: c.Running, Hidden: c.Hidden})
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

func (m *Module) putChannel(w http.ResponseWriter, r *http.Request) {
	var c ChannelMeta
	if !httpx.DecodeBodyMax(w, r, &c, 1<<16) {
		return
	}
	c.ServiceID = r.PathValue("id")
	c, err := m.store.SetChannelMeta(c)
	if err != nil {
		fail(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, c)
}

func (m *Module) listCategories(w http.ResponseWriter, _ *http.Request) {
	v, err := m.store.Categories()
	if err != nil {
		fail(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, v)
}

func (m *Module) putCategory(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var c Category
	if !httpx.DecodeBodyMax(w, r, &c, 1<<16) {
		return
	}
	if id != 0 {
		c.ID = id
	}
	c, err := m.store.PutCategory(c)
	if err != nil {
		fail(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, c)
}

func (m *Module) deleteCategory(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if err := m.store.DeleteCategory(id); err != nil {
		fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (m *Module) listBouquets(w http.ResponseWriter, _ *http.Request) {
	v, err := m.store.Bouquets()
	if err != nil {
		fail(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, v)
}

func (m *Module) putBouquet(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var b Bouquet
	if !httpx.DecodeBodyMax(w, r, &b, 4<<20) {
		return
	}
	if id != 0 {
		b.ID = id
	}
	b, err := m.store.PutBouquet(b)
	if err != nil {
		fail(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, b)
}

func (m *Module) deleteBouquet(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if err := m.store.DeleteBouquet(id); err != nil {
		fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (m *Module) listPackages(w http.ResponseWriter, _ *http.Request) {
	v, err := m.store.Packages()
	if err != nil {
		fail(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, v)
}

func (m *Module) putPackage(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var p Package
	if !httpx.DecodeBodyMax(w, r, &p, 1<<20) {
		return
	}
	p.ID = id
	if id != 0 {
		cur, err := m.store.Package(id)
		if err != nil {
			fail(w, err)
			return
		}
		if cur.ArgosPlan != "" {
			httpx.WriteError(w, http.StatusConflict, "the package comes from Argos: change the plan in Argos")
			return
		}
	}
	p.ArgosPlan, p.CompanyID, p.Version = "", "", 0
	p, err := m.store.PutPackage(p)
	if err != nil {
		fail(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, p)
}

// putPackageStart sets the channel the package's TVs open when switched on; allowed on Argos packages too.
func (m *Module) putPackageStart(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var in struct {
		Channel string `json:"startChannel"`
		Always  bool   `json:"startAlways"`
	}
	if !httpx.DecodeBodyMax(w, r, &in, 1<<12) {
		return
	}
	if in.Channel != "" && !m.hasChannel(in.Channel) {
		httpx.WriteError(w, http.StatusBadRequest, "that channel does not exist")
		return
	}
	p, err := m.store.SetPackageStart(id, in.Channel, in.Always)
	if err != nil {
		fail(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, p)
}

// hasChannel says whether a service of this agent has that id.
func (m *Module) hasChannel(id string) bool {
	if m.streams == nil {
		return false
	}
	for _, c := range m.streams.Channels() {
		if c.ID == id {
			return true
		}
	}
	return false
}

func (m *Module) deletePackage(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if cur, err := m.store.Package(id); err == nil && cur.ArgosPlan != "" {
		httpx.WriteError(w, http.StatusConflict, "the package comes from Argos: remove the plan in Argos")
		return
	}
	if err := m.store.DeletePackage(id); err != nil {
		fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (m *Module) listSubscribers(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limit, _ := strconv.Atoi(q.Get("limit"))
	v, err := m.store.Subscribers(SubscriberFilter{Query: q.Get("q"), State: q.Get("state"), Holder: q.Get("owner"), Limit: limit})
	if err != nil {
		fail(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, v)
}

func (m *Module) getSubscriber(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	v, err := m.store.Subscriber(id)
	if err != nil {
		fail(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, v)
}

func (m *Module) createSubscriber(w http.ResponseWriter, r *http.Request) {
	var v Subscriber
	if !httpx.DecodeBodyMax(w, r, &v, 1<<16) {
		return
	}
	// The panel creates Nodo-only subscribers; a link to Argos comes through the integration (contract §4.2 vincular).
	v.ArgosService, v.ArgosClient, v.ArgosCompany, v.Version = "", "", "", 0
	v.Owner = "" // a reseller's lines are sold from its own page
	defaults := v.Defaults
	v, err := m.store.CreateSubscriber(v, true)
	if err != nil {
		fail(w, err)
		return
	}
	if defaults != (DeviceDefaults{}) {
		if v, err = m.store.SetDeviceDefaults(v.ID, defaults); err != nil {
			fail(w, err)
			return
		}
	}
	httpx.WriteJSON(w, http.StatusCreated, v)
}

func (m *Module) updateSubscriber(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var v Subscriber
	if !httpx.DecodeBodyMax(w, r, &v, 1<<16) {
		return
	}
	defaults := v.Defaults // Nodo's own, for a linked subscriber too
	cur, err := m.store.Subscriber(id)
	if err != nil {
		fail(w, err)
		return
	}
	if cur.Linked() {
		// Argos owns the data, package and state of a linked subscriber (contract §1): only the note and how it
		// reaches the network (Nodo's) change here.
		cur.Note, cur.Access = v.Note, v.Access
		v = cur
	}
	v.ID, v.ArgosService, v.ArgosClient, v.ArgosCompany, v.Version = id, cur.ArgosService, cur.ArgosClient, cur.ArgosCompany, 0
	v, err = m.store.UpdateSubscriber(v)
	if err != nil {
		fail(w, err)
		return
	}
	if defaults != cur.Defaults {
		if v, err = m.store.SetDeviceDefaults(id, defaults); err != nil {
			fail(w, err)
			return
		}
	}
	if !m.store.CanWatch(v) {
		m.screens.kick(v.ID)
	}
	httpx.WriteJSON(w, http.StatusOK, v)
}

func (m *Module) setPassword(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var body struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if !httpx.DecodeBodyMax(w, r, &body, 1<<12) {
		return
	}
	cur, err := m.store.Subscriber(id)
	if err != nil {
		fail(w, err)
		return
	}
	if cur.Linked() {
		httpx.WriteError(w, http.StatusConflict, "Argos owns the credentials of this subscriber: ask Argos for a new password")
		return
	}
	if err := m.store.SetPassword(id, body.Username, body.Password, true); err != nil {
		fail(w, err)
		return
	}
	m.screens.kick(id)
	w.WriteHeader(http.StatusNoContent)
}

func (m *Module) deleteSubscriber(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if cur, err := m.store.Subscriber(id); err == nil && cur.Linked() {
		httpx.WriteError(w, http.StatusConflict, "the subscriber is linked to Argos: remove the service in Argos")
		return
	}
	if err := m.store.DeleteSubscriber(id); err != nil {
		fail(w, err)
		return
	}
	m.screens.kick(id)
	w.WriteHeader(http.StatusNoContent)
}

// ---- devices ----

func deviceFail(w http.ResponseWriter, err error) {
	if errors.Is(err, ErrLimit) {
		httpx.WriteError(w, http.StatusConflict, err.Error())
		return
	}
	fail(w, err)
}

func (m *Module) listDevices(w http.ResponseWriter, r *http.Request) {
	f := DeviceFilter{State: r.URL.Query().Get("state")}
	if v := r.URL.Query().Get("subscriber"); v != "" {
		f.Subscriber, _ = strconv.ParseInt(v, 10, 64)
	}
	list, err := m.store.Devices(f)
	if err != nil {
		fail(w, err)
		return
	}
	subs := map[int64]Subscriber{}
	for i, d := range list {
		sub, ok := subs[d.SubscriberID] // a waiting device has none: its network decides
		if !ok {
			sub, _ = m.store.Subscriber(d.SubscriberID)
			subs[d.SubscriberID] = sub
		}
		if m.store.Wireless(sub, d) {
			list[i].Link = AccessWireless
		}
	}
	httpx.WriteJSON(w, http.StatusOK, list)
}

// presetDevice enters the MAC of a box for a subscriber before it is installed.
func (m *Module) presetDevice(w http.ResponseWriter, r *http.Request) {
	var body struct {
		DeviceConfig
		MAC string `json:"mac"`
	}
	if !httpx.DecodeBodyMax(w, r, &body, 1<<12) {
		return
	}
	d, err := m.store.Preset(body.MAC, body.DeviceConfig)
	if err != nil {
		deviceFail(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, d)
}

// DeviceImportReport says what a list of MACs did.
type DeviceImportReport struct {
	Added  int      `json:"added"`
	Errors []string `json:"errors"`
}

// importDevices reads "mac,username[,label]" lines (the list that comes with a batch of boxes, with their owners).
func (m *Module) importDevices(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Data string `json:"data"`
	}
	if !httpx.DecodeBodyMax(w, r, &body, 2<<20) {
		return
	}
	rep := DeviceImportReport{Errors: []string{}}
	byUser := map[string]Subscriber{}
	subs, err := m.store.Subscribers(SubscriberFilter{})
	if err != nil {
		fail(w, err)
		return
	}
	for _, s := range subs {
		byUser[s.Username] = s
	}
	for n, line := range strings.Split(strings.ReplaceAll(body.Data, "\r", ""), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(strings.ToLower(line), "mac") || strings.HasPrefix(line, "#") {
			continue
		}
		f := strings.FieldsFunc(line, func(r rune) bool { return r == ',' || r == ';' || r == '\t' })
		if len(f) < 2 {
			rep.Errors = append(rep.Errors, fmt.Sprintf("line %d: mac,username[,label]", n+1))
			continue
		}
		sub, ok := byUser[strings.TrimSpace(f[1])]
		if !ok {
			rep.Errors = append(rep.Errors, fmt.Sprintf("line %d: no subscriber %q", n+1, strings.TrimSpace(f[1])))
			continue
		}
		c := DeviceConfig{SubscriberID: sub.ID}
		if len(f) > 2 {
			// For a site the third field is the room; for a home, the device's name.
			if sub.Kind == KindSite {
				c.Room = strings.TrimSpace(f[2])
			} else {
				c.Label = strings.TrimSpace(f[2])
			}
		}
		if _, err := m.store.Preset(f[0], c); err != nil {
			rep.Errors = append(rep.Errors, fmt.Sprintf("line %d: %v", n+1, err))
			continue
		}
		rep.Added++
		if len(rep.Errors) > 200 {
			break
		}
	}
	httpx.WriteJSON(w, http.StatusOK, rep)
}

// configureDevice enables a waiting device or changes an enabled one.
func (m *Module) configureDevice(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var c DeviceConfig
	if !httpx.DecodeBodyMax(w, r, &c, 1<<12) {
		return
	}
	d, err := m.store.Configure(id, c)
	if err != nil {
		deviceFail(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, d)
}

// deleteDevice revokes a device (its token stops working) and frees its MAC to register again.
func (m *Module) deleteDevice(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if err := m.store.DeleteDevice(id); err != nil {
		fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// SiteKeyView shows the public half of the signing key, which the app must carry.
type SiteKeyView struct {
	PublicKey string `json:"publicKey"`
	KeyID     string `json:"keyId"`
}

func (m *Module) getSiteKey(w http.ResponseWriter, _ *http.Request) {
	key, err := m.siteKey()
	if err != nil {
		fail(w, err)
		return
	}
	pub := key.Public().(ed25519.PublicKey)
	httpx.WriteJSON(w, http.StatusOK, SiteKeyView{PublicKey: base64.StdEncoding.EncodeToString(pub), KeyID: keyID(pub)})
}

// putSiteKey imports the operator's key, so every node signs with the key the app trusts.
func (m *Module) putSiteKey(w http.ResponseWriter, r *http.Request) {
	var body struct {
		PrivateKey string `json:"privateKey"`
	}
	if !httpx.DecodeBodyMax(w, r, &body, 1<<12) {
		return
	}
	pub, err := m.importKey(body.PrivateKey)
	if err != nil {
		fail(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, SiteKeyView{PublicKey: base64.StdEncoding.EncodeToString(pub), KeyID: keyID(pub)})
}

// ---- sites ----

func (m *Module) listSites(w http.ResponseWriter, _ *http.Request) {
	list, err := m.store.Sites()
	if err != nil {
		fail(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, list)
}

// putSite saves a hotel's networks, whether its TVs enable themselves, and its welcome.
func (m *Module) putSite(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var v Site
	if !httpx.DecodeBodyMax(w, r, &v, 1<<13) {
		return
	}
	v.SubscriberID = id
	saved, err := m.store.PutSite(v)
	if err != nil {
		fail(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, saved)
}

// ---- notices to Argos ----

func (m *Module) getOutbox(w http.ResponseWriter, _ *http.Request) {
	v, err := m.store.Outbox()
	if err != nil {
		fail(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, v)
}

// retryOutbox sends again the notices Argos refused, once the cause is fixed.
func (m *Module) retryOutbox(w http.ResponseWriter, _ *http.Request) {
	n, err := m.store.RetryFailed()
	if err != nil {
		fail(w, err)
		return
	}
	m.kickOutbox()
	httpx.WriteJSON(w, http.StatusOK, map[string]int{"retried": n})
}

// askArgosPassword asks Argos for a new password of a subscriber of Argos; the answer comes later through §4.1.
func (m *Module) askArgosPassword(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	sub, err := m.store.Subscriber(id)
	if err != nil {
		fail(w, err)
		return
	}
	if err := m.requestNewPassword(sub, "nodo"); err != nil {
		fail(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusAccepted, map[string]bool{"queued": true})
}

// linkSubscriber ties a subscriber of Nodo to an Argos service (contract §4.2); from then on Argos owns it.
func (m *Module) linkSubscriber(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var body struct {
		Service string `json:"service"`
	}
	if !httpx.DecodeBodyMax(w, r, &body, 1<<10) {
		return
	}
	v, err := m.Link(r.Context(), id, body.Service)
	if err != nil {
		fail(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, v)
}

// getSync is the outcome of the last reconciliation with Argos.
func (m *Module) getSync(w http.ResponseWriter, _ *http.Request) {
	_, _, r, err := m.store.syncState()
	if err != nil {
		fail(w, err)
		return
	}
	if r.Unknown == nil {
		r.Unknown, r.Missing, r.Problems = []string{}, []string{}, []string{}
	}
	httpx.WriteJSON(w, http.StatusOK, r)
}

// syncNow runs a full reconciliation now ("Conciliar ahora").
func (m *Module) syncNow(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Minute)
	defer cancel()
	httpx.WriteJSON(w, http.StatusOK, m.Reconcile(ctx, true))
}
