package tunnel

import (
	"crypto/subtle"
	"fmt"
	"net/netip"
	"strings"
	"time"
	"unicode/utf8"

	"golang.zx2c4.com/wireguard/wgctrl/wgtypes"
)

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
