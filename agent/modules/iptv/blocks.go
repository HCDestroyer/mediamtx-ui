package iptv

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"sort"
	"strings"
	"sync"
	"time"
)

// Blocks keep addresses and players out of the subscribers' listener, before any password is checked: a network
// that keeps guessing, a stolen list played from abroad, an app the operator does not allow. Argos's integration
// path is never blocked here (it has its own allowed addresses), so a rule can never cut the billing link.
type Blocks struct {
	// IPs are addresses or networks ("203.0.113.7", "198.51.100.0/24").
	IPs []string `json:"ips,omitempty"`
	// Agents are pieces of the player's User-Agent, matched without case ("TiviMate", "okhttp/3").
	Agents []string `json:"agents,omitempty"`
}

const (
	maxBlockedIPs    = 500
	maxBlockedAgents = 50
)

func cleanBlocks(b Blocks) (Blocks, error) {
	out := Blocks{IPs: []string{}, Agents: []string{}}
	seen := map[string]bool{}
	for _, raw := range b.IPs {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}
		p, err := netip.ParsePrefix(raw)
		if err != nil {
			a, err2 := netip.ParseAddr(raw)
			if err2 != nil {
				return b, fmt.Errorf("%w: %q is not an address or a network such as 198.51.100.0/24", ErrInvalid, raw)
			}
			p = netip.PrefixFrom(a.Unmap(), a.Unmap().BitLen())
		}
		key := p.Masked().String()
		if p.Bits() == p.Addr().BitLen() {
			key = p.Addr().String()
		}
		if !seen[key] {
			seen[key] = true
			out.IPs = append(out.IPs, key)
		}
	}
	if len(out.IPs) > maxBlockedIPs {
		return b, fmt.Errorf("%w: at most %d blocked addresses", ErrInvalid, maxBlockedIPs)
	}
	for _, raw := range b.Agents {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}
		if len(raw) < 3 || len(raw) > 120 {
			return b, fmt.Errorf("%w: a blocked player %q must be 3 to 120 characters", ErrInvalid, raw)
		}
		if !seen["ua:"+strings.ToLower(raw)] {
			seen["ua:"+strings.ToLower(raw)] = true
			out.Agents = append(out.Agents, raw)
		}
	}
	if len(out.Agents) > maxBlockedAgents {
		return b, fmt.Errorf("%w: at most %d blocked players", ErrInvalid, maxBlockedAgents)
	}
	return out, nil
}

// blocker is the compiled form of the blocks, with how often each rule turned someone away.
type blocker struct {
	mu     sync.Mutex
	nets   []netip.Prefix
	ipRule []string
	agents []string // lower case
	agRule []string
	hits   map[string]*BlockHit
}

// BlockHit says how often a rule turned someone away since the agent started, and the last time.
type BlockHit struct {
	Rule string `json:"rule"`
	Kind string `json:"kind"` // ip or agent
	Hits int64  `json:"hits"`
	Last int64  `json:"last"`
	// From is the last address turned away by the rule.
	From string `json:"from,omitempty"`
}

func (b *blocker) set(bl Blocks) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.nets, b.ipRule, b.agents, b.agRule = nil, nil, nil, nil
	keep := map[string]*BlockHit{}
	for _, s := range bl.IPs {
		p, err := netip.ParsePrefix(s)
		if err != nil {
			a, err2 := netip.ParseAddr(s)
			if err2 != nil {
				continue
			}
			p = netip.PrefixFrom(a, a.BitLen())
		}
		b.nets, b.ipRule = append(b.nets, p), append(b.ipRule, s)
		if h := b.hits["ip:"+s]; h != nil {
			keep["ip:"+s] = h
		}
	}
	for _, s := range bl.Agents {
		b.agents, b.agRule = append(b.agents, strings.ToLower(s)), append(b.agRule, s)
		if h := b.hits["agent:"+s]; h != nil {
			keep["agent:"+s] = h
		}
	}
	b.hits = keep
}

// match says which rule, if any, keeps this request out. Behind a reverse proxy on the LAN the client is the last
// address of X-Forwarded-For (the ones before it are what the client wrote); both it and the proxy are checked.
func (b *blocker) match(r *http.Request) (kind, rule, from string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(b.nets) == 0 && len(b.agents) == 0 {
		return "", "", ""
	}
	addrs := []string{remoteIP(r)}
	if peer, err := netip.ParseAddr(addrs[0]); err == nil && (peer.IsPrivate() || peer.IsLoopback()) {
		if all := r.Header.Values("X-Forwarded-For"); len(all) > 0 {
			last := all[len(all)-1]
			if xff := strings.TrimSpace(last[strings.LastIndexByte(last, ',')+1:]); xff != "" {
				addrs = append(addrs, xff)
			}
		}
	}
	for _, s := range addrs {
		a, err := netip.ParseAddr(strings.Trim(s, "[]"))
		if err != nil {
			continue
		}
		a = a.Unmap()
		for i, p := range b.nets {
			if p.Contains(a) {
				return "ip", b.ipRule[i], a.String()
			}
		}
	}
	if ua := strings.ToLower(r.UserAgent()); ua != "" {
		for i, s := range b.agents {
			if strings.Contains(ua, s) {
				return "agent", b.agRule[i], addrs[len(addrs)-1]
			}
		}
	}
	return "", "", ""
}

func (b *blocker) count(kind, rule, from string, now time.Time) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.hits == nil {
		b.hits = map[string]*BlockHit{}
	}
	h := b.hits[kind+":"+rule]
	if h == nil {
		h = &BlockHit{Rule: rule, Kind: kind}
		b.hits[kind+":"+rule] = h
	}
	h.Hits++
	h.Last, h.From = now.Unix(), from
}

func (b *blocker) report() []BlockHit {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := []BlockHit{}
	for _, h := range b.hits {
		out = append(out, *h)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Hits > out[j].Hits })
	return out
}

// bodyWithin is how long a client may take to send the body of a request.
const bodyWithin = time.Minute

// guard turns blocked requests away before they reach the players' routes, and gives the rest the address of the
// real caller when it comes through a proxy. Argos's calls keep the peer's: its allowed addresses are written so.
func (m *Module) guard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/integracion") {
			if kind, rule, from := m.blocks.match(r); kind != "" {
				m.blocks.count(kind, rule, from, time.Now())
				http.Error(w, "blocked", http.StatusForbidden)
				return
			}
			if ip := clientAddr(r, m.config().Proxies); ip != remoteIP(r) {
				r2 := *r
				r2.RemoteAddr = net.JoinHostPort(ip, "0")
				r = &r2
			}
		}
		if r.ContentLength != 0 {
			_ = http.NewResponseController(w).SetReadDeadline(time.Now().Add(bodyWithin))
		}
		next.ServeHTTP(w, r)
	})
}

// acquireTagged takes a screen and records the player's User-Agent on it.
func (s *screens) acquireTagged(r *http.Request, sub Subscriber, limit int, channel, who, kind string, cancel context.CancelFunc) (func(), bool) {
	ip := remoteIP(r)
	release, ok := s.acquire(sub, limit, channel, ip, who, kind, cancel)
	if ok {
		s.tagAgent(sub.ID, ip, r.UserAgent())
	}
	return release, ok
}
