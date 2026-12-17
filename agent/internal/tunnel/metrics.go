package tunnel

import (
	"bytes"
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"net/url"
	"sort"
	"strings"
	"time"
)

// Consumption charts. Every Nodo that joined a server tells it, through the tunnel, how busy its machine is (CPU,
// memory, network) every metricsEvery. The server keeps the last hour of every site, and of itself, in memory only
// (lost on restart, never on disk) for the panel to draw. It also records the WireGuard traffic of every site,
// which it measures itself: the only series a MikroTik, a Linux box or an older agent has.

const (
	metricsPath = "/nodo-wg/metrics"
	// metricsKeep is how many points a node keeps: one hour at metricsEvery.
	metricsKeep = 240
	// A report older than metricsStale intervals no longer counts: the node stopped reporting.
	metricsStale = 3
)

// metricsEvery is the sampling interval. A variable so tests can shorten it.
var metricsEvery = 15 * time.Second

// HostReport is what a node says about its machine.
type HostReport struct {
	CPU        float64 `json:"cpu"` // percent of all cores over the last interval
	MemUsedKB  int64   `json:"memUsedKB"`
	MemTotalKB int64   `json:"memTotalKB"`
	// RxBps and TxBps add up the physical interfaces (bits per second); tunnels and bridges are left out so
	// nothing is counted twice.
	RxBps   uint64 `json:"rxBps"`
	TxBps   uint64 `json:"txBps"`
	Version string `json:"version,omitempty"`
}

// MetricsRequest is the report a joined Nodo sends through the tunnel.
type MetricsRequest struct {
	Token string     `json:"token"`
	Host  HostReport `json:"host"`
}

// MetricsPoint is one moment of a node. A nil field was not known then: no report from the node, or no tunnel
// counters (this server itself has no tunnel series).
type MetricsPoint struct {
	T     int64    `json:"t"`             // unix seconds
	CPU   *float64 `json:"cpu,omitempty"` // percent
	Mem   *float64 `json:"mem,omitempty"` // percent of memory in use
	RxBps *uint64  `json:"rxBps,omitempty"`
	TxBps *uint64  `json:"txBps,omitempty"`
	// The WireGuard traffic of the site, seen from the site: TunRx is what the server sent to it.
	TunRxBps *uint64 `json:"tunRxBps,omitempty"`
	TunTxBps *uint64 `json:"tunTxBps,omitempty"`
}

// history is a fixed-size circular buffer of points: adding to a full one drops the oldest.
type history struct {
	buf   []MetricsPoint
	start int
	n     int
}

func newHistory(size int) *history {
	if size < 1 {
		size = 1
	}
	return &history{buf: make([]MetricsPoint, size)}
}

func (h *history) add(p MetricsPoint) {
	if h.n < len(h.buf) {
		h.buf[(h.start+h.n)%len(h.buf)] = p
		h.n++
		return
	}
	h.buf[h.start] = p
	h.start = (h.start + 1) % len(h.buf)
}

// points returns a copy, oldest first.
func (h *history) points() []MetricsPoint {
	out := make([]MetricsPoint, h.n)
	for i := 0; i < h.n; i++ {
		out[i] = h.buf[(h.start+i)%len(h.buf)]
	}
	return out
}

// metricsState is the server's memory of its nodes. Guarded by Manager.mu.
type metricsState struct {
	self  *history
	sites map[string]*siteMetrics // by site id
	prev  map[string]sample       // WireGuard counters by public key, for the tunnel series
}

type siteMetrics struct {
	hist   *history
	last   HostReport
	lastAt time.Time
}

func (ms *metricsState) init() {
	if ms.sites == nil {
		ms.self, ms.sites, ms.prev = newHistory(metricsKeep), map[string]*siteMetrics{}, map[string]sample{}
	}
}

func (ms *metricsState) site(id string) *siteMetrics {
	ms.init()
	s := ms.sites[id]
	if s == nil {
		s = &siteMetrics{hist: newHistory(metricsKeep)}
		ms.sites[id] = s
	}
	return s
}

// RunMetrics samples until ctx ends: a server records itself and its sites, a registered client reports to its
// server. source reads this machine.
func (m *Manager) RunMetrics(ctx context.Context, source func() HostReport) {
	t := time.NewTicker(metricsEvery)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-t.C:
			m.mu.Lock()
			mode := m.st.Mode
			m.mu.Unlock()
			switch mode {
			case ModeServer:
				m.sampleMetrics(now, source())
			case ModeClient:
				rctx, cancel := context.WithTimeout(ctx, metricsEvery)
				_ = m.reportMetrics(rctx, source()) // an older server has no such endpoint: nothing to do about it
				cancel()
			}
		}
	}
}

func uptr(v uint64) *uint64   { return &v }
func fptr(v float64) *float64 { return &v }

// hostPoint fills the machine part of a point from a report.
func hostPoint(p *MetricsPoint, r HostReport) {
	p.CPU, p.RxBps, p.TxBps = fptr(r.CPU), uptr(r.RxBps), uptr(r.TxBps)
	if r.MemTotalKB > 0 {
		p.Mem = fptr(100 * float64(r.MemUsedKB) / float64(r.MemTotalKB))
	}
}

// sampleMetrics adds one point to this server and to every site: the site's latest report if it is recent, and
// its tunnel traffic since the previous sample.
func (m *Manager) sampleMetrics(now time.Time, self HostReport) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.st.Mode != ModeServer {
		return
	}
	ms := &m.metrics
	ms.init()
	p := MetricsPoint{T: now.Unix()}
	hostPoint(&p, self)
	ms.self.add(p)

	var stats map[string]PeerStats
	if m.k.Available() == nil {
		stats, _ = m.k.Stats()
	}
	keep := map[string]bool{}
	keys := map[string]bool{}
	for _, s := range m.st.Sites {
		keep[s.ID], keys[s.PublicKey] = true, true
		sm := ms.site(s.ID)
		sp := MetricsPoint{T: now.Unix()}
		if !sm.lastAt.IsZero() && now.Sub(sm.lastAt) <= metricsStale*metricsEvery {
			hostPoint(&sp, sm.last)
		}
		if ps, ok := stats[s.PublicKey]; ok {
			if prev, ok := ms.prev[s.PublicKey]; ok {
				if dt := now.Sub(prev.at).Seconds(); dt > 0.5 && ps.RxBytes >= prev.rx && ps.TxBytes >= prev.tx {
					sp.TunRxBps = uptr(uint64(float64(ps.TxBytes-prev.tx) * 8 / dt))
					sp.TunTxBps = uptr(uint64(float64(ps.RxBytes-prev.rx) * 8 / dt))
				}
			}
			ms.prev[s.PublicKey] = sample{at: now, rx: ps.RxBytes, tx: ps.TxBytes}
		}
		sm.hist.add(sp)
	}
	// Forget removed sites.
	for id := range ms.sites {
		if !keep[id] {
			delete(ms.sites, id)
		}
	}
	for k := range ms.prev {
		if !keys[k] {
			delete(ms.prev, k)
		}
	}
}

// siteByAddress finds the Nodo site that owns a tunnel address and holds the token. Called with m.mu held.
func (m *Manager) siteByAddress(from netip.Addr, token string) (int, error) {
	if m.st.Mode != ModeServer {
		return -1, ErrForbidden
	}
	for i, s := range m.st.Sites {
		if s.TunnelIP == from.Unmap().String() {
			if s.TokenHash == "" || subtle.ConstantTimeCompare([]byte(hashToken(token)), []byte(s.TokenHash)) != 1 {
				return -1, ErrForbidden
			}
			return i, nil
		}
	}
	return -1, ErrForbidden
}

// ReceiveMetrics stores a site's report. Like a registration, it must come from the site's tunnel address, which
// only that site's WireGuard key can use, and carry its secret.
func (m *Manager) ReceiveMetrics(from netip.Addr, req MetricsRequest) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	i, err := m.siteByAddress(from, req.Token)
	if err != nil {
		return err
	}
	r := req.Host
	if r.CPU < 0 || r.CPU > 100 || r.MemUsedKB < 0 || r.MemTotalKB < 0 || r.MemUsedKB > r.MemTotalKB || len(r.Version) > 40 {
		return invalid("bad metrics")
	}
	sm := m.metrics.site(m.st.Sites[i].ID)
	sm.last, sm.lastAt = r, m.now()
	return nil
}

// reportMetrics sends this client's report to its server.
func (m *Manager) reportMetrics(ctx context.Context, r HostReport) error {
	m.mu.Lock()
	if m.st.Mode != ModeClient || m.st.Server == nil || !m.st.Server.Registered {
		m.mu.Unlock()
		return nil
	}
	target, err := metricsURL(m.st.Server.RegisterURL)
	req := MetricsRequest{Token: m.st.Server.Token, Host: r}
	m.mu.Unlock()
	if err != nil {
		return err
	}
	body, _ := json.Marshal(req)
	hr, err := http.NewRequestWithContext(ctx, http.MethodPost, target, bytes.NewReader(body))
	if err != nil {
		return err
	}
	hr.Header.Set("Content-Type", "application/json")
	res, err := m.http.Do(hr)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(res.Body, 4<<10))
	if res.StatusCode != http.StatusNoContent && res.StatusCode != http.StatusOK {
		return fmt.Errorf("the server answered %d: %s", res.StatusCode, strings.TrimSpace(string(data)))
	}
	return nil
}

// metricsURL is the registration URL with the metrics path: same listener, reachable only through the tunnel.
func metricsURL(register string) (string, error) {
	u, err := url.Parse(register)
	if err != nil || u.Host == "" {
		return "", fmt.Errorf("bad registration address %q", register)
	}
	u.Path, u.RawQuery = metricsPath, ""
	return u.String(), nil
}

func (m *Manager) serveMetrics(w http.ResponseWriter, r *http.Request) {
	ap, err := netip.ParseAddrPort(r.RemoteAddr)
	if err != nil {
		http.Error(w, "bad address", http.StatusBadRequest)
		return
	}
	var req MetricsRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 16<<10)).Decode(&req); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	switch err := m.ReceiveMetrics(ap.Addr(), req); {
	case errors.Is(err, ErrForbidden):
		http.Error(w, "forbidden", http.StatusForbidden)
	case errors.Is(err, ErrInvalid):
		http.Error(w, err.Error(), http.StatusUnprocessableEntity)
	case err != nil:
		http.Error(w, err.Error(), http.StatusInternalServerError)
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}

// NodeMetrics is the history of one node for the panel.
type NodeMetrics struct {
	ID   string `json:"id"` // empty for this server
	Name string `json:"name"`
	Kind string `json:"kind"`
	Self bool   `json:"self,omitempty"`
	// Reporting: the node sent its machine's figures recently. False for a MikroTik, a Linux box, an older agent
	// or a node that is down; its tunnel traffic is still recorded.
	Reporting bool           `json:"reporting"`
	Last      *HostReport    `json:"last,omitempty"`
	LastAt    int64          `json:"lastAt,omitempty"`
	Points    []MetricsPoint `json:"points"`
}

// MetricsView is every node's history.
type MetricsView struct {
	IntervalSec int           `json:"intervalSec"`
	WindowSec   int           `json:"windowSec"`
	Nodes       []NodeMetrics `json:"nodes"`
}

// Metrics returns the history of this server and its sites (empty unless this node is a server).
func (m *Manager) Metrics() MetricsView {
	m.mu.Lock()
	defer m.mu.Unlock()
	v := MetricsView{IntervalSec: int(metricsEvery / time.Second), WindowSec: int(metricsKeep * metricsEvery / time.Second), Nodes: []NodeMetrics{}}
	if m.st.Mode != ModeServer {
		return v
	}
	ms := &m.metrics
	ms.init()
	now := m.now()
	self := NodeMetrics{Kind: KindNodo, Self: true, Points: ms.self.points()}
	if len(self.Points) > 0 {
		self.Reporting = true
	}
	v.Nodes = append(v.Nodes, self)
	var sites []NodeMetrics
	for _, s := range m.st.Sites {
		n := NodeMetrics{ID: s.ID, Name: s.Name, Kind: s.Kind, Points: []MetricsPoint{}}
		if sm := ms.sites[s.ID]; sm != nil {
			n.Points = sm.hist.points()
			if !sm.lastAt.IsZero() {
				last := sm.last
				n.Last, n.LastAt = &last, sm.lastAt.Unix()
				n.Reporting = now.Sub(sm.lastAt) <= metricsStale*metricsEvery
			}
		}
		sites = append(sites, n)
	}
	sort.Slice(sites, func(i, j int) bool { return sites[i].Name < sites[j].Name })
	v.Nodes = append(v.Nodes, sites...)
	return v
}
