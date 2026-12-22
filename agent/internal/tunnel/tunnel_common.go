package tunnel

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net"
	"net/netip"
	"strconv"
	"strings"
)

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
