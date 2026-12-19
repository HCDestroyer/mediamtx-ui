package iptv

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
)

// The operator's Nodo service (contract in .claude/plan/servicio-nodo.md) licenses each Nodo and authorizes, one by
// one, the Xtream servers its web app may reach through the relay (Config.XtreamRelay). Its answers are signed with an
// Ed25519 key, carry the request's nonce, and every authorization expires: Nodo asks again every day, reports the
// relay's use, and turns a server off on its own when its authorization ends. Without an answer it keeps what was
// authorized until then.
//
// The service's address and public key are set when a release is built (-X nodo/agent/modules/iptv.serviceURL=…,
// serviceKey=…), so they stay out of the source. A build without them cannot authorize servers.
var (
	serviceURL  = ""
	serviceKey  = "" // base64 of the service's Ed25519 public key
	nodoVersion = "dev"
)

// ErrService is a relay server the service refused, or could not be asked about.
var ErrService = errors.New("relay server not authorized")

const (
	nodoIDFile      = "nodo-id"
	relayAuthFile   = "relay-auth.json"
	relayCatFile    = "relay-catalog.json"
	relayLogoDir    = "relay-logos"
	relayLogoMax    = 128 << 10
	serviceSkew     = 10 * time.Minute
	serviceInterval = 24 * time.Hour
)

var (
	serviceClient = &http.Client{Timeout: 10 * time.Second}
	catalogIDRe   = regexp.MustCompile(`^[A-Za-z0-9_-]{1,40}$`)
)

// CatalogServer is a server of the service's catalog for this license. The operator and the viewers see its name and
// logo, and Nodo keeps its address to itself: nobody types, or is shown, an address.
type CatalogServer struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Server   string `json:"server"`
	Logo     string `json:"logo,omitempty"` // where the service has the logo; Nodo keeps a copy (relay-logos/<id>)
	LogoMIME string `json:"logoMime,omitempty"`
}

// RelayAuth is what the service last said about one server of the catalog.
type RelayAuth struct {
	ID        string `json:"id"`
	Name      string `json:"name,omitempty"` // from the catalog, for the panel
	Allowed   bool   `json:"allowed"`
	Until     int64  `json:"until,omitempty"`
	Code      string `json:"code,omitempty"`
	Message   string `json:"message,omitempty"`
	CheckedAt int64  `json:"checkedAt,omitempty"`
}

// active tells whether the relay may use the server now.
func (a RelayAuth) active(now time.Time) bool { return a.Allowed && a.Until > now.Unix() }

type relayUse struct{ bytes, sessions int64 }

// serviceState holds the catalog, the authorizations (relay-catalog.json, relay-auth.json) and the use not yet
// reported, all by catalog id.
type serviceState struct {
	// checking keeps reports one at a time: two at once would send the same use twice.
	checking sync.Mutex
	mu       sync.Mutex
	loaded   bool
	auth     map[string]RelayAuth
	use      map[string]relayUse
	catalog  []CatalogServer
	kick     chan struct{}
}

func (m *Module) serviceLoad() {
	s := &m.service
	if s.loaded {
		return
	}
	s.loaded = true
	s.auth, s.use = map[string]RelayAuth{}, map[string]relayUse{}
	if data, err := os.ReadFile(filepath.Join(m.dir, relayCatFile)); err == nil {
		_ = json.Unmarshal(data, &s.catalog)
	}
	if data, err := os.ReadFile(filepath.Join(m.dir, relayAuthFile)); err == nil {
		var list []RelayAuth
		if json.Unmarshal(data, &list) == nil {
			for _, a := range list {
				s.auth[a.ID] = a
			}
		}
	}
}

func writeJSONFile(path string, v any) {
	data, _ := json.MarshalIndent(v, "", "  ")
	if os.WriteFile(path+".tmp", data, 0o600) == nil {
		_ = os.Rename(path+".tmp", path)
	}
}

func (m *Module) serviceSave() {
	s := &m.service
	list := make([]RelayAuth, 0, len(s.auth))
	for _, a := range s.auth {
		list = append(list, a)
	}
	slices.SortFunc(list, func(a, b RelayAuth) int { return strings.Compare(a.ID, b.ID) })
	writeJSONFile(filepath.Join(m.dir, relayAuthFile), list)
}

// entry is the catalog entry with this id.
func (s *serviceState) entry(id string) (CatalogServer, bool) {
	for _, c := range s.catalog {
		if c.ID == id {
			return c, true
		}
	}
	return CatalogServer{}, false
}

// relayOriginOf is the address of a server the relay may reach now: chosen by the operator, in the catalog and
// authorized, unexpired.
func (m *Module) relayOriginOf(id string) (string, bool) {
	if id == "" || !slices.Contains(m.config().XtreamRelay, id) {
		return "", false
	}
	s := &m.service
	s.mu.Lock()
	defer s.mu.Unlock()
	m.serviceLoad()
	c, ok := s.entry(id)
	if !ok || !s.auth[id].active(time.Now()) {
		return "", false
	}
	return c.Server, true
}

// relayCount adds the relay's use of a server, for the next report.
func (m *Module) relayCount(id string, bytes, sessions int64) {
	s := &m.service
	s.mu.Lock()
	defer s.mu.Unlock()
	m.serviceLoad()
	u := s.use[id]
	u.bytes += bytes
	u.sessions += sessions
	s.use[id] = u
}

// relayStates is the authorization of each chosen server, with its name, for the panel.
func (m *Module) relayStates(ids []string) []RelayAuth {
	s := &m.service
	s.mu.Lock()
	defer s.mu.Unlock()
	m.serviceLoad()
	out := make([]RelayAuth, 0, len(ids))
	for _, id := range ids {
		a, ok := s.auth[id]
		if !ok {
			a = RelayAuth{ID: id}
		}
		if c, ok := s.entry(id); ok {
			a.Name = c.Name
		}
		out = append(out, a)
	}
	return out
}

// forgetRelay drops what the service said about servers the operator took off the list.
func (m *Module) forgetRelay(keep []string) {
	s := &m.service
	s.mu.Lock()
	defer s.mu.Unlock()
	m.serviceLoad()
	changed := false
	for id := range s.auth {
		if !slices.Contains(keep, id) {
			delete(s.auth, id)
			delete(s.use, id)
			changed = true
		}
	}
	if changed {
		m.serviceSave()
	}
}

// CatalogItem is a catalog server as the panel and the TVs see it: no address.
type CatalogItem struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Logo bool   `json:"logo,omitempty"`
}

func (m *Module) catalogItems() []CatalogItem {
	s := &m.service
	s.mu.Lock()
	defer s.mu.Unlock()
	m.serviceLoad()
	out := make([]CatalogItem, 0, len(s.catalog))
	for _, c := range s.catalog {
		out = append(out, CatalogItem{ID: c.ID, Name: c.Name, Logo: c.LogoMIME != ""})
	}
	return out
}

// inCatalog tells whether the service's catalog has the id.
func (m *Module) inCatalog(id string) bool {
	s := &m.service
	s.mu.Lock()
	defer s.mu.Unlock()
	m.serviceLoad()
	_, ok := s.entry(id)
	return ok
}

// activeRelayServers is what the TVs may pick: the chosen servers authorized now.
func (m *Module) activeRelayServers() []CatalogItem {
	ids := m.config().XtreamRelay
	s := &m.service
	s.mu.Lock()
	defer s.mu.Unlock()
	m.serviceLoad()
	out := []CatalogItem{}
	now := time.Now()
	for _, id := range ids {
		c, ok := s.entry(id)
		if ok && s.auth[id].active(now) {
			out = append(out, CatalogItem{ID: c.ID, Name: c.Name, Logo: c.LogoMIME != ""})
		}
	}
	return out
}

// relayLogo is the copy of a catalog server's logo.
func (m *Module) relayLogo(id string) (string, []byte, bool) {
	s := &m.service
	s.mu.Lock()
	c, ok := s.entry(id)
	s.mu.Unlock()
	if !ok || c.LogoMIME == "" || !catalogIDRe.MatchString(id) {
		return "", nil, false
	}
	data, err := os.ReadFile(filepath.Join(m.dir, relayLogoDir, id))
	if err != nil {
		return "", nil, false
	}
	return c.LogoMIME, data, true
}

// fetchLogo copies a catalog logo (an image of up to 128 KiB) and says its type, or "" when there is none.
func (m *Module) fetchLogo(ctx context.Context, id, src string) string {
	if src == "" || (!strings.HasPrefix(src, "https://") && !strings.HasPrefix(src, "http://")) {
		return ""
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, src, nil)
	if err != nil {
		return ""
	}
	resp, err := serviceClient.Do(req)
	if err != nil {
		return ""
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, relayLogoMax+1))
	if resp.StatusCode != http.StatusOK || err != nil || len(data) == 0 || len(data) > relayLogoMax {
		return ""
	}
	mime := http.DetectContentType(data)
	if strings.Contains(string(data[:min(len(data), 512)]), "<svg") {
		mime = "image/svg+xml"
	}
	if !strings.HasPrefix(mime, "image/") {
		return ""
	}
	dir := filepath.Join(m.dir, relayLogoDir)
	_ = os.MkdirAll(dir, 0o700)
	if os.WriteFile(filepath.Join(dir, id), data, 0o600) != nil {
		return ""
	}
	return mime
}

// fetchCatalog asks the service for this license's catalog, copies the logos and keeps it.
func (m *Module) fetchCatalog(ctx context.Context, license string) ([]CatalogItem, error) {
	a, err := m.serviceCall(ctx, license, "/api/v1/relay/catalog", serviceRequest{})
	if err != nil {
		return nil, err
	}
	out := []CatalogServer{}
	for _, c := range a.Catalog {
		o, err := cleanOrigins([]string{c.Server}, 1, "addresses")
		name := clean(c.Name, 80)
		if err != nil || len(o) != 1 || name == "" || !catalogIDRe.MatchString(c.ID) {
			continue
		}
		if slices.ContainsFunc(out, func(x CatalogServer) bool { return x.ID == c.ID }) {
			continue
		}
		e := CatalogServer{ID: c.ID, Name: name, Server: o[0], Logo: c.Logo}
		e.LogoMIME = m.fetchLogo(ctx, e.ID, e.Logo)
		out = append(out, e)
	}
	slices.SortFunc(out, func(a, b CatalogServer) int { return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)) })
	s := &m.service
	s.mu.Lock()
	m.serviceLoad()
	s.catalog = out
	writeJSONFile(filepath.Join(m.dir, relayCatFile), out)
	s.mu.Unlock()
	return m.catalogItems(), nil
}

// nodoID is this Nodo's own random identifier, made the first time it is needed and kept in the data folder.
func (m *Module) nodoID() string {
	p := filepath.Join(m.dir, nodoIDFile)
	if b, err := os.ReadFile(p); err == nil && len(strings.TrimSpace(string(b))) >= 16 {
		return strings.TrimSpace(string(b))
	}
	id := randomHex(16)
	_ = os.WriteFile(p, []byte(id+"\n"), 0o600)
	return id
}

func randomHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

type serviceServer struct {
	ID       string `json:"id"`
	Bytes    int64  `json:"bytes,omitempty"`
	Sessions int64  `json:"sessions,omitempty"`
}

type serviceRequest struct {
	Nodo    string          `json:"nodo"`
	Version string          `json:"version"`
	Nonce   string          `json:"nonce"`
	Time    int64           `json:"time"`
	ID      string          `json:"id,omitempty"`
	Servers []serviceServer `json:"servers,omitempty"`
}

type serviceAnswer struct {
	Nodo    string          `json:"nodo"`
	Nonce   string          `json:"nonce"`
	Time    int64           `json:"time"`
	ID      string          `json:"id"`
	Allowed bool            `json:"allowed"`
	Until   int64           `json:"until"`
	Code    string          `json:"code"`
	Message string          `json:"message"`
	Servers []RelayAuth     `json:"servers"`
	Catalog []CatalogServer `json:"catalog"`
}

// serviceCall sends a request and returns the answer once its signature, nonce, Nodo and time check out.
func (m *Module) serviceCall(ctx context.Context, license, path string, req serviceRequest) (serviceAnswer, error) {
	var a serviceAnswer
	key, err := base64.StdEncoding.DecodeString(serviceKey)
	if serviceURL == "" || err != nil || len(key) != ed25519.PublicKeySize {
		return a, fmt.Errorf("%w: this Nodo build cannot ask the Nodo service", ErrService)
	}
	if license == "" {
		return a, fmt.Errorf("%w: write this Nodo's license first", ErrService)
	}
	req.Nodo, req.Version, req.Nonce, req.Time = m.nodoID(), nodoVersion, randomHex(16), time.Now().Unix()
	body, _ := json.Marshal(req)
	hr, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(serviceURL, "/")+path, bytes.NewReader(body))
	if err != nil {
		return a, fmt.Errorf("%w: %v", ErrService, err)
	}
	hr.Header.Set("Content-Type", "application/json")
	hr.Header.Set("Accept", "application/json")
	hr.Header.Set("Authorization", "Bearer "+license)
	resp, err := serviceClient.Do(hr)
	if err != nil {
		return a, fmt.Errorf("%w: the Nodo service did not answer", ErrService)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return a, fmt.Errorf("%w: the Nodo service did not answer", ErrService)
	}
	switch {
	case resp.StatusCode == http.StatusUnauthorized:
		return a, fmt.Errorf("%w: the Nodo service does not know this license", ErrService)
	case resp.StatusCode != http.StatusOK:
		return a, fmt.Errorf("%w: the Nodo service answered %d", ErrService, resp.StatusCode)
	}
	sig, err := base64.StdEncoding.DecodeString(resp.Header.Get("X-Nodo-Firma"))
	if err != nil || !ed25519.Verify(ed25519.PublicKey(key), raw, sig) {
		return a, fmt.Errorf("%w: the answer is not signed by the Nodo service", ErrService)
	}
	if json.Unmarshal(raw, &a) != nil || a.Nodo != req.Nodo || a.Nonce != req.Nonce {
		return a, fmt.Errorf("%w: the answer does not belong to this request", ErrService)
	}
	if d := time.Since(time.Unix(a.Time, 0)); d > serviceSkew || d < -serviceSkew {
		return a, fmt.Errorf("%w: the clocks of this Nodo and the service differ by more than 10 minutes", ErrService)
	}
	return a, nil
}

// authorizeRelay asks the service about every server of next that is not in current, before it is saved.
func (m *Module) authorizeRelay(ctx context.Context, license string, current, next []string) error {
	for _, id := range next {
		if slices.Contains(current, id) {
			continue
		}
		a, err := m.serviceCall(ctx, license, "/api/v1/relay/authorize", serviceRequest{ID: id})
		if err != nil {
			return fmt.Errorf("%s: %w", id, err)
		}
		if a.ID != id {
			return fmt.Errorf("%w: %s: the answer is about another server", ErrService, id)
		}
		auth := RelayAuth{ID: id, Allowed: a.Allowed, Until: a.Until, Code: clean(a.Code, 40), Message: clean(a.Message, 200), CheckedAt: time.Now().Unix()}
		if !auth.active(time.Now()) {
			msg := auth.Message
			if msg == "" {
				msg = "not allowed"
			}
			return fmt.Errorf("%w: %s: %s", ErrService, id, msg)
		}
		s := &m.service
		s.mu.Lock()
		m.serviceLoad()
		s.auth[id] = auth
		m.serviceSave()
		s.mu.Unlock()
	}
	return nil
}

// checkRelay asks the service about every listed server, with the use since the last report.
func (m *Module) checkRelay(ctx context.Context) error {
	cfg := m.config()
	servers := cfg.XtreamRelay
	if len(servers) == 0 {
		return nil
	}
	s := &m.service
	s.checking.Lock()
	defer s.checking.Unlock()
	s.mu.Lock()
	m.serviceLoad()
	sent := map[string]relayUse{}
	list := make([]serviceServer, 0, len(servers))
	for _, srv := range servers {
		u := s.use[srv]
		sent[srv] = u
		list = append(list, serviceServer{ID: srv, Bytes: u.bytes, Sessions: u.sessions})
	}
	s.mu.Unlock()
	a, err := m.serviceCall(ctx, cfg.License, "/api/v1/relay/check", serviceRequest{Servers: list})
	if err != nil {
		return err // what was authorized stays until it expires; the use goes in the next report
	}
	now := time.Now()
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, srv := range servers {
		auth := RelayAuth{ID: srv, Code: "sin_respuesta", Message: "El servicio no respondió por este servidor.", CheckedAt: now.Unix()}
		for _, got := range a.Servers {
			if got.ID == srv {
				auth = RelayAuth{ID: srv, Allowed: got.Allowed, Until: got.Until, Code: clean(got.Code, 40), Message: clean(got.Message, 200), CheckedAt: now.Unix()}
			}
		}
		s.auth[srv] = auth
		u := s.use[srv]
		u.bytes -= sent[srv].bytes
		u.sessions -= sent[srv].sessions
		s.use[srv] = u
	}
	m.serviceSave()
	return nil
}

// runService checks the relay's servers a minute after start, every day, and when the license or the list changes.
func (m *Module) runService(ctx context.Context) {
	s := &m.service
	s.mu.Lock()
	if s.kick == nil {
		s.kick = make(chan struct{}, 1)
	}
	kick := s.kick
	s.mu.Unlock()
	timer := time.NewTimer(time.Minute)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		case <-kick:
		}
		if lic := m.config().License; lic != "" && serviceURL != "" {
			if _, err := m.fetchCatalog(ctx, lic); err != nil {
				m.log.Warn("catalog not read from the Nodo service", "error", err)
			}
		}
		if err := m.checkRelay(ctx); err != nil && len(m.config().XtreamRelay) > 0 {
			m.log.Warn("relay servers not checked with the Nodo service", "error", err)
		}
		if !timer.Stop() {
			select {
			case <-timer.C:
			default:
			}
		}
		timer.Reset(serviceInterval)
	}
}

// kickService asks for a check soon (the license changed).
func (m *Module) kickService() {
	s := &m.service
	s.mu.Lock()
	k := s.kick
	s.mu.Unlock()
	if k != nil {
		select {
		case k <- struct{}{}:
		default:
		}
	}
}
