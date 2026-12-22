package tunnel

import (
	"context"
	"fmt"
	"net/netip"
	"strings"
	"time"

	"golang.zx2c4.com/wireguard/wgctrl/wgtypes"
)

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
