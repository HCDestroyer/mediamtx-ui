package landing

import (
	"math"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"nodo/agent/internal/auth"
	"nodo/agent/internal/httpx"
)

// What keeps the public forms, open to anyone, from filling the disk or pushing the real requests and orders out.

const (
	writesPerMinute = 10
	readsPerMinute  = 120
	rateWindow      = time.Minute

	// A visitor sends one request or order, maybe a few more by mistake; an office or a phone company's customers share
	// an address. newPerHour is what the whole site takes, requests and orders each on their own: many times a good day
	// of a business like this one, and few enough to read. Filling the store takes days, with a notice for each one.
	newPerHourAddr = 20
	newPerHour     = 120

	// maxRate is the most addresses counted at once; sweepEvery how often a full map is looked through for room.
	maxRate    = 20000
	sweepEvery = time.Second

	// Without room, the oldest entries nobody will miss leave their place: leadKept and orderKept is how long one that
	// was never answered or paid stays.
	leadKept  = 90 * 24 * time.Hour
	orderKept = 30 * 24 * time.Hour
	// receiptsMax is what all the receipts may take on the disk: a thousand of the largest ones.
	receiptsMax = 1000 * receiptMax
)

type window struct {
	start time.Time
	per   time.Duration
	n     int
	over  bool // it went past its limit: it keeps its place until its time ends
}

func (w *window) ended(now time.Time) bool { return now.Sub(w.start) >= w.per }

// count adds one event and tells whether it is within max, and if not, how long until the next one.
func (w *window) count(max int, now time.Time) (bool, time.Duration) {
	if w.ended(now) {
		*w = window{start: now, per: w.per}
	}
	w.n++
	if w.n > max {
		w.over = true
		return false, w.per - now.Sub(w.start)
	}
	return true, 0
}

// hit counts one event for key, at most max every per. The caller holds mu.
func (m *Module) hit(key string, max int, per time.Duration, now time.Time) (bool, time.Duration) {
	w := m.rate[key]
	if w == nil {
		if len(m.rate) >= maxRate && !m.makeRoom(now) {
			return true, 0 // every place is of someone being held back: one more address goes uncounted
		}
		w = &window{start: now, per: per}
		m.rate[key] = w
	}
	return w.count(max, now)
}

// makeRoom forgets the counts that ended and, if that is not enough, the addresses within their limit; never one that is
// being held back, or a crowd of addresses would set it free. It says whether there is a place. The caller holds mu.
func (m *Module) makeRoom(now time.Time) bool {
	if d := now.Sub(m.swept); d >= 0 && d < sweepEvery {
		return false
	}
	m.swept = now
	for k, w := range m.rate {
		if w.ended(now) {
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

// allow counts a public request of the caller's address; false has already answered 429.
func (m *Module) allow(w http.ResponseWriter, r *http.Request, write bool) bool {
	kind, max := "r:", readsPerMinute
	if write {
		kind, max = "w:", writesPerMinute
	}
	m.mu.Lock()
	ok, wait := m.hit(kind+clientIP(r), max, rateWindow, m.now())
	m.mu.Unlock()
	if !ok {
		refuse(w, http.StatusTooManyRequests, wait, "demasiados envíos, espera un minuto")
	}
	return ok
}

// allowNew counts a request or an order (kind) about to be kept, first its address's and then the site's; false has
// already answered. The caller holds mu.
func (m *Module) allowNew(w http.ResponseWriter, r *http.Request, kind string) bool {
	now := m.now()
	if ok, wait := m.hit("n:"+clientIP(r), newPerHourAddr, time.Hour, now); !ok {
		refuse(w, http.StatusTooManyRequests, wait, "ya recibimos varios envíos tuyos, espera una hora")
		return false
	}
	all := m.hour[kind]
	if all == nil {
		all = &window{start: now, per: time.Hour}
		m.hour[kind] = all
	}
	told := all.over && !all.ended(now)
	ok, wait := all.count(newPerHour, now)
	if !ok {
		if !told {
			m.log.Warn("too many new entries this hour, the rest are refused", "kind", kind, "max", newPerHour)
		}
		refuse(w, http.StatusServiceUnavailable, wait, "estamos recibiendo demasiados envíos, inténtalo más tarde o escríbenos por los datos de contacto")
	}
	return ok
}

func refuse(w http.ResponseWriter, status int, wait time.Duration, text string) {
	if wait > 0 {
		w.Header().Set("Retry-After", strconv.Itoa(int(math.Ceil(wait.Seconds()))))
	}
	httpx.WriteError(w, status, text)
}

// clientIP is whom a request counts for: the caller's address (its /64 in IPv6). Behind a reverse proxy on this machine
// or on the private network it is the last X-Forwarded-For hop: the one the proxy itself wrote, so a visitor cannot
// dodge the limit by sending the header.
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

// leadRoom says whether one more request fits, letting go of the oldest closed ones if it has to, and then of those
// without a note that nobody closed in leadKept. The caller holds mu.
func (m *Module) leadRoom() bool {
	old := m.now().Add(-leadKept).Unix()
	for len(m.st.Leads) >= maxLeads {
		i := slices.IndexFunc(m.st.Leads, func(l Lead) bool { return l.Status == "closed" })
		if i < 0 {
			i = slices.IndexFunc(m.st.Leads, func(l Lead) bool { return l.Created < old && l.Note == "" })
		}
		if i < 0 {
			return false
		}
		m.st.Leads = slices.Delete(m.st.Leads, i, i+1)
	}
	return true
}

// orderRoom says whether one more order fits, letting go of the oldest cancelled or rejected ones if it has to, and then
// of those without a note that waited orderKept for a payment. One that is paid, in review or with a receipt is only deleted by hand.
// The caller holds mu.
func (m *Module) orderRoom() bool {
	old := m.now().Add(-orderKept).Unix()
	for len(m.st.Orders) >= maxOrders {
		i := slices.IndexFunc(m.st.Orders, func(o storedOrder) bool {
			return o.Receipt == nil && (o.Status == "cancelled" || o.Status == "rejected")
		})
		if i < 0 {
			i = slices.IndexFunc(m.st.Orders, func(o storedOrder) bool {
				return o.Receipt == nil && o.Status == "pending" && o.Updated < old && o.Note == ""
			})
		}
		if i < 0 {
			return false
		}
		// A receipt that could not be written down may still have left its file.
		_ = os.Remove(filepath.Join(m.dir, receiptDir, m.st.Orders[i].ID))
		m.st.Orders = slices.Delete(m.st.Orders, i, i+1)
	}
	return true
}

// receiptRoom says whether an order's receipt of size bytes fits with the ones of the others. The caller holds mu.
func (m *Module) receiptRoom(order string, size int64) bool {
	for _, o := range m.st.Orders {
		if o.Receipt != nil && o.ID != order {
			size += o.Receipt.Size
		}
	}
	return size <= receiptsMax
}
