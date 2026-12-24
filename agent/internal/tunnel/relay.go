package tunnel

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"sync"
	"time"
)

// The relay lets a phone in the tunnel reach the radio booth it controls, which is in the tunnel too, at another place.
// The server's kernel does not pass traffic between sites, and does not have to: the phone asks this listener, which
// only the tunnel reaches, with HTTP CONNECT. It goes from one Nodo site to another and nowhere else, only to the
// ports of a booth's remote control; what goes through is TLS between the two, which the server cannot read.

const (
	// boothPort and boothPorts are where a booth's remote control may listen (apps/radio-encoder/booth/remote.go).
	boothPort  = 8097
	boothPorts = 10
	maxRelays  = 64
	// relayIdle closes a relay with nothing in either direction for this long: the phone went without saying so.
	relayIdle = 5 * time.Minute
)

// relayTo is the booth a CONNECT asks for; false when the asker or the booth is not a Nodo site of this server.
func (m *Manager) relayTo(from, to string) (netip.AddrPort, bool) {
	src, err := netip.ParseAddrPort(from)
	if err != nil {
		return netip.AddrPort{}, false
	}
	dst, err := netip.ParseAddrPort(to)
	if err != nil || dst.Port() < boothPort || dst.Port() >= boothPort+boothPorts {
		return netip.AddrPort{}, false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	asks, there := false, false
	for _, s := range m.st.Sites {
		if s.Kind != KindNodo {
			continue
		}
		asks = asks || s.TunnelIP == src.Addr().Unmap().String()
		there = there || s.TunnelIP == dst.Addr().Unmap().String()
	}
	return dst, asks && there
}

func (m *Manager) serveRelay(w http.ResponseWriter, r *http.Request) {
	to, ok := m.relayTo(r.RemoteAddr, r.Host)
	if !ok {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	if m.relays.Add(1) > maxRelays {
		m.relays.Add(-1)
		http.Error(w, "too many relays", http.StatusServiceUnavailable)
		return
	}
	defer m.relays.Add(-1)
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	booth, err := m.dial(ctx, "tcp", net.JoinHostPort(to.Addr().String(), strconv.Itoa(int(to.Port()))))
	if err != nil {
		http.Error(w, "the booth does not answer", http.StatusBadGateway)
		return
	}
	defer booth.Close()
	h, ok := w.(http.Hijacker)
	if !ok {
		http.Error(w, "not possible here", http.StatusInternalServerError)
		return
	}
	phone, buf, err := h.Hijack()
	if err != nil {
		return
	}
	defer phone.Close()
	_ = phone.SetDeadline(time.Time{}) // the listener's own timeouts are for its small answers
	if _, err := io.WriteString(phone, "HTTP/1.1 200 Connection established\r\n\r\n"); err != nil {
		return
	}
	var last sync.Mutex
	seen := time.Now()
	pass := func(dst net.Conn, src io.Reader, raw net.Conn) {
		b := make([]byte, 32<<10)
		for {
			_ = raw.SetReadDeadline(time.Now().Add(relayIdle))
			n, err := src.Read(b)
			if n > 0 {
				last.Lock()
				seen = time.Now()
				last.Unlock()
				if _, err := dst.Write(b[:n]); err != nil {
					break
				}
			}
			if ne, ok := err.(net.Error); ok && ne.Timeout() {
				last.Lock()
				quiet := time.Since(seen)
				last.Unlock()
				if quiet < relayIdle { // the other direction is alive
					continue
				}
			}
			if err != nil {
				break
			}
		}
		_ = phone.Close()
		_ = booth.Close()
	}
	done := make(chan struct{})
	go func() { pass(phone, booth, booth); close(done) }()
	pass(booth, buf, phone) // buf holds what the phone sent right behind its question
	<-done
}
