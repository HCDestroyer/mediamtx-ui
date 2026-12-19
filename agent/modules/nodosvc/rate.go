package nodosvc

import (
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"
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
}

// hit counts one event for key and tells whether it is within max for the current minute, and if not, how long until
// the next one. The caller holds mu.
func (m *Module) hit(key string, max int, now time.Time) (bool, time.Duration) {
	if len(m.rate) > 20000 {
		for k, w := range m.rate {
			if now.Sub(w.start) > rateWindow {
				delete(m.rate, k)
			}
		}
	}
	w := m.rate[key]
	if w == nil || now.Sub(w.start) >= rateWindow {
		w = &window{start: now}
		m.rate[key] = w
	}
	w.n++
	if w.n > max {
		return false, rateWindow - now.Sub(w.start)
	}
	return true, 0
}

// over tells whether key already went past max this minute, without counting. The caller holds mu.
func (m *Module) over(key string, max int, now time.Time) (bool, time.Duration) {
	w := m.rate[key]
	if w == nil || now.Sub(w.start) >= rateWindow || w.n < max {
		return false, 0
	}
	return true, rateWindow - now.Sub(w.start)
}

// clientIP is the caller's address; behind a proxy on this machine, the first X-Forwarded-For hop.
func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	if ip := net.ParseIP(host); ip != nil && ip.IsLoopback() {
		if f := strings.TrimSpace(strings.Split(r.Header.Get("X-Forwarded-For"), ",")[0]); f != "" {
			return f
		}
	}
	return host
}

func tooMany(w http.ResponseWriter, wait time.Duration) {
	secs := int(wait.Seconds()) + 1
	w.Header().Set("Retry-After", strconv.Itoa(secs))
	http.Error(w, "too many requests", http.StatusTooManyRequests)
}
