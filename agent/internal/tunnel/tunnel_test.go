package tunnel

import (
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.zx2c4.com/wireguard/wgctrl/wgtypes"
)

// fakeKernel records the last configuration instead of touching the host.
type fakeKernel struct {
	mu        sync.Mutex
	cfg       *DeviceConfig
	ups       int
	routes    []netip.Prefix
	local     []netip.Prefix
	src       netip.Addr
	busyPorts map[int]bool
	stats     map[string]PeerStats
	upErr     error
	unavail   error
}

func (f *fakeKernel) Available() error { return f.unavail }
func (f *fakeKernel) Up(cfg DeviceConfig) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.upErr != nil {
		return f.upErr
	}
	f.cfg, f.ups = &cfg, f.ups+1
	return nil
}
func (f *fakeKernel) Down() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.cfg = nil
	return nil
}
func (f *fakeKernel) Stats() (map[string]PeerStats, error) { return f.stats, nil }
func (f *fakeKernel) HostRoutes() ([]netip.Prefix, error)  { return f.routes, nil }
func (f *fakeKernel) LocalNetworks() ([]netip.Prefix, error) {
	return f.local, nil
}
func (f *fakeKernel) DefaultSource() (netip.Addr, error) { return f.src, nil }
func (f *fakeKernel) UDPPortFree(p int) bool             { return !f.busyPorts[p] }
func (f *fakeKernel) Listen(string) (net.Listener, error) {
	return net.Listen("tcp", "127.0.0.1:0")
}
func (f *fakeKernel) config() *DeviceConfig {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.cfg
}

type memStore struct {
	mu sync.Mutex
	st State
}

func (s *memStore) Load() (State, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return cloneState(s.st), nil
}
func (s *memStore) Save(st State) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.st = cloneState(st)
	return nil
}

func pfx(ss ...string) []netip.Prefix {
	var out []netip.Prefix
	for _, s := range ss {
		out = append(out, netip.MustParsePrefix(s))
	}
	return out
}

func newServer(t *testing.T) (*Manager, *fakeKernel) {
	t.Helper()
	k := &fakeKernel{
		routes:    pfx("0.0.0.0/0", "172.27.2.0/24", "10.255.0.0/24"), // 10.255.0.0/24 is taken by something else
		local:     pfx("172.27.2.0/24"),
		src:       netip.MustParseAddr("172.27.2.3"),
		busyPorts: map[int]bool{DefaultPort: true},
	}
	m, err := New(&memStore{}, k)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(m.Close)
	return m, k
}

func TestEnableServerChoosesEverything(t *testing.T) {
	m, k := newServer(t)
	if err := m.EnableServer(ServerSettings{}); err != nil {
		t.Fatal(err)
	}
	v := m.Status()
	if v.Mode != ModeServer || v.ListenPort != DefaultPort+1 {
		t.Fatalf("mode %q port %d, want server on %d (the default is busy)", v.Mode, v.ListenPort, DefaultPort+1)
	}
	if v.Address != "10.255.1.1/24" {
		t.Fatalf("address %s, want the first free 10.255.N.0/24", v.Address)
	}
	if len(v.Networks) != 1 || v.Networks[0] != "172.27.2.0/24" || !v.NetworksAuto {
		t.Fatalf("networks %v auto=%v, want the host's LAN", v.Networks, v.NetworksAuto)
	}
	if v.EndpointDetected != "172.27.2.3" || !v.EndpointPrivate || !strings.Contains(v.PortForward, "dst-port=51821") {
		t.Fatalf("endpoint %q private=%v forward %q", v.EndpointDetected, v.EndpointPrivate, v.PortForward)
	}
	if v.PublicKey == "" || k.config() == nil || k.config().ListenPort != DefaultPort+1 {
		t.Fatal("the device was not configured")
	}
	// Enabling again keeps what was chosen.
	if err := m.EnableServer(ServerSettings{Endpoint: "203.0.113.10"}); err != nil {
		t.Fatal(err)
	}
	if v2 := m.Status(); v2.Address != v.Address || v2.ListenPort != v.ListenPort || v2.PublicKey != v.PublicKey || v2.Endpoint != "203.0.113.10" {
		t.Fatalf("settings changed on a second enable: %+v", v2)
	}
}

func TestValidation(t *testing.T) {
	m, _ := newServer(t)
	bad := []ServerSettings{
		{ListenPort: 70000},
		{Address: "10.255.9.0/24"},  // network address
		{Address: "172.27.2.10/24"}, // the host's LAN
		{Address: "10.9.0.1/8"},     // too large
		{Endpoint: "bad host; rm"},  // injection-looking
		{Networks: &[]string{"0.0.0.0/0"}},
		{Networks: &[]string{"10.1.0.0/16", "10.1.2.0/24"}}, // overlap
	}
	for _, in := range bad {
		if err := m.EnableServer(in); !errors.Is(err, ErrInvalid) {
			t.Errorf("%+v: err %v, want invalid", in, err)
		}
	}
	if err := m.EnableServer(ServerSettings{}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := m.AddSite(SiteInput{Name: ""}); !errors.Is(err, ErrInvalid) {
		t.Errorf("empty name: %v", err)
	}
	if _, _, err := m.AddSite(SiteInput{Name: "Pacu", Kind: KindMikroTik, Networks: []string{"172.27.2.0/24"}}); !errors.Is(err, ErrInvalid) {
		t.Errorf("site network = server network: %v", err)
	}
	if _, _, err := m.AddSite(SiteInput{Name: "Pacu", Kind: KindMikroTik, Networks: []string{"192.168.2.0/24"}}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := m.AddSite(SiteInput{Name: "pacu"}); !errors.Is(err, ErrInvalid) {
		t.Errorf("duplicate name: %v", err)
	}
	if _, _, err := m.AddSite(SiteInput{Name: "Otro", Kind: KindLinux, Networks: []string{"192.168.2.128/25"}}); !errors.Is(err, ErrInvalid) {
		t.Errorf("overlap with another site: %v", err)
	}
}

func TestPoolAssignment(t *testing.T) {
	p := netip.MustParsePrefix("10.255.1.1/29") // .1 server, .2-.6 sites, .7 broadcast
	var sites []Site
	for i := 0; i < 5; i++ {
		ip, err := freeAddress(p, sites)
		if err != nil {
			t.Fatal(err)
		}
		sites = append(sites, Site{TunnelIP: ip.String()})
	}
	if sites[0].TunnelIP != "10.255.1.2" || sites[4].TunnelIP != "10.255.1.6" {
		t.Fatalf("got %v", sites)
	}
	if _, err := freeAddress(p, sites); !errors.Is(err, ErrInvalid) {
		t.Fatalf("full subnet: %v", err)
	}
	sites = append(sites[:1], sites[2:]...) // .3 freed
	if ip, _ := freeAddress(p, sites); ip.String() != "10.255.1.3" {
		t.Fatalf("reuse: %s", ip)
	}
}

func TestRemoteConfigs(t *testing.T) {
	m, k := newServer(t)
	if err := m.EnableServer(ServerSettings{Endpoint: "203.0.113.10"}); err != nil {
		t.Fatal(err)
	}
	site, rc, err := m.AddSite(SiteInput{Name: "Pacu", Kind: KindMikroTik, Networks: []string{"192.168.2.0/24"}})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"/interface wireguard add name=nodo-wg", "endpoint-address=203.0.113.10 endpoint-port=51821", "allowed-address=10.255.1.0/24,172.27.2.0/24",
		"address=10.255.1.2/24", "/ip route add dst-address=172.27.2.0/24 gateway=nodo-wg", "persistent-keepalive=25s"} {
		if !strings.Contains(rc.Text, want) {
			t.Errorf("RouterOS config lacks %q:\n%s", want, rc.Text)
		}
	}
	if rc.Warning != "" {
		t.Errorf("warning with a typed endpoint: %s", rc.Warning)
	}
	// The server routes the site's network to it.
	cfg := k.config()
	if len(cfg.Peers) != 1 || cfg.Peers[0].PublicKey.String() != site.PublicKey || len(cfg.Routes) != 1 || cfg.Routes[0].String() != "192.168.2.0/24" {
		t.Fatalf("device %+v", cfg)
	}
	_, lc, err := m.AddSite(SiteInput{Name: "Caja Linux", Kind: KindLinux})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"[Interface]", "Address = 10.255.1.3/24", "Endpoint = 203.0.113.10:51821", "AllowedIPs = 10.255.1.0/24, 172.27.2.0/24"} {
		if !strings.Contains(lc.Text, want) {
			t.Errorf("wg conf lacks %q:\n%s", want, lc.Text)
		}
	}
	// The private key is shown, not stored, and never in the status.
	if strings.Contains(statusJSON(m), "PrivateKey") || strings.Contains(statusJSON(m), "tokenHash") {
		t.Fatal("secret in the status")
	}
}

func statusJSON(m *Manager) string {
	v := m.Status()
	var b strings.Builder
	b.WriteString(v.PublicKey)
	for _, s := range v.Sites {
		b.WriteString(s.Name + s.Notice)
	}
	return b.String()
}

func TestJoinCodeRoundTrip(t *testing.T) {
	k1, _ := wgtypes.GeneratePrivateKey()
	k2, _ := wgtypes.GeneratePrivateKey()
	jc := JoinCode{Endpoint: "203.0.113.10:51820", ServerKey: k1.PublicKey().String(), Key: k2.String(), Address: "10.255.0.2/24",
		Allowed: []string{"10.255.0.0/24", "172.27.2.0/24"}, Register: "http://10.255.0.1:51820/nodo-wg/register", Token: "abc"}
	code := jc.Encode()
	// Pasted with line breaks and spaces.
	got, err := ParseJoinCode(" " + code[:20] + "\n" + code[20:] + " ")
	if err != nil {
		t.Fatal(err)
	}
	if got.Address != jc.Address || got.Token != "abc" || len(got.Allowed) != 2 {
		t.Fatalf("got %+v", got)
	}
	for _, bad := range []string{"", "hello", joinPrefix + "!!!", joinPrefix + "e30"} {
		if _, err := ParseJoinCode(bad); !errors.Is(err, ErrInvalid) {
			t.Errorf("%q: %v", bad, err)
		}
	}
}

// The whole flow: the server enables itself, adds a Nodo site with only a name, the client joins with the code,
// registers through the "tunnel" (an HTTP transport that hands the request to the server with the client's tunnel
// address), rotates to its own key and gets its LAN routed.
func TestJoinAndRegister(t *testing.T) {
	defer func(a, b, c time.Duration) { rotateDelay, clientSwitch, firstTry = a, b, c }(rotateDelay, clientSwitch, firstTry)
	rotateDelay, clientSwitch, firstTry = 10*time.Millisecond, 30*time.Millisecond, 5*time.Millisecond

	srv, sk := newServer(t)
	if err := srv.EnableServer(ServerSettings{Endpoint: "203.0.113.10"}); err != nil {
		t.Fatal(err)
	}
	site, rc, err := srv.AddSite(SiteInput{Name: "sciptv"})
	if err != nil {
		t.Fatal(err)
	}
	if site.Kind != KindNodo || !strings.HasPrefix(rc.Text, joinPrefix) {
		t.Fatalf("kind %s text %q", site.Kind, rc.Text)
	}
	bootstrap := site.PublicKey

	ck := &fakeKernel{
		routes: pfx("0.0.0.0/0", "192.168.2.0/30", "172.18.0.0/30"),
		local:  pfx("192.168.2.0/30", "172.18.0.0/30"),
		src:    netip.MustParseAddr("192.168.2.1"),
	}
	cli, err := New(&memStore{}, ck)
	if err != nil {
		t.Fatal(err)
	}
	defer cli.Close()
	cli.http = &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		w := httptest.NewRecorder()
		r.RemoteAddr = site.TunnelIP + ":40000"
		srv.serveRegister(w, r)
		return w.Result(), nil
	})}
	if err := cli.Join(rc.Text, nil); err != nil {
		t.Fatal(err)
	}
	cfg := ck.config()
	if cfg == nil || cfg.Address.String() != "10.255.1.2/24" || len(cfg.Peers) != 1 || cfg.Peers[0].Endpoint != "203.0.113.10:51821" || cfg.Peers[0].KeepAlive != KeepAlive*time.Second {
		t.Fatalf("client device %+v", cfg)
	}
	if len(cfg.Routes) != 1 || cfg.Routes[0].String() != "172.27.2.0/24" {
		t.Fatalf("client routes %v, want the server's LAN", cfg.Routes)
	}

	deadline := time.Now().Add(3 * time.Second)
	for !cli.Status().Server.Registered {
		if time.Now().After(deadline) {
			t.Fatalf("not registered: %+v", cli.Status().Server)
		}
		time.Sleep(10 * time.Millisecond)
	}
	time.Sleep(50 * time.Millisecond) // the server applies the new key after rotateDelay

	sv := srv.Status()
	if len(sv.Sites) != 1 || !sv.Sites[0].Registered || strings.Join(sv.Sites[0].Networks, ",") != "192.168.2.0/30,172.18.0.0/30" {
		t.Fatalf("server site %+v", sv.Sites)
	}
	scfg := sk.config()
	if scfg.Peers[0].PublicKey.String() == bootstrap {
		t.Fatal("the server still runs with the bootstrap key")
	}
	ccfg := ck.config()
	if ccfg.PrivateKey.PublicKey() != scfg.Peers[0].PublicKey {
		t.Fatal("client and server keys do not match after the rotation")
	}
	if len(scfg.Routes) != 2 {
		t.Fatalf("server routes %v", scfg.Routes)
	}

	// The same registration again (its answer was lost on the way back) changes nothing and applies nothing: an
	// apply would cost the answer its way back, and every other site a moment without traffic.
	jc, err := ParseJoinCode(rc.Text)
	if err != nil {
		t.Fatal(err)
	}
	sk.mu.Lock()
	ups := sk.ups
	sk.mu.Unlock()
	again := RegisterRequest{Token: jc.Token, PublicKey: scfg.Peers[0].PublicKey.String(), Networks: sv.Sites[0].Networks}
	if _, err := srv.Register(netip.MustParseAddr(site.TunnelIP), again); err != nil {
		t.Fatal(err)
	}
	time.Sleep(50 * time.Millisecond)
	sk.mu.Lock()
	if sk.ups != ups {
		t.Fatalf("a repeated registration applied the device again (%d -> %d)", ups, sk.ups)
	}
	sk.mu.Unlock()

	// A second client using the same code from another address, or a wrong token, is refused.
	if _, err := srv.Register(netip.MustParseAddr("10.255.1.9"), RegisterRequest{Token: "x"}); !errors.Is(err, ErrForbidden) {
		t.Fatalf("stranger: %v", err)
	}
	if _, err := srv.Register(netip.MustParseAddr(site.TunnelIP), RegisterRequest{Token: "wrong"}); !errors.Is(err, ErrForbidden) {
		t.Fatalf("bad token: %v", err)
	}
}

func TestRegisterRefusesConflicts(t *testing.T) {
	srv, _ := newServer(t)
	if err := srv.EnableServer(ServerSettings{}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := srv.AddSite(SiteInput{Name: "A", Kind: KindMikroTik, Networks: []string{"192.168.50.0/24"}}); err != nil {
		t.Fatal(err)
	}
	_, rc, err := srv.AddSite(SiteInput{Name: "B"})
	if err != nil {
		t.Fatal(err)
	}
	jc, _ := ParseJoinCode(rc.Text)
	ip := netip.MustParsePrefix(jc.Address).Addr()
	resp, err := srv.Register(ip, RegisterRequest{Token: jc.Token, Networks: []string{"192.168.50.0/25", "172.27.2.0/24", "10.20.0.0/16", "junk"}})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(resp.Accepted, ",") != "10.20.0.0/16" || len(resp.Refused) != 2 {
		t.Fatalf("accepted %v refused %v", resp.Accepted, resp.Refused)
	}
}

func TestClientSkipsConflictingServerNetworks(t *testing.T) {
	srv, _ := newServer(t)
	if err := srv.EnableServer(ServerSettings{Endpoint: "203.0.113.10"}); err != nil {
		t.Fatal(err)
	}
	_, rc, _ := srv.AddSite(SiteInput{Name: "X"})
	ck := &fakeKernel{routes: pfx("0.0.0.0/0", "172.27.2.0/24"), local: pfx("172.27.2.0/24")} // same LAN as the server
	cli, _ := New(&memStore{}, ck)
	defer cli.Close()
	if err := cli.Join(rc.Text, &[]string{}); err != nil {
		t.Fatal(err)
	}
	v := cli.Status().Server
	if len(ck.config().Routes) != 0 || !strings.Contains(v.Notice, "172.27.2.0/24") {
		t.Fatalf("routes %v notice %q", ck.config().Routes, v.Notice)
	}
}

func TestFailedApplyKeepsPrevious(t *testing.T) {
	m, k := newServer(t)
	if err := m.EnableServer(ServerSettings{}); err != nil {
		t.Fatal(err)
	}
	k.upErr = errors.New("boom")
	if _, _, err := m.AddSite(SiteInput{Name: "A"}); err == nil {
		t.Fatal("no error")
	}
	k.upErr = nil
	if len(m.Status().Sites) != 0 {
		t.Fatal("the site was kept although it could not be applied")
	}
}

func TestUnavailableIsReported(t *testing.T) {
	k := &fakeKernel{unavail: errors.New("no module")}
	m, _ := New(&memStore{st: State{Mode: ModeServer}}, k)
	if err := m.Restore(); err == nil {
		t.Fatal("restore without WireGuard should fail (and only be reported)")
	}
	if v := m.Status(); v.Available || v.Problem == "" {
		t.Fatalf("%+v", v)
	}
}

func TestStoreRoundTrip(t *testing.T) {
	s, err := OpenDB(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if st, err := s.Load(); err != nil || st.Mode != ModeOff {
		t.Fatalf("%+v %v", st, err)
	}
	want := State{Mode: ModeServer, ListenPort: 51820, Sites: []Site{{ID: "a", Name: "A"}}}
	if err := s.Save(want); err != nil {
		t.Fatal(err)
	}
	got, err := s.Load()
	if err != nil || got.ListenPort != 51820 || len(got.Sites) != 1 {
		t.Fatalf("%+v %v", got, err)
	}
}

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
