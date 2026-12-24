package tunnel

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"time"

	"golang.zx2c4.com/wireguard/wgctrl/wgtypes"
)

// joinPrefix starts every join code, so a pasted code is recognised (and a wrong paste explained).
const joinPrefix = "nodo-wg1:"

// JoinCode is what a server gives another Nodo. It holds a bootstrap private key and the registration secret:
// treat it like a password. The bootstrap key stops working once the client has registered its own key.
type JoinCode struct {
	Endpoint  string   `json:"e"` // host:port of the server, from outside
	ServerKey string   `json:"s"` // the server's public key
	Key       string   `json:"k"` // bootstrap private key of the site
	Address   string   `json:"a"` // the site's tunnel address with the subnet
	Allowed   []string `json:"n"` // routed through the tunnel: the tunnel subnet + the server's networks
	Register  string   `json:"r"` // registration URL on the server's tunnel address
	Token     string   `json:"t"` // registration secret
}

// Encode turns the code into the text the user copies.
func (jc JoinCode) Encode() string {
	data, _ := json.Marshal(jc)
	return joinPrefix + base64.RawURLEncoding.EncodeToString(data)
}

// ParseJoinCode reads a pasted code (spaces and line breaks from the copy are ignored).
func ParseJoinCode(s string) (JoinCode, error) {
	s = strings.Join(strings.Fields(s), "")
	rest, ok := strings.CutPrefix(s, joinPrefix)
	if !ok {
		return JoinCode{}, invalid("this is not a Nodo join code (it starts with %s)", joinPrefix)
	}
	data, err := base64.RawURLEncoding.DecodeString(rest)
	if err != nil {
		return JoinCode{}, invalid("the join code is damaged (copy it again)")
	}
	var jc JoinCode
	if err := json.Unmarshal(data, &jc); err != nil {
		return JoinCode{}, invalid("the join code is damaged (copy it again)")
	}
	if _, err := wgtypes.ParseKey(jc.ServerKey); err != nil {
		return JoinCode{}, invalid("the join code has a bad server key")
	}
	if _, err := wgtypes.ParseKey(jc.Key); err != nil {
		return JoinCode{}, invalid("the join code has a bad key")
	}
	if !strings.HasPrefix(jc.Register, "http://") || jc.Token == "" {
		return JoinCode{}, invalid("the join code has no registration data")
	}
	return jc, nil
}

// endpoint is the address the remote side dials: the one typed by the user, else the detected one.
func (m *Manager) endpoint() (string, string) {
	if m.st.Endpoint != "" {
		host, port, err := splitEndpoint(m.st.Endpoint, m.st.ListenPort)
		if err == nil {
			return net.JoinHostPort(host, strconv.Itoa(port)), ""
		}
	}
	ip, err := m.k.DefaultSource()
	if err != nil {
		return net.JoinHostPort("PUBLIC_IP", strconv.Itoa(m.st.ListenPort)),
			"This server could not find its own address: replace PUBLIC_IP with the public address of the edge router."
	}
	warn := ""
	if ip.IsPrivate() {
		warn = "The address " + ip.String() + " is private: if the site is outside this network, set the public address of the edge router in the server settings and forward the UDP port to this host."
	}
	return net.JoinHostPort(ip.String(), strconv.Itoa(m.st.ListenPort)), warn
}

func (m *Manager) remoteConfig(site Site, priv wgtypes.Key, token string) RemoteConfig {
	endpoint, warn := m.endpoint()
	server, _ := wgtypes.ParseKey(m.st.PrivateKey)
	addr := netip.MustParsePrefix(m.st.Address)
	siteAddr := netip.PrefixFrom(netip.MustParseAddr(site.TunnelIP), addr.Bits())
	allowed := append([]string{addr.Masked().String()}, m.st.Networks...)
	detected := ""
	if ip, err := m.k.DefaultSource(); err == nil {
		detected = ip.String()
	}
	rc := RemoteConfig{Kind: site.Kind, PortForward: portForward(m.st.ListenPort, detected), Warning: warn}
	host, port, _ := net.SplitHostPort(endpoint)
	switch site.Kind {
	case KindNodo:
		rc.Text = JoinCode{Endpoint: endpoint, ServerKey: server.PublicKey().String(), Key: priv.String(), Address: siteAddr.String(), Allowed: allowed,
			Register: "http://" + net.JoinHostPort(addr.Addr().String(), strconv.Itoa(m.st.ListenPort)) + registerPath, Token: token}.Encode()
	case KindMikroTik:
		var b strings.Builder
		fmt.Fprintf(&b, "/interface wireguard add name=%s mtu=%d listen-port=%d private-key=\"%s\" comment=\"Nodo\"\n", Interface, MTU, m.st.ListenPort, priv.String())
		fmt.Fprintf(&b, "/ip address add address=%s interface=%s comment=\"Nodo\"\n", siteAddr, Interface)
		fmt.Fprintf(&b, "/interface wireguard peers add interface=%s public-key=\"%s\" endpoint-address=%s endpoint-port=%s allowed-address=%s persistent-keepalive=%ds comment=\"Nodo\"\n",
			Interface, server.PublicKey(), host, port, strings.Join(allowed, ","), KeepAlive)
		for _, n := range m.st.Networks {
			fmt.Fprintf(&b, "/ip route add dst-address=%s gateway=%s comment=\"Nodo\"\n", n, Interface)
		}
		rc.Text = b.String()
	case KindLinux:
		var b strings.Builder
		fmt.Fprintf(&b, "# /etc/wireguard/%s.conf, then: sudo systemctl enable --now wg-quick@%s\n", Interface, Interface)
		fmt.Fprintf(&b, "[Interface]\nPrivateKey = %s\nAddress = %s\nMTU = %d\n\n", priv, siteAddr, MTU)
		fmt.Fprintf(&b, "[Peer]\nPublicKey = %s\nEndpoint = %s\nAllowedIPs = %s\nPersistentKeepalive = %d\n", server.PublicKey(), endpoint, strings.Join(allowed, ", "), KeepAlive)
		rc.Text = b.String()
	}
	return rc
}

// portForward is the RouterOS rule that sends the tunnel's UDP port from the edge router to this host.
func portForward(port int, hostIP string) string {
	if hostIP == "" {
		hostIP = "THIS_HOST_IP"
	}
	return fmt.Sprintf("/ip firewall nat add chain=dstnat protocol=udp dst-port=%d action=dst-nat to-addresses=%s to-ports=%d comment=\"Nodo WireGuard\"", port, hostIP, port)
}

// ---- registration listener (server) ----

const registerPath = "/nodo-wg/register"

// startRegistrar listens on the tunnel address, TCP, same port number as the tunnel: reachable only through the
// tunnel. Started again when the address or the port changes; a failure is reported in the status.
func (m *Manager) startRegistrar() {
	p, err := netip.ParsePrefix(m.st.Address)
	if err != nil {
		return
	}
	want := net.JoinHostPort(p.Addr().String(), strconv.Itoa(m.st.ListenPort))
	if m.regSrv != nil && m.regAddr == want {
		return
	}
	m.stopRegistrar()
	ln, err := m.k.Listen(want)
	if err != nil {
		m.applyErr = "registration listener: " + err.Error()
		return
	}
	mux := http.NewServeMux()
	mux.HandleFunc("POST "+registerPath, m.serveRegister)
	mux.HandleFunc("POST "+metricsPath, m.serveMetrics)
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodConnect { // it has no path to route by
			m.serveRelay(w, r)
			return
		}
		mux.ServeHTTP(w, r)
	})
	srv := &http.Server{Handler: h, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 10 * time.Second}
	m.regSrv, m.regAddr = srv, want
	go func() {
		if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Printf("tunnel registration listener: %v", err)
		}
	}()
}

func (m *Manager) stopRegistrar() {
	if m.regSrv != nil {
		_ = m.regSrv.Close()
		m.regSrv, m.regAddr = nil, ""
	}
}

func (m *Manager) serveRegister(w http.ResponseWriter, r *http.Request) {
	ap, err := netip.ParseAddrPort(r.RemoteAddr)
	if err != nil {
		http.Error(w, "bad address", http.StatusBadRequest)
		return
	}
	var req RegisterRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 16<<10)).Decode(&req); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	resp, err := m.Register(ap.Addr(), req)
	switch {
	case errors.Is(err, ErrForbidden):
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	case errors.Is(err, ErrInvalid):
		http.Error(w, err.Error(), http.StatusUnprocessableEntity)
		return
	case err != nil:
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(resp)
}

// postJSON sends the registration and reads the answer.
func postJSON(ctx context.Context, c *http.Client, url string, req RegisterRequest) (RegisterResponse, error) {
	body, _ := json.Marshal(req)
	hr, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return RegisterResponse{}, err
	}
	hr.Header.Set("Content-Type", "application/json")
	res, err := c.Do(hr)
	if err != nil {
		return RegisterResponse{}, err
	}
	defer res.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(res.Body, 64<<10))
	if res.StatusCode != http.StatusOK {
		return RegisterResponse{}, fmt.Errorf("the server answered %d: %s", res.StatusCode, strings.TrimSpace(string(data)))
	}
	var out RegisterResponse
	if err := json.Unmarshal(data, &out); err != nil {
		return RegisterResponse{}, err
	}
	return out, nil
}
