package nodosvc

import (
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"time"

	"nodo/agent/internal/auth"
)

const (
	// licensePerMinute is plenty for a Nodo (a catalog and a check a day, an authorization per server added) and
	// stops a license from being used to hammer the service.
	licensePerMinute = 30
	// failuresPerMinute is how many unknown licenses one address may try before it waits.
	failuresPerMinute = 10
	rateWindow        = time.Minute
)

type window struct {
	start time.Time
	n     int
	over  bool // it went past its limit: it keeps its place until the minute ends
}

// maxRate is the most addresses counted at once; sweepEvery how often a full map is looked through for room.
const (
	maxRate    = 20000
	sweepEvery = time.Second
)

// licenseRate is the key of a license's own count. There are as many as licenses, so they always have a place.
const licenseRate = "lic:"

// hit counts one event for key and tells whether it is within max for the current minute, and if not, how long until
// the next one. The caller holds mu.
func (m *Module) hit(key string, max int, now time.Time) (bool, time.Duration) {
	w := m.rate[key]
	if w == nil {
		if len(m.rate) >= maxRate && !strings.HasPrefix(key, licenseRate) && !m.makeRoom(now) {
			return true, 0 // every place is of someone being held back: one more address goes uncounted
		}
		w = &window{start: now}
		m.rate[key] = w
	} else if now.Sub(w.start) >= rateWindow {
		*w = window{start: now}
	}
	w.n++
	if w.n > max {
		w.over = true
		return false, rateWindow - now.Sub(w.start)
	}
	return true, 0
}

// makeRoom forgets the minutes that ended and, if that is not enough, the addresses within their limit; never one that
// is being held back, or a crowd of addresses would set it free. It says whether there is a place. The caller holds mu.
func (m *Module) makeRoom(now time.Time) bool {
	if d := now.Sub(m.swept); d >= 0 && d < sweepEvery {
		return false
	}
	m.swept = now
	for k, w := range m.rate {
		if now.Sub(w.start) >= rateWindow {
			delete(m.rate, k)
		}
	}
	if len(m.rate) >= maxRate {
		for k, w := range m.rate {
			if !w.over {
				delete(m.rate, k)
			}
		}
	}
	return len(m.rate) < maxRate
}

// clientIP is whom a request counts for: the caller's address (its /64 in IPv6). Behind a proxy on this machine or on
// the private network it is the last X-Forwarded-For hop, the one the proxy itself wrote; the ones before it are what
// the client sent, so counting them would let it dodge the limit or spend another address's.
func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	if peer, err := netip.ParseAddr(host); err == nil {
		if peer = peer.Unmap(); peer.IsLoopback() || peer.IsPrivate() {
			hops := strings.Split(strings.Join(r.Header.Values("X-Forwarded-For"), ","), ",")
			if hop, err := netip.ParseAddr(strings.TrimSpace(hops[len(hops)-1])); err == nil {
				return auth.NetKey(hop.String())
			}
		}
	}
	return auth.NetKey(host)
}

func tooMany(w http.ResponseWriter, wait time.Duration) {
	secs := int(wait.Seconds()) + 1
	w.Header().Set("Retry-After", strconv.Itoa(secs))
	http.Error(w, "too many requests", http.StatusTooManyRequests)
}
