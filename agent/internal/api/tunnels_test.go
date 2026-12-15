package api

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"

	"nodo/agent/internal/auth"
	"nodo/agent/internal/media"
	"nodo/agent/internal/service"
	"nodo/agent/internal/tunnel"
)

// apiKernel stands in for the host: no interface is created in tests.
type apiKernel struct{ cfg *tunnel.DeviceConfig }

func (k *apiKernel) Available() error                            { return nil }
func (k *apiKernel) Up(c tunnel.DeviceConfig) error              { k.cfg = &c; return nil }
func (k *apiKernel) Down() error                                 { k.cfg = nil; return nil }
func (k *apiKernel) Stats() (map[string]tunnel.PeerStats, error) { return nil, nil }
func (k *apiKernel) HostRoutes() ([]netip.Prefix, error) {
	return []netip.Prefix{netip.MustParsePrefix("172.27.2.0/24")}, nil
}
func (k *apiKernel) LocalNetworks() ([]netip.Prefix, error) {
	return []netip.Prefix{netip.MustParsePrefix("172.27.2.0/24")}, nil
}
func (k *apiKernel) DefaultSource() (netip.Addr, error) {
	return netip.MustParseAddr("172.27.2.3"), nil
}
func (k *apiKernel) UDPPortFree(int) bool { return true }
func (k *apiKernel) Listen(string) (net.Listener, error) {
	return net.Listen("tcp", "127.0.0.1:0")
}

type memTunnelStore struct{ st tunnel.State }

func (s *memTunnelStore) Load() (tunnel.State, error) { return s.st, nil }
func (s *memTunnelStore) Save(st tunnel.State) error  { s.st = st; return nil }

func TestTunnelAPI(t *testing.T) {
	accounts, err := auth.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	tm, err := tunnel.New(&memTunnelStore{}, &apiKernel{})
	if err != nil {
		t.Fatal(err)
	}
	defer tm.Close()
	ctx, cancel := context.WithCancel(context.Background())
	mgr := service.NewManager(ctx, media.Config{}, slog.New(slog.NewTextHandler(io.Discard, nil)), nopStore{})
	srv := httptest.NewServer(New(Config{Token: token, Info: Info{Version: "test"}, Accounts: accounts, Limiter: auth.NewLimiter(3, time.Hour, time.Hour), Tunnels: tm}, mgr))
	defer func() { srv.Close(); mgr.StopAll(); cancel() }()
	_ = accounts.Create("admin", "correct horse")
	_ = accounts.Add("olga", "operator password", auth.RoleOperator)
	admin, op := login(t, srv, "admin", "correct horse"), login(t, srv, "olga", "operator password")

	if resp, _ := do(t, srv, "GET", "/api/v1/tunnels", op, ""); resp.StatusCode != 403 {
		t.Fatalf("an operator reading the tunnels: %d", resp.StatusCode)
	}
	// One click: an empty body turns the server on with everything chosen.
	resp, body := do(t, srv, "POST", "/api/v1/tunnels/server", admin, "")
	if resp.StatusCode != 200 || !strings.Contains(body, `"mode":"server"`) || !strings.Contains(body, `"listenPort":51820`) {
		t.Fatalf("enable: %d %s", resp.StatusCode, body)
	}
	// A site with only a name: a join code comes back once.
	resp, body = do(t, srv, "POST", "/api/v1/tunnels/sites", admin, `{"name":"sciptv"}`)
	var created struct {
		Site   map[string]any      `json:"site"`
		Config tunnel.RemoteConfig `json:"config"`
	}
	if resp.StatusCode != 201 || json.Unmarshal([]byte(body), &created) != nil || !strings.HasPrefix(created.Config.Text, "nodo-wg1:") {
		t.Fatalf("add site: %d %s", resp.StatusCode, body)
	}
	if _, ok := created.Site["tokenHash"]; ok {
		t.Fatal("the token hash leaked")
	}
	_, status := do(t, srv, "GET", "/api/v1/tunnels", admin, "")
	if strings.Contains(status, "privateKey") || strings.Contains(status, "tokenHash") || strings.Contains(status, created.Config.Text) {
		t.Fatalf("secret in the status: %s", status)
	}
	if resp, _ := do(t, srv, "POST", "/api/v1/tunnels/sites", admin, `{"name":"x","networks":["172.27.2.0/24"],"kind":"linux"}`); resp.StatusCode != 422 {
		t.Fatalf("overlapping network: %d", resp.StatusCode)
	}
	if resp, _ := do(t, srv, "POST", "/api/v1/tunnels/join", admin, `{"code":"`+created.Config.Text+`"}`); resp.StatusCode != 422 {
		t.Fatalf("a server joining another server: %d", resp.StatusCode)
	}
	// Consumption history: this server and the site, administrators only, no secret in it.
	if resp, _ := do(t, srv, "GET", "/api/v1/tunnels/metrics", op, ""); resp.StatusCode != 403 {
		t.Fatalf("an operator reading the metrics: %d", resp.StatusCode)
	}
	resp, body = do(t, srv, "GET", "/api/v1/tunnels/metrics", admin, "")
	var mv tunnel.MetricsView
	if resp.StatusCode != 200 || json.Unmarshal([]byte(body), &mv) != nil || len(mv.Nodes) != 2 || !mv.Nodes[0].Self || mv.Nodes[1].Name != "sciptv" || mv.Nodes[1].Reporting {
		t.Fatalf("metrics: %d %s", resp.StatusCode, body)
	}
	if strings.Contains(body, "token") {
		t.Fatalf("secret in the metrics: %s", body)
	}
	if resp, _ := do(t, srv, "DELETE", "/api/v1/tunnels/sites/sciptv", admin, ""); resp.StatusCode != 200 {
		t.Fatalf("delete site: %d", resp.StatusCode)
	}
	if resp, body := do(t, srv, "DELETE", "/api/v1/tunnels", admin, ""); resp.StatusCode != 200 || !strings.Contains(body, `"mode":""`) {
		t.Fatalf("disable: %d %s", resp.StatusCode, body)
	}
}
