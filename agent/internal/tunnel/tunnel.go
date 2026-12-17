// Package tunnel runs WireGuard tunnels between this agent and remote sites ("Túneles"), so channels can travel
// encrypted between Nodo servers without a VPN router in the middle. Nodo owns exactly one kernel interface,
// nodo-wg, and the routes on it; it never touches any other interface. IPv4 only. Both ends configure themselves:
//
//   - Server: "Activar servidor" needs no input. The port (51820, or the next free one), the tunnel subnet (the
//     first 10.255.N.0/24 that does not collide with this host), the keys, the networks the sites may reach (the
//     host's own LAN subnets) and the public endpoint (best effort: the source address of the default route; behind
//     NAT the user writes the edge router's public address) are chosen automatically and can be changed later.
//   - Site: only a name. Its tunnel address comes from the subnet. For another Nodo the server issues a join code;
//     for a MikroTik or a Linux box it prints the configuration to paste (with a key pair generated here, shown
//     once and never stored).
//   - Client: paste the join code and press one button. The code carries a bootstrap key so the tunnel comes up at
//     once; through the tunnel the client then registers: it sends a key it generated itself (the bootstrap key
//     stops working) and the LAN subnets behind it, which the server validates and routes to it. Registration goes
//     to a small listener the server binds to its tunnel address only (not to the agent's API, which may listen on
//     localhost), authenticated by the site's tunnel address (WireGuard guarantees it) and a secret from the code.
//
// The state lives in nodo.db and is restored when the agent starts.
package tunnel

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"golang.zx2c4.com/wireguard/wgctrl/wgtypes"
)

const (
	// Interface is the only network interface this package creates, changes or deletes.
	Interface = "nodo-wg"
	// MTU leaves room for the WireGuard overhead on a 1500-byte path; an SRT packet (1316 + headers) fits.
	MTU = 1420
	// DefaultPort is tried first when the server is enabled; the next free UDP port is taken if it is busy.
	DefaultPort = 51820
	// KeepAlive keeps the NAT mapping of a client or a site open (seconds).
	KeepAlive = 25
	// upWithin is how recent the last handshake must be to call a peer up: WireGuard renews keys every 2 minutes
	// while traffic flows, and the keep-alive makes traffic every 25 s.
	upWithin = 3 * time.Minute
	maxName  = 40
	maxSites = 250
	maxNets  = 32
)

// rotateDelay: the server applies a registered key this long after answering, so the answer still leaves through
// the tunnel under the old key; the client switches a moment later. firstTry delays the first registration so the
// handshake can happen. Variables so tests can shorten them.
var (
	rotateDelay  = time.Second
	clientSwitch = 2 * time.Second
	firstTry     = time.Second
)

// Modes.
const (
	ModeOff    = ""
	ModeServer = "server"
	ModeClient = "client"
)

// Kinds of remote sites: what the configuration for the other side looks like.
const (
	KindNodo     = "nodo"
	KindMikroTik = "mikrotik"
	KindLinux    = "linux"
)

// Errors the API turns into status codes.
var (
	ErrInvalid   = errors.New("invalid")
	ErrNotFound  = errors.New("no such site")
	ErrMode      = errors.New("wrong mode")
	ErrForbidden = errors.New("forbidden")
)

func invalid(format string, a ...any) error {
	return fmt.Errorf("%w: %s", ErrInvalid, fmt.Sprintf(format, a...))
}

// State is what is persisted (in nodo.db, mode 0600). It holds this node's private key: never in an API answer.
type State struct {
	Mode       string `json:"mode"`
	PrivateKey string `json:"privateKey,omitempty"`
	ListenPort int    `json:"listenPort,omitempty"` // server only (a client lets the kernel pick)
	Address    string `json:"address,omitempty"`    // this node's tunnel address with the subnet, e.g. 10.255.0.1/24

	// Server.
	Endpoint     string   `json:"endpoint,omitempty"` // public host[:port] typed by the user; empty = detected
	Networks     []string `json:"networks,omitempty"` // networks of this server the sites reach through the tunnel
	NetworksAuto bool     `json:"networksAuto,omitempty"`
	Sites        []Site   `json:"sites,omitempty"`

	// Client.
	Server *ServerPeer `json:"server,omitempty"`
}

// Site is a remote side of the server.
type Site struct {
	ID         string   `json:"id"`
	Name       string   `json:"name"`
	Kind       string   `json:"kind"`
	PublicKey  string   `json:"publicKey"`
	TunnelIP   string   `json:"tunnelIP"`
	Networks   []string `json:"networks,omitempty"` // networks behind the site, routed to it
	Created    int64    `json:"created"`
	TokenHash  string   `json:"tokenHash,omitempty"` // sha256 of the registration secret (Nodo sites)
	Registered bool     `json:"registered,omitempty"`
	Notice     string   `json:"notice,omitempty"` // networks refused at registration, and why
}

// ServerPeer is the server a client joined, and the client's registration.
type ServerPeer struct {
	PublicKey   string   `json:"publicKey"`
	Endpoint    string   `json:"endpoint"` // host:port
	Allowed     []string `json:"allowed"`  // routed through the tunnel: the tunnel subnet + the server's networks
	RegisterURL string   `json:"registerURL"`
	Token       string   `json:"token"`
	Announce    []string `json:"announce,omitempty"` // this client's networks offered to the server
	AutoNets    bool     `json:"autoNets,omitempty"`
	PendingKey  string   `json:"pendingKey,omitempty"` // generated here, sent at registration, used once accepted
	Registered  bool     `json:"registered,omitempty"`
	Notice      string   `json:"notice,omitempty"`
}

// ServerSettings enables or changes the server. Every field is optional: zero means "choose automatically".
type ServerSettings struct {
	ListenPort int       `json:"listenPort,omitempty"`
	Address    string    `json:"address,omitempty"`
	Endpoint   string    `json:"endpoint,omitempty"`
	Networks   *[]string `json:"networks,omitempty"` // nil = this host's LAN subnets
}

// SiteInput adds a site: only the name is required (kind defaults to nodo).
type SiteInput struct {
	Name     string   `json:"name"`
	Kind     string   `json:"kind,omitempty"`
	Networks []string `json:"networks,omitempty"` // MikroTik/Linux only; a Nodo announces its own
}

// RemoteConfig is what the remote side needs, shown once (it holds a private key).
type RemoteConfig struct {
	Kind        string `json:"kind"`
	Text        string `json:"text"`
	PortForward string `json:"portForward"`
	Warning     string `json:"warning,omitempty"`
}

// Store persists the state.
type Store interface {
	Load() (State, error)
	Save(State) error
}

// Manager owns the state and applies it to the kernel.
type Manager struct {
	mu    sync.Mutex
	st    State
	store Store
	k     Kernel
	now   func() time.Time
	http  *http.Client

	applyErr string            // last error applying the state, for the status page (never fatal)
	prev     map[string]sample // per public key, for the rates

	// server: the registration listener on the tunnel address
	regSrv  *http.Server
	regAddr string
	// client: the registration loop, and which key the device runs with while unregistered
	regCancel  context.CancelFunc
	usePending bool

	// server: the consumption history of this node and its sites (metrics.go)
	metrics metricsState
}

type sample struct {
	at     time.Time
	rx, tx int64
}

// New loads the state; call Restore to bring the tunnel up.
func New(store Store, k Kernel) (*Manager, error) {
	st, err := store.Load()
	if err != nil {
		return nil, err
	}
	return &Manager{st: st, store: store, k: k, now: time.Now, prev: map[string]sample{}, http: &http.Client{Timeout: 10 * time.Second}}, nil
}

// Restore applies the saved state at start-up. A failure (no WireGuard in the kernel, not root) is reported in
// the status, never fatal for the agent.
func (m *Manager) Restore() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.st.Mode == ModeOff {
		return nil
	}
	err := m.apply(m.st)
	m.setApplied(err)
	if err == nil {
		m.afterLocked()
	}
	return err
}

// Close stops the background parts (the interface stays up: the tunnel outlives an agent restart).
func (m *Manager) Close() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.stopRegistrar()
	m.stopRegLoop()
}

func (m *Manager) setApplied(err error) {
	m.applyErr = ""
	if err != nil {
		m.applyErr = err.Error()
	}
}

// apply turns a state into the kernel configuration.
func (m *Manager) apply(st State) error {
	if st.Mode == ModeOff {
		return m.k.Down()
	}
	if err := m.k.Available(); err != nil {
		return err
	}
	cfg, err := deviceConfig(st, m.usePending)
	if err != nil {
		return err
	}
	return m.k.Up(cfg)
}

func deviceConfig(st State, usePending bool) (DeviceConfig, error) {
	keyStr := st.PrivateKey
	if usePending && st.Server != nil && st.Server.PendingKey != "" {
		keyStr = st.Server.PendingKey
	}
	key, err := wgtypes.ParseKey(keyStr)
	if err != nil {
		return DeviceConfig{}, fmt.Errorf("the tunnel key is damaged: %w", err)
	}
	addr, err := netip.ParsePrefix(st.Address)
	if err != nil {
		return DeviceConfig{}, err
	}
	cfg := DeviceConfig{PrivateKey: key, ListenPort: st.ListenPort, Address: addr}
	switch st.Mode {
	case ModeServer:
		for _, s := range st.Sites {
			pk, err := wgtypes.ParseKey(s.PublicKey)
			if err != nil {
				return cfg, fmt.Errorf("site %s: %w", s.Name, err)
			}
			allowed := []netip.Prefix{netip.PrefixFrom(netip.MustParseAddr(s.TunnelIP), 32)}
			for _, n := range s.Networks {
				p := netip.MustParsePrefix(n)
				allowed = append(allowed, p)
				cfg.Routes = append(cfg.Routes, p)
			}
			cfg.Peers = append(cfg.Peers, PeerConfig{PublicKey: pk, AllowedIPs: allowed})
		}
	case ModeClient:
		sp := st.Server
		if sp == nil {
			return cfg, errors.New("no server configured")
		}
		pk, err := wgtypes.ParseKey(sp.PublicKey)
		if err != nil {
			return cfg, err
		}
		peer := PeerConfig{PublicKey: pk, Endpoint: sp.Endpoint, KeepAlive: KeepAlive * time.Second}
		for _, n := range sp.Allowed {
			p := netip.MustParsePrefix(n)
			peer.AllowedIPs = append(peer.AllowedIPs, p)
			if p != addr.Masked() { // the tunnel subnet is already connected through the address
				cfg.Routes = append(cfg.Routes, p)
			}
		}
		cfg.Peers = []PeerConfig{peer}
	}
	return cfg, nil
}

// commit applies and saves a new state; when it cannot be applied, the previous one stays (saved and applied).
func (m *Manager) commit(st State) error {
	if err := m.apply(st); err != nil {
		if m.st.Mode != ModeOff {
			_ = m.apply(m.st)
		} else {
			_ = m.k.Down()
		}
		return err
	}
	if err := m.store.Save(st); err != nil {
		_ = m.apply(m.st)
		return err
	}
	m.st, m.applyErr = st, ""
	m.afterLocked()
	return nil
}

// afterLocked starts or stops the background part of the current mode.
func (m *Manager) afterLocked() {
	switch m.st.Mode {
	case ModeServer:
		m.stopRegLoop()
		m.startRegistrar()
	case ModeClient:
		m.stopRegistrar()
		if m.st.Server != nil && !m.st.Server.Registered {
			m.startRegLoop()
		}
	default:
		m.stopRegistrar()
		m.stopRegLoop()
	}
}

// ---- server ----

// EnableServer turns the server on, or changes its settings; empty fields are chosen automatically.
func (m *Manager) EnableServer(in ServerSettings) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.st.Mode == ModeClient {
		return fmt.Errorf("%w: this node joined another server; leave it first", ErrMode)
	}
	st := cloneState(m.st)
	routes, err := m.k.HostRoutes()
	if err != nil {
		return fmt.Errorf("cannot read the routes of this host: %w", err)
	}

	port := in.ListenPort
	switch {
	case port == 0 && st.ListenPort != 0:
		port = st.ListenPort
	case port == 0:
		if port = m.freePort(); port == 0 {
			return invalid("no free UDP port near %d", DefaultPort)
		}
	case port < 1 || port > 65535:
		return invalid("the port must be between 1 and 65535")
	}

	var addr netip.Prefix
	switch {
	case strings.TrimSpace(in.Address) != "":
		if addr, err = parseAddress(in.Address); err != nil {
			return err
		}
		for _, r := range routes {
			if r.Bits() > 0 && r.Overlaps(addr.Masked()) {
				return invalid("the tunnel subnet %s overlaps %s, already used by this host", addr.Masked(), r)
			}
		}
	case st.Address != "":
		addr = netip.MustParsePrefix(st.Address)
	default:
		if addr, err = freeSubnet(routes); err != nil {
			return err
		}
	}
	if st.Address != "" && len(st.Sites) > 0 && addr.Masked() != netip.MustParsePrefix(st.Address).Masked() {
		return invalid("the tunnel subnet cannot change while there are sites (their addresses come from it)")
	}

	endpoint := strings.TrimSpace(in.Endpoint)
	if endpoint != "" {
		if _, _, err := splitEndpoint(endpoint, port); err != nil {
			return err
		}
	}

	var nets []netip.Prefix
	auto := in.Networks == nil
	if auto {
		local, err := m.k.LocalNetworks()
		if err != nil {
			return fmt.Errorf("cannot read the networks of this host: %w", err)
		}
		for _, n := range local {
			if !n.Overlaps(addr.Masked()) {
				nets = append(nets, n)
			}
		}
	} else if nets, err = parseNetworks(*in.Networks); err != nil {
		return err
	}
	for _, n := range nets {
		if n.Overlaps(addr.Masked()) {
			return invalid("network %s overlaps the tunnel subnet %s", n, addr.Masked())
		}
	}
	for _, s := range st.Sites {
		if err := checkSiteNets(mustPrefixes(s.Networks), nets, st.Sites, s.ID, addr); err != nil {
			return err
		}
	}
	if st.PrivateKey == "" {
		k, err := wgtypes.GeneratePrivateKey()
		if err != nil {
			return err
		}
		st.PrivateKey = k.String()
	}
	st.Mode, st.ListenPort, st.Address, st.Endpoint = ModeServer, port, addr.String(), endpoint
	st.Networks, st.NetworksAuto = prefixStrings(nets), auto
	return m.commit(st)
}

func (m *Manager) freePort() int {
	for p := DefaultPort; p < DefaultPort+100; p++ {
		if m.k.UDPPortFree(p) {
			return p
		}
	}
	return 0
}

// freeSubnet is the first 10.255.N.0/24 that collides with no route of this host; the server takes .1.
func freeSubnet(routes []netip.Prefix) (netip.Prefix, error) {
	for n := 0; n < 256; n++ {
		p := netip.PrefixFrom(netip.AddrFrom4([4]byte{10, 255, byte(n), 0}), 24)
		free := true
		for _, r := range routes {
			if r.Bits() > 0 && r.Overlaps(p) {
				free = false
				break
			}
		}
		if free {
			return netip.PrefixFrom(netip.AddrFrom4([4]byte{10, 255, byte(n), 1}), 24), nil
		}
	}
	return netip.Prefix{}, invalid("no free 10.255.N.0/24 subnet on this host; type the tunnel address")
}

// AddSite registers a site and returns the configuration for its side (shown once).
func (m *Manager) AddSite(in SiteInput) (Site, RemoteConfig, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.st.Mode != ModeServer {
		return Site{}, RemoteConfig{}, fmt.Errorf("%w: turn the server on first", ErrMode)
	}
	name := strings.TrimSpace(in.Name)
	if name == "" || utf8.RuneCountInString(name) > maxName {
		return Site{}, RemoteConfig{}, invalid("the name must have 1 to %d characters", maxName)
	}
	for _, s := range m.st.Sites {
		if strings.EqualFold(s.Name, name) {
			return Site{}, RemoteConfig{}, invalid("there is already a site called %s", s.Name)
		}
	}
	if len(m.st.Sites) >= maxSites {
		return Site{}, RemoteConfig{}, invalid("at most %d sites", maxSites)
	}
	kind := in.Kind
	if kind == "" {
		kind = KindNodo
	}
	if kind != KindNodo && kind != KindMikroTik && kind != KindLinux {
		return Site{}, RemoteConfig{}, invalid("the kind must be nodo, mikrotik or linux")
	}
	addr := netip.MustParsePrefix(m.st.Address)
	var nets []netip.Prefix
	if kind != KindNodo { // a Nodo announces its networks itself when it registers
		var err error
		if nets, err = parseNetworks(in.Networks); err != nil {
			return Site{}, RemoteConfig{}, err
		}
		if err := checkSiteNets(nets, mustPrefixes(m.st.Networks), m.st.Sites, "", addr); err != nil {
			return Site{}, RemoteConfig{}, err
		}
		if err := m.checkHostRoutes(nets); err != nil {
			return Site{}, RemoteConfig{}, err
		}
	}
	ip, err := freeAddress(addr, m.st.Sites)
	if err != nil {
		return Site{}, RemoteConfig{}, err
	}
	priv, err := wgtypes.GeneratePrivateKey()
	if err != nil {
		return Site{}, RemoteConfig{}, err
	}
	site := Site{ID: newID(name, m.st.Sites), Name: name, Kind: kind, PublicKey: priv.PublicKey().String(), TunnelIP: ip.String(), Networks: prefixStrings(nets), Created: m.now().Unix()}
	var token string
	if kind == KindNodo {
		token = randomToken()
		site.TokenHash = hashToken(token)
	}
	st := cloneState(m.st)
	st.Sites = append(st.Sites, site)
	if err := m.commit(st); err != nil {
		return Site{}, RemoteConfig{}, err
	}
	return site, m.remoteConfig(site, priv, token), nil
}

// RegenerateSite gives a site a new key pair (the old one stops working) and returns its new configuration; a
// Nodo site gets a new join code and registers again.
func (m *Manager) RegenerateSite(id string) (RemoteConfig, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.st.Mode != ModeServer {
		return RemoteConfig{}, fmt.Errorf("%w: the server is off", ErrMode)
	}
	st := cloneState(m.st)
	i := siteIndex(st.Sites, id)
	if i < 0 {
		return RemoteConfig{}, ErrNotFound
	}
	priv, err := wgtypes.GeneratePrivateKey()
	if err != nil {
		return RemoteConfig{}, err
	}
	st.Sites[i].PublicKey = priv.PublicKey().String()
	var token string
	if st.Sites[i].Kind == KindNodo {
		token = randomToken()
		st.Sites[i].TokenHash, st.Sites[i].Registered = hashToken(token), false
	}
	if err := m.commit(st); err != nil {
		return RemoteConfig{}, err
	}
	return m.remoteConfig(m.st.Sites[i], priv, token), nil
}

// RemoveSite deletes a site: its peer and routes go away.
func (m *Manager) RemoveSite(id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	st := cloneState(m.st)
	i := siteIndex(st.Sites, id)
	if i < 0 {
		return ErrNotFound
	}
	st.Sites = append(st.Sites[:i], st.Sites[i+1:]...)
	return m.commit(st)
}

// RegisterRequest is what a joined Nodo sends through the tunnel.
type RegisterRequest struct {
	Token     string   `json:"token"`
	PublicKey string   `json:"publicKey,omitempty"` // the key the client generated; replaces the bootstrap key
	Networks  []string `json:"networks"`
}

// Refused is a network the server did not route to the site.
type Refused struct {
	Network string `json:"network"`
	Reason  string `json:"reason"`
}

// RegisterResponse answers a registration.
type RegisterResponse struct {
	Accepted []string  `json:"accepted"`
	Refused  []Refused `json:"refused,omitempty"`
}

// Register handles a site's registration. from is the source address of the request: it must be the site's
// tunnel address, which only that site's WireGuard key can use.
func (m *Manager) Register(from netip.Addr, req RegisterRequest) (RegisterResponse, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.st.Mode != ModeServer {
		return RegisterResponse{}, ErrForbidden
	}
	i := -1
	for j, s := range m.st.Sites {
		if s.TunnelIP == from.Unmap().String() {
			i = j
		}
	}
	if i < 0 || m.st.Sites[i].TokenHash == "" || subtle.ConstantTimeCompare([]byte(hashToken(req.Token)), []byte(m.st.Sites[i].TokenHash)) != 1 {
		return RegisterResponse{}, ErrForbidden
	}
	st := cloneState(m.st)
	site := &st.Sites[i]
	addr := netip.MustParsePrefix(st.Address)
	routes, err := m.k.HostRoutes()
	if err != nil {
		return RegisterResponse{}, err
	}
	var resp RegisterResponse
	var accepted []netip.Prefix
	offered, _ := parseLoose(req.Networks, maxNets)
	for _, n := range offered {
		if why := m.refuse(n, accepted, st, site.ID, addr, routes); why != "" {
			resp.Refused = append(resp.Refused, Refused{Network: n.String(), Reason: why})
			continue
		}
		accepted = append(accepted, n)
	}
	before := *site
	site.Networks = prefixStrings(accepted)
	resp.Accepted = append([]string{}, site.Networks...)
	site.Registered, site.Notice = true, refusedText(resp.Refused)
	if (req.PublicKey == "" || req.PublicKey == before.PublicKey) && before.Registered && before.Notice == site.Notice &&
		strings.Join(before.Networks, ",") == strings.Join(site.Networks, ",") {
		// A repeated registration (its answer was lost): nothing changes, so nothing is applied, and the answer can
		// still get back through the tunnel.
		return resp, nil
	}
	rotate := false
	if req.PublicKey != "" && req.PublicKey != site.PublicKey {
		k, err := wgtypes.ParseKey(req.PublicKey)
		if err != nil {
			return RegisterResponse{}, invalid("bad public key")
		}
		site.PublicKey, rotate = k.String(), true
	}
	if !rotate {
		return resp, m.commit(st)
	}
	// Save now, apply after the answer has left through the tunnel under the old key.
	if err := m.store.Save(st); err != nil {
		return RegisterResponse{}, err
	}
	m.st = st
	time.AfterFunc(rotateDelay, func() {
		m.mu.Lock()
		defer m.mu.Unlock()
		if m.st.Mode == ModeServer {
			m.setApplied(m.apply(m.st))
		}
	})
	return resp, nil
}

// refuse says why a network offered by a site cannot be routed to it ("" = fine).
func (m *Manager) refuse(n netip.Prefix, accepted []netip.Prefix, st State, self string, addr netip.Prefix, routes []netip.Prefix) string {
	if n.Overlaps(addr.Masked()) {
		return "overlaps the tunnel subnet " + addr.Masked().String()
	}
	for _, a := range accepted {
		if n.Overlaps(a) {
			return "overlaps " + a.String()
		}
	}
	for _, sn := range st.Networks {
		if p := netip.MustParsePrefix(sn); n.Overlaps(p) {
			return "overlaps " + p.String() + ", a network of the server"
		}
	}
	for _, s := range st.Sites {
		if s.ID == self {
			continue
		}
		for _, os := range s.Networks {
			if p := netip.MustParsePrefix(os); n.Overlaps(p) {
				return "already belongs to site " + s.Name
			}
		}
	}
	for _, r := range routes {
		if r.Bits() > 0 && n.Overlaps(r) {
			return "the server already reaches " + r.String() + " without the tunnel"
		}
	}
	return ""
}

func refusedText(rs []Refused) string {
	var parts []string
	for _, r := range rs {
		parts = append(parts, r.Network+": "+r.Reason)
	}
	return strings.Join(parts, "; ")
}

// ---- client ----

// Join makes this node a client of the server that issued the code. networks are the subnets offered to the
// server; nil offers this host's LAN subnets.
func (m *Manager) Join(code string, networks *[]string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.st.Mode == ModeServer {
		return fmt.Errorf("%w: this node is a tunnel server; turn it off before joining another one", ErrMode)
	}
	jc, err := ParseJoinCode(code)
	if err != nil {
		return err
	}
	addr, err := netip.ParsePrefix(jc.Address)
	if err != nil || !addr.Addr().Is4() {
		return invalid("the code has a bad tunnel address")
	}
	allowed, err := parseNetworks(jc.Allowed)
	if err != nil {
		return invalid("the code has bad networks: %v", err)
	}
	host, _, err := splitEndpoint(jc.Endpoint, 0)
	if err != nil {
		return invalid("the code has a bad server address")
	}
	routes, err := m.k.HostRoutes()
	if err != nil {
		return fmt.Errorf("cannot read the routes of this host: %w", err)
	}
	// The server's networks this host already reaches another way are not routed into the tunnel (that would cut
	// the existing path); the tunnel subnet always is.
	var keep []netip.Prefix
	var notes []string
	endpointIP, ipErr := netip.ParseAddr(host)
	for _, p := range allowed {
		if p == addr.Masked() {
			keep = append(keep, p)
			continue
		}
		if ipErr == nil && p.Contains(endpointIP) {
			notes = append(notes, p.String()+": contains the server's own address")
			continue
		}
		if r, ok := overlapsAny(p, routes); ok {
			notes = append(notes, p.String()+": this host already reaches "+r.String())
			continue
		}
		keep = append(keep, p)
	}
	if !containsPrefix(keep, addr.Masked()) {
		keep = append([]netip.Prefix{addr.Masked()}, keep...)
	}
	announce, auto, err := m.announceList(networks, keep)
	if err != nil {
		return err
	}
	sp := &ServerPeer{PublicKey: jc.ServerKey, Endpoint: jc.Endpoint, Allowed: prefixStrings(keep), RegisterURL: jc.Register, Token: jc.Token,
		Announce: prefixStrings(announce), AutoNets: auto, Notice: strings.Join(notes, "; ")}
	st := State{Mode: ModeClient, PrivateKey: jc.Key, Address: addr.String(), Server: sp}
	m.usePending = false
	return m.commit(st)
}

// SetAnnounce changes the networks this client offers to its server, and registers again.
func (m *Manager) SetAnnounce(networks *[]string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.st.Mode != ModeClient || m.st.Server == nil {
		return fmt.Errorf("%w: this node has not joined a server", ErrMode)
	}
	announce, auto, err := m.announceList(networks, mustPrefixes(m.st.Server.Allowed))
	if err != nil {
		return err
	}
	st := cloneState(m.st)
	st.Server.Announce, st.Server.AutoNets, st.Server.Registered = prefixStrings(announce), auto, false
	return m.commit(st)
}

// announceList is the explicit list, or this host's LAN subnets that are not routed through the tunnel.
func (m *Manager) announceList(networks *[]string, routed []netip.Prefix) ([]netip.Prefix, bool, error) {
	if networks != nil {
		nets, err := parseNetworks(*networks)
		return nets, false, err
	}
	local, err := m.k.LocalNetworks()
	if err != nil {
		return nil, true, fmt.Errorf("cannot read the networks of this host: %w", err)
	}
	var out []netip.Prefix
	for _, n := range local {
		if _, ok := overlapsAny(n, routed); !ok {
			out = append(out, n)
		}
	}
	return out, true, nil
}

func (m *Manager) startRegLoop() {
	m.stopRegLoop()
	ctx, cancel := context.WithCancel(context.Background())
	m.regCancel = cancel
	go m.regLoop(ctx)
}

func (m *Manager) stopRegLoop() {
	if m.regCancel != nil {
		m.regCancel()
		m.regCancel = nil
	}
}

// regLoop registers with the server until it works. If it keeps failing while a generated key is pending, the
// server may already run with that key (the agent stopped between the server's answer and the switch): the
// device then alternates between the two keys until one of them gets through.
func (m *Manager) regLoop(ctx context.Context) {
	wait := firstTry
	for fails := 0; ; fails++ {
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		err := m.registerOnce(ctx)
		if err == nil || ctx.Err() != nil {
			return
		}
		m.mu.Lock()
		if m.st.Server != nil {
			m.st.Server.Notice = "registering with the server: " + err.Error()
			if fails%3 == 2 && m.st.Server.PendingKey != "" {
				m.usePending = !m.usePending
				m.setApplied(m.apply(m.st))
			}
		}
		m.mu.Unlock()
		if wait < 30*time.Second {
			wait *= 2
		}
	}
}

func (m *Manager) registerOnce(ctx context.Context) error {
	m.mu.Lock()
	if m.st.Mode != ModeClient || m.st.Server == nil || m.st.Server.Registered {
		m.mu.Unlock()
		return nil
	}
	if m.st.Server.PendingKey == "" {
		k, err := wgtypes.GeneratePrivateKey()
		if err != nil {
			m.mu.Unlock()
			return err
		}
		st := cloneState(m.st)
		st.Server.PendingKey = k.String()
		if err := m.store.Save(st); err != nil {
			m.mu.Unlock()
			return err
		}
		m.st = st
	}
	pending, _ := wgtypes.ParseKey(m.st.Server.PendingKey)
	req := RegisterRequest{Token: m.st.Server.Token, PublicKey: pending.PublicKey().String(), Networks: m.st.Server.Announce}
	url := m.st.Server.RegisterURL
	m.mu.Unlock()

	resp, err := postJSON(ctx, m.http, url, req)
	if err != nil {
		return err
	}
	// The server switches to the new key a moment after answering.
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(clientSwitch):
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.st.Mode != ModeClient || m.st.Server == nil {
		return nil
	}
	st := cloneState(m.st)
	st.PrivateKey, st.Server.PendingKey, st.Server.Registered = st.Server.PendingKey, "", true
	var notes []string
	if resp.Refused != nil {
		notes = append(notes, "the server did not route "+refusedText(resp.Refused))
	}
	st.Server.Notice = strings.Join(notes, "; ")
	if err := m.store.Save(st); err != nil {
		return err
	}
	m.st, m.usePending = st, false
	m.setApplied(m.apply(m.st))
	m.regCancel = nil
	return nil
}

// ---- both ----

// Disable removes the interface and its routes and forgets the configuration (server sites included).
func (m *Manager) Disable() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.stopRegistrar()
	m.stopRegLoop()
	if err := m.k.Down(); err != nil {
		return err
	}
	if err := m.store.Save(State{}); err != nil {
		return err
	}
	m.st, m.applyErr, m.prev, m.usePending, m.metrics = State{}, "", map[string]sample{}, false, metricsState{}
	return nil
}

// checkHostRoutes refuses networks that the host already reaches another way (a route not on nodo-wg): routing
// them into the tunnel would cut that path. Default routes do not count.
func (m *Manager) checkHostRoutes(nets []netip.Prefix) error {
	if len(nets) == 0 {
		return nil
	}
	routes, err := m.k.HostRoutes()
	if err != nil {
		return fmt.Errorf("cannot read the routes of this host: %w", err)
	}
	for _, n := range nets {
		if r, ok := overlapsAny(n, routes); ok {
			return invalid("network %s overlaps %s, which this host already reaches without the tunnel", n, r)
		}
	}
	return nil
}

// checkSiteNets: a site's networks must not overlap the tunnel subnet, the server's networks or another site's.
func checkSiteNets(nets []netip.Prefix, serverNets []netip.Prefix, sites []Site, self string, addr netip.Prefix) error {
	for _, n := range nets {
		if n.Overlaps(addr.Masked()) {
			return invalid("network %s overlaps the tunnel subnet %s", n, addr.Masked())
		}
		for _, sn := range serverNets {
			if n.Overlaps(sn) {
				return invalid("network %s overlaps %s, a network of this server", n, sn)
			}
		}
		for _, s := range sites {
			if s.ID == self {
				continue
			}
			for _, os := range s.Networks {
				if o := netip.MustParsePrefix(os); n.Overlaps(o) {
					return invalid("network %s overlaps %s of site %s: each network can belong to one site only", n, o, s.Name)
				}
			}
		}
	}
	return nil
}

func overlapsAny(n netip.Prefix, routes []netip.Prefix) (netip.Prefix, bool) {
	for _, r := range routes {
		if r.Bits() > 0 && n.Overlaps(r) {
			return r, true
		}
	}
	return netip.Prefix{}, false
}

func containsPrefix(ps []netip.Prefix, p netip.Prefix) bool {
	for _, q := range ps {
		if q == p {
			return true
		}
	}
	return false
}

// freeAddress is the lowest address of the subnet that is not the server's, a site's, the network or broadcast.
func freeAddress(addr netip.Prefix, sites []Site) (netip.Addr, error) {
	used := map[netip.Addr]bool{addr.Addr(): true}
	for _, s := range sites {
		if ip, err := netip.ParseAddr(s.TunnelIP); err == nil {
			used[ip] = true
		}
	}
	p := addr.Masked()
	last := lastAddr(p)
	for ip := p.Addr().Next(); ip.IsValid() && ip.Less(last); ip = ip.Next() {
		if !used[ip] {
			return ip, nil
		}
	}
	return netip.Addr{}, invalid("the tunnel subnet %s has no free address left", p)
}

func lastAddr(p netip.Prefix) netip.Addr {
	b := p.Masked().Addr().As4()
	v := uint32(b[0])<<24 | uint32(b[1])<<16 | uint32(b[2])<<8 | uint32(b[3])
	v |= uint32(1)<<(32-p.Bits()) - 1
	return netip.AddrFrom4([4]byte{byte(v >> 24), byte(v >> 16), byte(v >> 8), byte(v)})
}

// parseAddress validates a tunnel address: IPv4, a /16 to /30 subnet, not the network or broadcast address.
func parseAddress(s string) (netip.Prefix, error) {
	p, err := netip.ParsePrefix(strings.TrimSpace(s))
	if err != nil || !p.Addr().Is4() {
		return p, invalid("the tunnel address must look like 10.255.0.1/24")
	}
	if p.Bits() < 16 || p.Bits() > 30 {
		return p, invalid("the tunnel subnet must be between /16 and /30")
	}
	if p.Addr() == p.Masked().Addr() || p.Addr() == lastAddr(p) {
		return p, invalid("%s is the network or broadcast address of its subnet", p.Addr())
	}
	return p, nil
}

// parseNetworks validates a list of IPv4 networks; host bits are cleared (10.1.2.3/24 → 10.1.2.0/24).
func parseNetworks(in []string) ([]netip.Prefix, error) {
	if len(in) > maxNets {
		return nil, invalid("at most %d networks", maxNets)
	}
	var out []netip.Prefix
	for _, s := range in {
		s = strings.TrimSpace(s)
		if s == "" {
			continue
		}
		if !strings.Contains(s, "/") {
			s += "/32"
		}
		p, err := netip.ParsePrefix(s)
		if err != nil || !p.Addr().Is4() {
			return nil, invalid("%q is not an IPv4 network like 172.27.2.0/24", s)
		}
		if p.Bits() == 0 {
			return nil, invalid("0.0.0.0/0 would send all traffic into the tunnel; list the networks instead")
		}
		p = p.Masked()
		for _, o := range out {
			if o.Overlaps(p) {
				return nil, invalid("networks %s and %s overlap", o, p)
			}
		}
		out = append(out, p)
	}
	return out, nil
}

// parseLoose keeps the valid, distinct IPv4 networks of a list sent by a peer and drops the rest.
func parseLoose(in []string, limit int) ([]netip.Prefix, int) {
	var out []netip.Prefix
	dropped := 0
	for _, s := range in {
		p, err := parseNetworks([]string{s})
		if err != nil || len(p) == 0 || len(out) >= limit {
			dropped++
			continue
		}
		out = append(out, p[0])
	}
	return out, dropped
}

// splitEndpoint parses host[:port]; defPort is used when there is no port (0: the port is required).
func splitEndpoint(s string, defPort int) (string, int, error) {
	s = strings.TrimSpace(s)
	host, port := s, defPort
	if h, p, err := net.SplitHostPort(s); err == nil {
		n, err := strconv.Atoi(p)
		if err != nil || n < 1 || n > 65535 {
			return "", 0, invalid("bad port in %q", s)
		}
		host, port = h, n
	}
	if host == "" || strings.ContainsAny(host, " /\\\"'`$;:") || port == 0 {
		return "", 0, invalid("the public address must look like 203.0.113.10 or vpn.example.com, optionally with :port")
	}
	return host, port, nil
}

func prefixStrings(ps []netip.Prefix) []string {
	if len(ps) == 0 {
		return nil
	}
	out := make([]string, 0, len(ps))
	for _, p := range ps {
		out = append(out, p.String())
	}
	return out
}

func mustPrefixes(ss []string) []netip.Prefix {
	var out []netip.Prefix
	for _, s := range ss {
		out = append(out, netip.MustParsePrefix(s))
	}
	return out
}

func siteIndex(sites []Site, id string) int {
	for i, s := range sites {
		if s.ID == id {
			return i
		}
	}
	return -1
}

func newID(name string, sites []Site) string {
	var b strings.Builder
	for _, r := range strings.ToLower(name) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
		case b.Len() > 0 && !strings.HasSuffix(b.String(), "-"):
			b.WriteByte('-')
		}
	}
	base := strings.Trim(b.String(), "-")
	if base == "" {
		base = "site"
	}
	id := base
	for n := 2; siteIndex(sites, id) >= 0; n++ {
		id = base + "-" + strconv.Itoa(n)
	}
	return id
}

func randomToken() string {
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		panic(err) // crypto/rand does not fail on Linux
	}
	return hex.EncodeToString(b)
}

func hashToken(t string) string {
	h := sha256.Sum256([]byte(t))
	return hex.EncodeToString(h[:])
}

func cloneState(st State) State {
	out := st
	out.Networks = append([]string(nil), st.Networks...)
	out.Sites = make([]Site, len(st.Sites))
	for i, s := range st.Sites {
		s.Networks = append([]string(nil), s.Networks...)
		out.Sites[i] = s
	}
	if st.Server != nil {
		sp := *st.Server
		sp.Allowed = append([]string(nil), sp.Allowed...)
		sp.Announce = append([]string(nil), sp.Announce...)
		out.Server = &sp
	}
	return out
}

// ---- status ----

// View is the status page: no private key, no token in it.
type View struct {
	Mode      string `json:"mode"`
	Available bool   `json:"available"`
	Problem   string `json:"problem,omitempty"` // why the tunnel is not working (no module, not root, apply error)
	Interface string `json:"interface"`
	PublicKey string `json:"publicKey,omitempty"`
	Address   string `json:"address,omitempty"`

	ListenPort       int        `json:"listenPort,omitempty"`
	Endpoint         string     `json:"endpoint,omitempty"`         // typed by the user
	EndpointDetected string     `json:"endpointDetected,omitempty"` // what the remote configurations use otherwise
	EndpointPrivate  bool       `json:"endpointPrivate,omitempty"`  // the detected address is private: behind NAT
	Networks         []string   `json:"networks,omitempty"`
	NetworksAuto     bool       `json:"networksAuto,omitempty"`
	Sites            []SiteView `json:"sites,omitempty"`
	PortForward      string     `json:"portForward,omitempty"`

	Server *ClientView `json:"server,omitempty"`
}

// PeerView is a peer's live state.
type PeerView struct {
	Endpoint      string  `json:"endpoint,omitempty"` // where its packets come from
	LastHandshake int64   `json:"lastHandshake,omitempty"`
	Up            bool    `json:"up"`
	RxBytes       int64   `json:"rxBytes"`
	TxBytes       int64   `json:"txBytes"`
	RxMbps        float64 `json:"rxMbps"`
	TxMbps        float64 `json:"txMbps"`
}

// SiteView is a site with its live state.
type SiteView struct {
	ID         string   `json:"id"`
	Name       string   `json:"name"`
	Kind       string   `json:"kind"`
	TunnelIP   string   `json:"tunnelIP"`
	Networks   []string `json:"networks,omitempty"`
	Registered bool     `json:"registered"`
	Notice     string   `json:"notice,omitempty"`
	PeerView
}

// ClientView is the server a client joined.
type ClientView struct {
	Allowed    []string `json:"allowed"`
	Announce   []string `json:"announce,omitempty"`
	AutoNets   bool     `json:"autoNets"`
	Registered bool     `json:"registered"`
	Notice     string   `json:"notice,omitempty"`
	PeerView
}

// Status reads the live counters.
func (m *Manager) Status() View {
	m.mu.Lock()
	defer m.mu.Unlock()
	v := View{Mode: m.st.Mode, Interface: Interface, Address: m.st.Address}
	if err := m.k.Available(); err != nil {
		v.Problem = err.Error()
	} else {
		v.Available = true
	}
	if m.applyErr != "" {
		v.Problem = m.applyErr
	}
	if k, err := wgtypes.ParseKey(m.st.PrivateKey); err == nil {
		v.PublicKey = k.PublicKey().String()
	}
	var stats map[string]PeerStats
	if m.st.Mode != ModeOff && v.Available {
		s, err := m.k.Stats()
		if err != nil && v.Problem == "" {
			v.Problem = err.Error()
		}
		stats = s
	}
	now := m.now()
	switch m.st.Mode {
	case ModeServer:
		v.ListenPort, v.Endpoint, v.Networks, v.NetworksAuto = m.st.ListenPort, m.st.Endpoint, m.st.Networks, m.st.NetworksAuto
		if ip, err := m.k.DefaultSource(); err == nil {
			v.EndpointDetected, v.EndpointPrivate = ip.String(), ip.IsPrivate()
		}
		v.PortForward = portForward(m.st.ListenPort, v.EndpointDetected)
		for _, s := range m.st.Sites {
			v.Sites = append(v.Sites, SiteView{ID: s.ID, Name: s.Name, Kind: s.Kind, TunnelIP: s.TunnelIP, Networks: s.Networks, Registered: s.Registered || s.Kind != KindNodo,
				Notice: s.Notice, PeerView: m.peerView(s.PublicKey, stats, now)})
		}
		sort.Slice(v.Sites, func(i, j int) bool { return v.Sites[i].Name < v.Sites[j].Name })
	case ModeClient:
		if sp := m.st.Server; sp != nil {
			key := sp.PublicKey
			cv := ClientView{Allowed: sp.Allowed, Announce: sp.Announce, AutoNets: sp.AutoNets, Registered: sp.Registered, Notice: sp.Notice, PeerView: m.peerView(key, stats, now)}
			if cv.Endpoint == "" {
				cv.Endpoint = sp.Endpoint
			}
			v.Server = &cv
		}
	}
	return v
}

func (m *Manager) peerView(key string, stats map[string]PeerStats, now time.Time) PeerView {
	ps, ok := stats[key]
	if !ok {
		return PeerView{}
	}
	pv := PeerView{Endpoint: ps.Endpoint, RxBytes: ps.RxBytes, TxBytes: ps.TxBytes}
	if !ps.LastHandshake.IsZero() {
		pv.LastHandshake = ps.LastHandshake.Unix()
		pv.Up = now.Sub(ps.LastHandshake) < upWithin
	}
	if p, ok := m.prev[key]; ok {
		if dt := now.Sub(p.at).Seconds(); dt > 0.5 && ps.RxBytes >= p.rx && ps.TxBytes >= p.tx {
			pv.RxMbps = float64(ps.RxBytes-p.rx) * 8 / dt / 1e6
			pv.TxMbps = float64(ps.TxBytes-p.tx) * 8 / dt / 1e6
		}
	}
	m.prev[key] = sample{at: now, rx: ps.RxBytes, tx: ps.TxBytes}
	return pv
}

// LocalNetworks lists this host's LAN subnets (what a client would offer), for the join form.
func (m *Manager) LocalNetworks() ([]string, error) {
	nets, err := m.k.LocalNetworks()
	return prefixStrings(nets), err
}
