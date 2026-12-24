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
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"sort"
	"sync"
	"sync/atomic"
	"time"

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

	// server: phones reaching their booths (relay.go)
	relays atomic.Int32
	dial   func(ctx context.Context, network, address string) (net.Conn, error)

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
	return &Manager{st: st, store: store, k: k, now: time.Now, prev: map[string]sample{}, http: &http.Client{Timeout: 10 * time.Second}, dial: (&net.Dialer{}).DialContext}, nil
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
