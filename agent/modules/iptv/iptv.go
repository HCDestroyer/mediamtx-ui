// Package iptv is the subscriber IPTV server: categories, bouquets, packages and subscribers (lines), served to
// players with the Xtream Codes API (player_api.php, get.php, xmltv.php, /live/...) on a listener of its own, apart
// from the panel. It streams through the core (the same hub as HTTP play), so a channel costs the same with one
// viewer or many.
//
// Lines can be migrated from another panel keeping their users, passwords, stream ids and category ids, so the
// players already set up keep working once the address points here.
package iptv

import (
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"nodo/agent/internal/audit"
	"nodo/agent/internal/module"
	"nodo/agent/internal/nodeinfo"
)

func init() { module.Register(&Module{}) }

// Config is the module's setup, in <data>/iptv.json.
type Config struct {
	// Listen is the address of the subscribers' listener (":8080"); empty means off.
	Listen string `json:"listen"`
	// ExtraPorts are more ports of the same listener, on the same address: players behind a network that allows
	// only port 80, or the port an old panel used, kept so its subscribers change nothing.
	ExtraPorts []int `json:"extraPorts,omitempty"`
	// PublicURLs are how subscribers reach this server from outside when it sits behind a reverse proxy or a NAT
	// ("https://tv.example", "http://203.0.113.5:25461"): the panel builds downloaded lists and copied links with
	// them. Players asking the server directly get links by the address they used, with or without this.
	PublicURLs []string `json:"publicUrls,omitempty"`
	// XtreamRelay are the ids, in the Nodo service's catalog, of the servers Nodo TV's «Otro servidor» may open
	// through this Nodo. Their addresses stay inside Nodo (service.go): the panel and the TVs see names and logos.
	XtreamRelay []string `json:"xtreamRelay,omitempty"`
	// XtreamRelayState is what the Nodo service said about each relay server: only in the panel's answers.
	XtreamRelayState []RelayAuth `json:"xtreamRelayState,omitempty"`
	// License is this Nodo's license from the Nodo service (service.go), which authorizes the relay's servers.
	License string `json:"license,omitempty"`
	// Blocks keep addresses and players out of the subscribers' listener (blocks.go).
	Blocks Blocks `json:"blocks"`
	// ServerName is what players show as the server; empty uses the node's own name (see serverName).
	ServerName string `json:"serverName,omitempty"`
	// SupportPhone appears on the TV when the service is cut and the account data cannot be read.
	SupportPhone string `json:"supportPhone,omitempty"`
	// MulticastNetworks are the networks multicast reaches (the IPTV VLANs): the app is told to prefer multicast
	// when it asks from one of them.
	MulticastNetworks []string `json:"multicastNetworks,omitempty"`
	// WirelessNetworks are where the wireless subscribers' equipment calls from: their devices get unicast by
	// default (HTTP-TS, then HLS), never multicast, unless the subscriber is set to fiber.
	WirelessNetworks []string `json:"wirelessNetworks,omitempty"`
	// CutChannel is the stream id of the operator's own channel (news of the service, how to pay) that a subscriber
	// cut for not paying can still watch from the payment screen; 0: none, a cut leaves no channel at all.
	CutChannel int64 `json:"cutChannel,omitempty"`
	// Payment is how subscribers pay, for the TV's payment screen and reminder (Argos's data wins when it sends it).
	Payment PaymentConfig `json:"payment"`
	// Argos is the connection with Argos (contract Argos ↔ Nodo).
	Argos ArgosConfig `json:"argos"`
	// GuideSources are XMLTV addresses (plain or .gz) for the guide of the days ahead; the EIT gives now and next.
	GuideSources []string `json:"guideSources,omitempty"`
	// Alerts go to the operator outside the panel: Telegram and/or a webhook.
	Alerts AlertsConfig `json:"alerts"`
	// MonoLogos hands the players the gallery's logos in black and white (logos_mono.go), for a lineup that looks
	// like one set; Nodo's own apps grey the logos at outside addresses too.
	MonoLogos bool `json:"monoLogos,omitempty"`
}

const configFile = "iptv.json"

func loadConfig(dir string) (Config, error) {
	var c Config
	data, err := os.ReadFile(filepath.Join(dir, configFile))
	if errors.Is(err, os.ErrNotExist) {
		return c, nil
	}
	if err != nil {
		return c, err
	}
	return c, json.Unmarshal(data, &c)
}

func saveConfig(dir string, c Config) error {
	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	tmp := filepath.Join(dir, configFile+".tmp")
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, filepath.Join(dir, configFile))
}

// maxExtraPorts keeps the list short: a few ports cover every case.
const maxExtraPorts = 8

// cleanPorts sorts the extra ports and refuses a bad or repeated one, or the main port again.
func cleanPorts(listen string, ports []int) ([]int, error) {
	if len(ports) > maxExtraPorts {
		return nil, fmt.Errorf("%w: up to %d extra ports", ErrInvalid, maxExtraPorts)
	}
	main := 0
	if _, p, err := net.SplitHostPort(listen); err == nil {
		main, _ = strconv.Atoi(p)
	}
	seen := map[int]bool{}
	out := make([]int, 0, len(ports))
	for _, p := range ports {
		if p < 1 || p > 65535 {
			return nil, fmt.Errorf("%w: port %d is not between 1 and 65535", ErrInvalid, p)
		}
		if p == main {
			return nil, fmt.Errorf("%w: port %d is already the main one", ErrInvalid, p)
		}
		if !seen[p] {
			seen[p] = true
			out = append(out, p)
		}
	}
	sort.Ints(out)
	if len(out) > 0 && listen == "" {
		return nil, fmt.Errorf("%w: extra ports need the main listener on", ErrInvalid)
	}
	return out, nil
}

// cleanPublicURLs keeps up to 5 http(s) addresses without a path, as origins ("https://tv.example:8443").
func cleanPublicURLs(in []string) ([]string, error) { return cleanOrigins(in, 5, "public addresses") }

// cleanCatalogIDs keeps up to 20 distinct catalog ids.
func cleanCatalogIDs(in []string) ([]string, error) {
	out := []string{}
	for _, id := range in {
		id = strings.TrimSpace(id)
		if id == "" || slices.Contains(out, id) {
			continue
		}
		if !catalogIDRe.MatchString(id) {
			return nil, fmt.Errorf("%w: %q is not a server of the Nodo service's list", ErrInvalid, id)
		}
		out = append(out, id)
	}
	if len(out) > 20 {
		return nil, fmt.Errorf("%w: up to 20 servers", ErrInvalid)
	}
	return out, nil
}

// cleanOrigins keeps up to max http(s) addresses without a path, as origins.
func cleanOrigins(in []string, max int, what string) ([]string, error) {
	out := []string{}
	for _, raw := range in {
		raw = strings.TrimRight(strings.TrimSpace(raw), "/")
		if raw == "" {
			continue
		}
		u, err := url.Parse(raw)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || (u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.User != nil {
			return nil, fmt.Errorf("%w: %q must be like https://tv.example or http://203.0.113.5:25461", ErrInvalid, raw)
		}
		o := u.Scheme + "://" + u.Host
		if !slices.Contains(out, o) {
			out = append(out, o)
		}
	}
	if len(out) > max {
		return nil, fmt.Errorf("%w: up to %d %s", ErrInvalid, max, what)
	}
	return out, nil
}

// PortState says whether one of the listener's ports is taking players.
type PortState struct {
	Port  int    `json:"port"`
	Main  bool   `json:"main,omitempty"`
	Up    bool   `json:"up"`
	Error string `json:"error,omitempty"`
}

func validListen(addr string) error {
	if addr == "" {
		return nil
	}
	if _, _, err := net.SplitHostPort(addr); err != nil {
		return fmt.Errorf("%w: listen must look like :8080 or 0.0.0.0:8080", ErrInvalid)
	}
	return nil
}

// Module is the IPTV server.
type Module struct {
	mono    monoCache // grey copies of gallery logos (logos_mono.go)
	ctx     context.Context
	log     *slog.Logger
	dir     string
	store   *Store
	streams module.Streams
	screens *screens
	// webhooks are the X-Webhook-Id values Argos sent lately (replay guard).
	webhooks replays
	limits   deviceLimits
	groupsFn func() []module.Group // replaces the multicast plan in tests

	outboxKick chan struct{}      // wakes the sender of notices to Argos
	epg        guide              // the XMLTV importer
	alerts     alerter            // what was told outside the panel
	stopOutbox context.CancelFunc // ends it
	outboxDone chan struct{}      // closed when it has ended
	sendMu     sync.Mutex         // one round of sending at a time
	accounts   statements         // Argos account statements, kept a few minutes
	audit      *audit.Log         // the agent's history, for changes Argos makes
	syncMu     sync.Mutex         // one reconciliation at a time

	mu     sync.Mutex
	cfg    Config
	blocks blocker
	server *http.Server
	ports  []PortState        // the listener's ports and whether each opened
	key    ed25519.PrivateKey // signs the site descriptor (device_api.go)

	service serviceState // the Nodo service's authorizations of the relay (service.go)

	ffmpeg string // the host's FFmpeg, for the photos of the kids channels (thumbs.go)
	thumbs thumbs

	radio radioState // where each radio station's stream really is (radio_relay.go)
}

// Name is the module's id.
func (m *Module) Name() string { return "iptv" }

// Setup opens the database and the configuration.
func (m *Module) Setup(h *module.Host) error {
	st, err := Open(h.DataDir)
	if err != nil {
		return err
	}
	cfg, err := loadConfig(h.DataDir)
	if err != nil {
		_ = st.Close()
		return fmt.Errorf("%s: %w", configFile, err)
	}
	m.ctx, m.log, m.dir, m.store, m.cfg, m.audit = h.Ctx, h.Log, h.DataDir, st, cfg, h.Audit
	m.blocks.set(cfg.Blocks)
	if h.Media != nil {
		m.ffmpeg = h.Media.FFmpeg
	}
	st.wireless = func(ip string) bool { return inNetworks(ip, m.config().WirelessNetworks) }
	st.deviceEvent = m.deviceEvent
	m.outboxKick = make(chan struct{}, 1)
	m.epg.kick = make(chan struct{}, 1)
	m.screens = newScreens()
	m.limits = newDeviceLimits()
	return nil
}

// Start opens the subscribers' listener once the channels exist.
func (m *Module) Start(s module.Streams) error {
	m.streams = s
	ctx, cancel := context.WithCancel(m.ctx)
	m.stopOutbox, m.outboxDone = cancel, make(chan struct{})
	go func() {
		defer close(m.outboxDone)
		var wg sync.WaitGroup
		wg.Add(1)
		go func() {
			defer wg.Done()
			m.runSync(ctx)
		}()
		wg.Add(1)
		go func() {
			defer wg.Done()
			m.runBilling(ctx)
		}()
		wg.Add(1)
		go func() {
			defer wg.Done()
			m.runThumbs(ctx)
		}()
		wg.Add(1)
		go func() {
			defer wg.Done()
			m.runGuide(ctx)
		}()
		wg.Add(1)
		go func() {
			defer wg.Done()
			m.runAlerts(ctx)
		}()
		wg.Add(1)
		go func() {
			defer wg.Done()
			m.runService(ctx)
		}()
		wg.Add(1)
		go func() {
			defer wg.Done()
			m.runAudience(ctx)
		}()
		m.runOutbox(ctx)
		wg.Wait()
	}()
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.listen(m.cfg.Listen, m.cfg.ExtraPorts)
}

// listen (re)starts the listener on addr and its extra ports; m.mu is held. The main address must open; an extra
// port that cannot (taken by another program) is reported in ports and does not stop the rest.
func (m *Module) listen(addr string, extra []int) error {
	if m.server != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		_ = m.server.Shutdown(ctx)
		cancel()
		m.server = nil
	}
	m.ports = nil
	if addr == "" {
		return nil
	}
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("IPTV listener %s: %w", addr, err)
	}
	host, mainPort, _ := net.SplitHostPort(addr)
	mp, _ := strconv.Atoi(mainPort)
	srv := &http.Server{Handler: m.Handler(), ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 2 * time.Minute, MaxHeaderBytes: 1 << 15}
	m.server = srv
	m.ports = []PortState{{Port: mp, Main: true, Up: true}}
	serve := func(l net.Listener) {
		m.log.Info("IPTV listening", "address", l.Addr().String())
		if err := srv.Serve(l); err != nil && !errors.Is(err, http.ErrServerClosed) {
			m.log.Error("IPTV listener stopped", "address", l.Addr().String(), "error", err)
		}
	}
	go serve(ln)
	for _, p := range extra {
		l, err := net.Listen("tcp", net.JoinHostPort(host, strconv.Itoa(p)))
		if err != nil {
			m.log.Warn("IPTV extra port did not open", "port", p, "error", err)
			m.ports = append(m.ports, PortState{Port: p, Error: err.Error()})
			continue
		}
		m.ports = append(m.ports, PortState{Port: p, Up: true})
		go serve(l)
	}
	return nil
}

// portStates copies the state of the listener's ports.
func (m *Module) portStates() []PortState {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]PortState(nil), m.ports...)
}

// Close stops the listener and closes the database.
func (m *Module) Close() {
	m.haltOutbox()
	m.mu.Lock()
	_ = m.listen("", nil)
	m.mu.Unlock()
	if m.store != nil {
		_ = m.store.Close()
	}
}

// config returns the current configuration.
func (m *Module) config() Config {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.cfg
}

// setConfig validates, saves and applies a configuration.
func (m *Module) setConfig(c Config) (Config, error) {
	c.ServerName = clean(c.ServerName, 80)
	c.SupportPhone = clean(c.SupportPhone, 40)
	if err := validListen(c.Listen); err != nil {
		return c, err
	}
	var perr error
	if c.ExtraPorts, perr = cleanPorts(c.Listen, c.ExtraPorts); perr != nil {
		return c, perr
	}
	if c.PublicURLs, perr = cleanPublicURLs(c.PublicURLs); perr != nil {
		return c, perr
	}
	if c.XtreamRelay, perr = cleanCatalogIDs(c.XtreamRelay); perr != nil {
		return c, perr
	}
	c.XtreamRelayState = nil
	c.License = clean(c.License, 200)
	if c.Blocks, perr = cleanBlocks(c.Blocks); perr != nil {
		return c, perr
	}
	if c.CutChannel < 0 {
		return c, fmt.Errorf("%w: the operator's channel must be a stream id", ErrInvalid)
	}
	var err error
	if c.Payment, err = cleanPayment(c.Payment); err != nil {
		return c, err
	}
	if c.Alerts, err = cleanAlerts(c.Alerts); err != nil {
		return c, err
	}
	if c.GuideSources, err = cleanSources(c.GuideSources); err != nil {
		return c, err
	}
	if c.MulticastNetworks, err = normalizeNetworks(c.MulticastNetworks); err != nil {
		return c, err
	}
	if c.WirelessNetworks, err = normalizeNetworks(c.WirelessNetworks); err != nil {
		return c, err
	}
	for _, e := range c.Argos.AllowIPs {
		if !allowedIP([]string{e}, strings.Split(e, "/")[0]) {
			return c, fmt.Errorf("%w: %q is not an address or network", ErrInvalid, e)
		}
	}
	if c.Argos.URL != "" && !strings.HasPrefix(c.Argos.URL, "https://") && !strings.HasPrefix(c.Argos.URL, "http://") {
		return c, fmt.Errorf("%w: the Argos address must start with https://", ErrInvalid)
	}
	if c.Argos.Enabled && (c.Argos.Token == "" || c.Argos.Secret == "") {
		return c, fmt.Errorf("%w: generate the token and the secret before turning the integration on", ErrInvalid)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if (c.Listen != m.cfg.Listen || !slices.Equal(c.ExtraPorts, m.cfg.ExtraPorts)) && m.streams != nil {
		if err := m.listen(c.Listen, c.ExtraPorts); err != nil {
			_ = m.listen(m.cfg.Listen, m.cfg.ExtraPorts)
			return c, err
		}
	}
	if err := saveConfig(m.dir, c); err != nil {
		return c, err
	}
	changed := strings.Join(c.GuideSources, "\n") != strings.Join(m.cfg.GuideSources, "\n")
	m.cfg = c
	m.blocks.set(c.Blocks)
	if changed && m.epg.kick != nil {
		m.kickGuide()
	}
	return c, nil
}

// ---- screens: streams at the same time per subscriber ----

// Session is one stream of a subscriber as the API reports it.
type Session struct {
	Subscriber int64  `json:"subscriberId"`
	Username   string `json:"username"`
	Channel    string `json:"channel"`
	IP         string `json:"ip"`
	// Agent is the player's User-Agent (IPTV Smarters, VLC, a TV), to tell players apart and block one.
	Agent string `json:"agent,omitempty"`
	Kind  string `json:"kind"` // ts, hls or multicast
	Since int64  `json:"since"`
}

type session struct {
	Session
	who    string // the viewer: a Nodo TV device ("device:<id>"), else the address
	seen   time.Time
	cancel context.CancelFunc // ts only: ends the connection
}

// screens counts the streams of each subscriber. A TS stream counts while its connection is open; an HLS stream
// while its playlist or segments keep being asked for; a multicast one, which Nodo sends once to the network for
// everyone, per device, while the app keeps renewing its permit.
type screens struct {
	mu   sync.Mutex
	now  func() time.Time
	byID map[int64]map[string]*session
}

const (
	hlsIdle   = 30 * time.Second
	mcastIdle = 150 * time.Second // the app renews every 60 s
)

func newScreens() *screens {
	return &screens{now: time.Now, byID: map[int64]map[string]*session{}}
}

func (s *screens) expire(list map[string]*session, now time.Time) {
	for k, v := range list {
		if (v.Kind == "hls" && now.Sub(v.seen) > hlsIdle) || (v.Kind == kindMulticast && now.Sub(v.seen) > mcastIdle) {
			delete(list, k)
		}
	}
}

// acquire records a stream of sub on channel from ip, by viewer who (see viewerOf). When the subscriber is at its
// limit, the oldest stream of the same viewer gives way (a TV that changes channel); otherwise it is refused. A Nodo
// TV device plays one channel at a time: its new HLS channel replaces the one before at once, so zapping never uses
// up the plan's screens. release must be called for TS.
func (s *screens) acquire(sub Subscriber, limit int, channel, ip, who, kind string, cancel context.CancelFunc) (release func(), ok bool) {
	key := kind + "\x00" + channel + "\x00" + who
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	list := s.byID[sub.ID]
	if list == nil {
		list = map[string]*session{}
		s.byID[sub.ID] = list
	}
	s.expire(list, now)
	if cur, ok := list[key]; ok && kind == "hls" {
		cur.seen, cur.IP = now, ip
		return func() {}, true
	}
	if kind == "hls" && strings.HasPrefix(who, "device:") {
		for k, v := range list {
			if v.who == who && v.Kind == "hls" {
				delete(list, k)
			}
		}
	}
	if len(list) >= limit {
		var oldest string
		for k, v := range list {
			if v.who == who && (oldest == "" || v.Since < list[oldest].Since) {
				oldest = k
			}
		}
		if oldest == "" {
			return nil, false
		}
		if c := list[oldest].cancel; c != nil {
			c()
		}
		delete(list, oldest)
	}
	v := &session{Session: Session{Subscriber: sub.ID, Username: sub.Username, Channel: channel, IP: ip, Kind: kind, Since: now.Unix()}, who: who, seen: now, cancel: cancel}
	list[key] = v
	return func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		if l := s.byID[sub.ID]; l != nil && l[key] == v {
			delete(l, key)
			if len(l) == 0 {
				delete(s.byID, sub.ID)
			}
		}
	}, true
}

const kindMulticast = "multicast"

func mcastKey(device int64) string { return kindMulticast + "\x00" + strconv.FormatInt(device, 10) }

// lease is a device's permit to play a channel by multicast. It is one screen per device: changing channel on the
// same device keeps it, and renewing it keeps it alive. At the limit it is refused; it never pushes out another
// device, since a multicast player cannot be stopped from here.
// tagAgent records the player's User-Agent on the subscriber's sessions from that address.
func (s *screens) tagAgent(sub int64, ip, agent string) {
	if agent == "" {
		return
	}
	if len(agent) > 160 {
		agent = agent[:160]
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, v := range s.byID[sub] {
		if v.IP == ip {
			v.Agent = agent
		}
	}
}

func (s *screens) lease(sub Subscriber, limit int, device int64, channel, ip string) bool {
	key := mcastKey(device)
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	list := s.byID[sub.ID]
	if list == nil {
		list = map[string]*session{}
		s.byID[sub.ID] = list
	}
	s.expire(list, now)
	if cur, ok := list[key]; ok {
		cur.seen, cur.Channel, cur.IP = now, channel, ip
		return true
	}
	if len(list) >= limit {
		return false
	}
	list[key] = &session{Session: Session{Subscriber: sub.ID, Username: sub.Username, Channel: channel, IP: ip, Kind: kindMulticast, Since: now.Unix()}, seen: now}
	return true
}

// unlease gives a device's multicast screen back (the app stopped or moved to HTTP).
func (s *screens) unlease(sub int64, device int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if l := s.byID[sub]; l != nil {
		delete(l, mcastKey(device))
		if len(l) == 0 {
			delete(s.byID, sub)
		}
	}
}

// count is the number of streams of a subscriber now.
func (s *screens) count(id int64) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	list := s.byID[id]
	s.expire(list, s.now())
	return len(list)
}

// list reports every stream.
func (s *screens) list() []Session {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	out := []Session{}
	for _, l := range s.byID {
		s.expire(l, now)
		for _, v := range l {
			out = append(out, v.Session)
		}
	}
	return out
}

// kick ends every stream of a subscriber (cut off, deleted, new password).
func (s *screens) kick(id int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, v := range s.byID[id] {
		if v.cancel != nil {
			v.cancel()
		}
	}
	delete(s.byID, id)
}

// serverName is the name players, apps and alerts give this server: the IPTV setting, else the node's own name
// (Settings > General), else empty.
func (m *Module) serverName(cfg Config) string {
	if cfg.ServerName != "" {
		return cfg.ServerName
	}
	return nodeinfo.Name(m.dir)
}
