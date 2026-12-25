package radio

import (
	"net"
	"net/http"
	"net/netip"
	"strings"

	"nodo/agent/internal/auth"
)

// The places for listeners, and how one address is kept from taking them all.

// seatFloor is how many listeners an address may always have while there is a place: a household with every radio on.
const seatFloor = 8

// crowded says whether an address with mine listeners must wait when live of the places are taken. Many people share an
// address behind a hotel's router or a phone company, so nobody is cut and there is no fixed limit: an address with over
// a quarter of the places goes on taking free ones until only the last quarter is left, which is for the others. In a
// small station of 10 places one address gets up to 8, and a hotel in one of 50 gets 38.
func crowded(mine, live, places int64) bool {
	quarter := places / 4
	return mine >= max(seatFloor, quarter) && places-live <= max(1, quarter)
}

// listenerKey is whom a listener's place counts for: its address, or its /64 in IPv6. It is empty for this machine and
// for the private network when they do not say who is behind (a proxy, or a router that puts its own address on
// everybody), because then one address is many people. A private client could write any address in X-Forwarded-For, so
// this is only for sharing places: the wrong passwords count for clientIP.
func listenerKey(c net.Conn, h http.Header) string {
	host, _, _ := net.SplitHostPort(c.RemoteAddr().String())
	peer, err := netip.ParseAddr(host)
	if err != nil {
		return ""
	}
	if peer = peer.Unmap(); !peer.IsLoopback() && !peer.IsPrivate() {
		return auth.NetKey(host)
	}
	hops := strings.Split(strings.Join(h.Values("X-Forwarded-For"), ","), ",")
	hop, err := netip.ParseAddr(strings.TrimSpace(hops[len(hops)-1]))
	if err != nil || hop.Unmap().IsLoopback() {
		return ""
	}
	return auth.NetKey(hop.String())
}

// places is how many listeners the whole server may have, by its settings and its license; 0 is no limit.
func (s *server) places() int64 {
	limits, _ := s.m.lic.limits()
	a, b := int64(s.m.settings().MaxListeners), int64(limits.Listeners)
	if a <= 0 || b <= 0 {
		return max(a, b, 0)
	}
	return min(a, b)
}

// hasSeat says whether one more listener of key fits on the server.
func (s *server) hasSeat(key string) bool {
	places := s.places()
	s.seatMu.Lock()
	defer s.seatMu.Unlock()
	return s.fitsLocked(key, places)
}

func (s *server) fitsLocked(key string, places int64) bool {
	live, mine := s.live.Load(), int64(s.seats[key])
	if key != "" && mine >= connPerAddr {
		return false // also behind a proxy, whose connections have no limit
	}
	return places <= 0 || live < places && !(key != "" && crowded(mine, live, places))
}

// sit takes a place for a listener of key, if there is one; stand gives it back.
func (s *server) sit(key string) bool {
	places := s.places()
	s.seatMu.Lock()
	defer s.seatMu.Unlock()
	if !s.fitsLocked(key, places) {
		return false
	}
	if key != "" {
		s.seats[key]++
	}
	s.m.lic.listened(s.live.Add(1))
	return true
}

func (s *server) stand(key string) {
	s.seatMu.Lock()
	defer s.seatMu.Unlock()
	s.live.Add(-1)
	if key == "" {
		return
	}
	if s.seats[key]--; s.seats[key] <= 0 {
		delete(s.seats, key)
	}
}

// room says whether one more listener of key fits on the station, with at most limit of them (0 is no limit).
func (m *mount) room(key string, limit int) bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.roomLocked(key, limit)
}

func (m *mount) roomLocked(key string, limit int) bool {
	live := len(m.listeners)
	return !m.closed && (limit <= 0 || live < limit && !(key != "" && crowded(int64(m.seats[key]), int64(live), int64(limit))))
}

func (m *mount) addLocked(l *listener) {
	m.listeners[l] = struct{}{}
	if l.key != "" {
		m.seats[l.key]++
	}
	m.peak = max(m.peak, len(m.listeners))
}

func (m *mount) leave(l *listener) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, in := m.listeners[l]; !in {
		return
	}
	delete(m.listeners, l)
	if l.key == "" {
		return
	}
	if m.seats[l.key]--; m.seats[l.key] <= 0 {
		delete(m.seats, l.key)
	}
}
