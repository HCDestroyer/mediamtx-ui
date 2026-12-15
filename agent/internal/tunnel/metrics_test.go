package tunnel

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"
)

func TestHistoryKeepsTheNewestPointsInOrder(t *testing.T) {
	h := newHistory(3)
	if len(h.points()) != 0 {
		t.Fatal("a new history is empty")
	}
	for i := int64(1); i <= 2; i++ {
		h.add(MetricsPoint{T: i})
	}
	if got := h.points(); len(got) != 2 || got[0].T != 1 || got[1].T != 2 {
		t.Fatalf("partial: %+v", got)
	}
	for i := int64(3); i <= 7; i++ {
		h.add(MetricsPoint{T: i})
	}
	got := h.points()
	if len(got) != 3 || got[0].T != 5 || got[1].T != 6 || got[2].T != 7 {
		t.Fatalf("after wrapping: %+v", got)
	}
	got[0].T = 99 // a copy: the caller cannot change the history
	if h.points()[0].T != 5 {
		t.Fatal("points must return a copy")
	}
	if len(h.buf) != 3 {
		t.Fatal("the buffer never grows")
	}
}

func TestMetricsURLUsesTheRegistrationListener(t *testing.T) {
	got, err := metricsURL("http://10.255.1.1:51821/nodo-wg/register")
	if err != nil || got != "http://10.255.1.1:51821/nodo-wg/metrics" {
		t.Fatalf("%q %v", got, err)
	}
	if _, err := metricsURL("not a url"); err == nil {
		t.Fatal("a bad address must fail")
	}
}

// serverWithSite is a tunnel server with one Nodo site and the secret of its join code.
func serverWithSite(t *testing.T) (*Manager, *fakeKernel, Site, string) {
	t.Helper()
	srv, k := newServer(t)
	if err := srv.EnableServer(ServerSettings{Endpoint: "203.0.113.10"}); err != nil {
		t.Fatal(err)
	}
	site, rc, err := srv.AddSite(SiteInput{Name: "SC-PACU"})
	if err != nil {
		t.Fatal(err)
	}
	jc, err := ParseJoinCode(rc.Text)
	if err != nil {
		t.Fatal(err)
	}
	return srv, k, site, jc.Token
}

func TestReceiveMetricsChecksTheSenderAndTheFigures(t *testing.T) {
	srv, _, site, token := serverWithSite(t)
	from := netip.MustParseAddr(site.TunnelIP)
	good := HostReport{CPU: 40, MemUsedKB: 4_000_000, MemTotalKB: 16_000_000, RxBps: 1e8, TxBps: 2e8}
	if err := srv.ReceiveMetrics(netip.MustParseAddr("10.255.1.200"), MetricsRequest{Token: token, Host: good}); !errors.Is(err, ErrForbidden) {
		t.Fatalf("another address: %v", err)
	}
	if err := srv.ReceiveMetrics(from, MetricsRequest{Token: "wrong", Host: good}); !errors.Is(err, ErrForbidden) {
		t.Fatalf("wrong secret: %v", err)
	}
	for _, bad := range []HostReport{{CPU: 140}, {CPU: -1}, {MemUsedKB: 10, MemTotalKB: 5}, {MemTotalKB: -1}, {Version: strings.Repeat("x", 50)}} {
		if err := srv.ReceiveMetrics(from, MetricsRequest{Token: token, Host: bad}); !errors.Is(err, ErrInvalid) {
			t.Fatalf("%+v: %v", bad, err)
		}
	}
	if err := srv.ReceiveMetrics(from, MetricsRequest{Token: token, Host: good}); err != nil {
		t.Fatal(err)
	}
	// A client does not take reports.
	cli, err := New(&memStore{}, &fakeKernel{})
	if err != nil {
		t.Fatal(err)
	}
	if err := cli.ReceiveMetrics(from, MetricsRequest{Token: token, Host: good}); !errors.Is(err, ErrForbidden) {
		t.Fatalf("not a server: %v", err)
	}
}

func TestSamplesRecordReportsTunnelTrafficAndStaleness(t *testing.T) {
	srv, k, site, token := serverWithSite(t)
	clock := time.Unix(1_800_000_000, 0)
	srv.now = func() time.Time { return clock }
	from := netip.MustParseAddr(site.TunnelIP)

	k.stats = map[string]PeerStats{site.PublicKey: {RxBytes: 1000, TxBytes: 5000}}
	self := HostReport{CPU: 12.5, MemUsedKB: 2_000_000, MemTotalKB: 8_000_000, RxBps: 300, TxBps: 400}
	// Before any report: tunnel counters only, and the first sample has no rate yet.
	srv.sampleMetrics(clock, self)
	if err := srv.ReceiveMetrics(from, MetricsRequest{Token: token, Host: HostReport{CPU: 50, MemUsedKB: 1, MemTotalKB: 4, RxBps: 7, TxBps: 9, Version: "0.5.37"}}); err != nil {
		t.Fatal(err)
	}
	clock = clock.Add(metricsEvery)
	// 15 s later the server received 15 000 bytes from the site and sent it 30 000.
	k.stats = map[string]PeerStats{site.PublicKey: {RxBytes: 16_000, TxBytes: 35_000}}
	srv.sampleMetrics(clock, self)

	v := srv.Metrics()
	if v.IntervalSec != int(metricsEvery/time.Second) || len(v.Nodes) != 2 {
		t.Fatalf("view %+v", v)
	}
	me, sc := v.Nodes[0], v.Nodes[1]
	if !me.Self || len(me.Points) != 2 || *me.Points[1].CPU != 12.5 || *me.Points[1].Mem != 25 || me.Points[1].TunRxBps != nil {
		t.Fatalf("self %+v", me)
	}
	if sc.ID != site.ID || sc.Name != "SC-PACU" || !sc.Reporting || sc.Last == nil || sc.Last.Version != "0.5.37" || len(sc.Points) != 2 {
		t.Fatalf("site %+v", sc)
	}
	first, second := sc.Points[0], sc.Points[1]
	if first.CPU != nil || first.TunRxBps != nil {
		t.Fatalf("first point knew nothing yet: %+v", first)
	}
	if second.CPU == nil || *second.CPU != 50 || *second.Mem != 25 || *second.RxBps != 7 {
		t.Fatalf("second point: %+v", second)
	}
	// Seen from the site: it received what the server sent (30 000 B in 15 s = 16 kbit/s).
	if second.TunRxBps == nil || *second.TunRxBps != 16_000 || *second.TunTxBps != 8_000 {
		t.Fatalf("tunnel rates %v %v", second.TunRxBps, second.TunTxBps)
	}

	// The site goes quiet: after metricsStale intervals its figures stop, the tunnel series goes on.
	clock = clock.Add(time.Duration(metricsStale+1) * metricsEvery)
	srv.sampleMetrics(clock, self)
	v = srv.Metrics()
	sc = v.Nodes[1]
	last := sc.Points[len(sc.Points)-1]
	if sc.Reporting || last.CPU != nil || last.TunRxBps == nil || sc.Last == nil {
		t.Fatalf("stale site %+v last %+v", sc, last)
	}

	// The JSON leaves out what was not known.
	data, _ := json.Marshal(first)
	if strings.Contains(string(data), "cpu") || !strings.Contains(string(data), `"t":`) {
		t.Fatalf("json %s", data)
	}

	// A removed site is forgotten.
	if err := srv.RemoveSite(site.ID); err != nil {
		t.Fatal(err)
	}
	srv.sampleMetrics(clock.Add(metricsEvery), self)
	if v := srv.Metrics(); len(v.Nodes) != 1 || len(srv.metrics.sites) != 0 || len(srv.metrics.prev) != 0 {
		t.Fatalf("after removal %+v", v)
	}
}

func TestHistoryIsBounded(t *testing.T) {
	srv, _, _, _ := serverWithSite(t)
	clock := time.Unix(1_800_000_000, 0)
	for i := 0; i < metricsKeep+50; i++ {
		srv.sampleMetrics(clock.Add(time.Duration(i)*metricsEvery), HostReport{CPU: float64(i % 100)})
	}
	for _, n := range srv.Metrics().Nodes {
		if len(n.Points) != metricsKeep {
			t.Fatalf("%s keeps %d points, want %d", n.Name, len(n.Points), metricsKeep)
		}
	}
}

func TestAClientReportsThroughTheTunnel(t *testing.T) {
	srv, _, site, token := serverWithSite(t)
	st := State{Mode: ModeClient, Address: site.TunnelIP + "/24", Server: &ServerPeer{Registered: true, Token: token, RegisterURL: "http://10.255.1.1:51821/nodo-wg/register"}}
	cli, err := New(&memStore{st: st}, &fakeKernel{})
	if err != nil {
		t.Fatal(err)
	}
	var path string
	cli.http = &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		path = r.URL.Path
		w := httptest.NewRecorder()
		r.RemoteAddr = site.TunnelIP + ":40000"
		srv.serveMetrics(w, r)
		return w.Result(), nil
	})}
	if err := cli.reportMetrics(context.Background(), HostReport{CPU: 33, MemUsedKB: 1, MemTotalKB: 2}); err != nil {
		t.Fatal(err)
	}
	if path != metricsPath {
		t.Fatalf("path %q", path)
	}
	srv.sampleMetrics(time.Now(), HostReport{})
	sc := srv.Metrics().Nodes[1]
	if !sc.Reporting || sc.Last.CPU != 33 {
		t.Fatalf("site %+v", sc)
	}

	// An older server has no such endpoint: an error, never a panic or a retry storm.
	cli.http = &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		w := httptest.NewRecorder()
		http.NotFound(w, r)
		return w.Result(), nil
	})}
	if err := cli.reportMetrics(context.Background(), HostReport{}); err == nil || !strings.Contains(err.Error(), "404") {
		t.Fatalf("old server: %v", err)
	}

	// Unregistered clients stay quiet.
	cli.st.Server.Registered = false
	cli.http = &http.Client{Transport: roundTrip(func(*http.Request) (*http.Response, error) {
		t.Fatal("an unregistered client must not report")
		return nil, nil
	})}
	if err := cli.reportMetrics(context.Background(), HostReport{}); err != nil {
		t.Fatal(err)
	}
}

func TestMetricsAreEmptyUnlessServer(t *testing.T) {
	m, err := New(&memStore{}, &fakeKernel{})
	if err != nil {
		t.Fatal(err)
	}
	m.sampleMetrics(time.Now(), HostReport{CPU: 1})
	if v := m.Metrics(); len(v.Nodes) != 0 || v.Nodes == nil {
		t.Fatalf("%+v", v)
	}
}
