package wg

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.zx2c4.com/wireguard/conn"
	"golang.zx2c4.com/wireguard/device"
	"golang.zx2c4.com/wireguard/tun/netstack"
)

const (
	// mtu and keepAlive are the Nodo tunnel's (agent/internal/tunnel): an SRT packet fits, and the NAT mapping of
	// the booth's router stays open.
	mtu       = 1420
	keepAlive = 25
	// clientSwitch: the server takes the registered key a second after answering; the booth switches after this.
	clientSwitch = 2 * time.Second
	// stale is how long without a handshake before the tunnel counts as down and a server name is looked up again
	// (a dynamic address that changed).
	stale = 3 * time.Minute
)

// State is what the booth keeps of its tunnel, in its settings file (readable only by its user). It holds the
// booth's private key and the registration secret: never in an answer of the API.
type State struct {
	Endpoint    string   `json:"endpoint"`
	ServerKey   string   `json:"serverKey"`
	PrivateKey  string   `json:"privateKey"`
	Address     string   `json:"address"`
	Allowed     []string `json:"allowed"`
	RegisterURL string   `json:"registerURL"`
	Token       string   `json:"token"`
	PendingKey  string   `json:"pendingKey,omitempty"` // made here, sent at registration, used once accepted
	Registered  bool     `json:"registered,omitempty"`
}

// FromCode is the state of a booth that has just been given a join code.
func FromCode(jc JoinCode) State {
	return State{Endpoint: jc.Endpoint, ServerKey: jc.ServerKey, PrivateKey: jc.Key, Address: jc.Address,
		Allowed: append([]string(nil), jc.Allowed...), RegisterURL: jc.Register, Token: jc.Token}
}

// Status is what the window shows of the tunnel.
type Status struct {
	Address    string   `json:"address"`  // this booth in the tunnel
	Server     string   `json:"server"`   // the server in the tunnel: where the outputs point to go through it
	Endpoint   string   `json:"endpoint"` // the server from outside
	Networks   []string `json:"networks"` // reached through the tunnel
	Registered bool     `json:"registered"`
	Connected  bool     `json:"connected"`     // a handshake in the last 3 minutes
	Handshake  int64    `json:"handshakeAgoS"` // seconds since the last handshake, -1 never
	RxBytes    int64    `json:"rxBytes"`
	TxBytes    int64    `json:"txBytes"`
	Notice     string   `json:"notice,omitempty"`
}

// Link is the running tunnel.
type Link struct {
	save    func(State) error
	addr    netip.Prefix
	allowed []netip.Prefix
	dev     *device.Device
	tnet    *netstack.Net
	http    *http.Client
	cancel  context.CancelFunc
	done    chan struct{}

	mu         sync.Mutex
	st         State
	routes     []netip.Prefix // what goes through the tunnel (see routable)
	endpoint   string         // the server's address in use (an IP), "" until its name resolves
	usePending bool           // the device runs with the pending key while registering
	notice     string
}

// Start brings the tunnel up. save keeps a changed state (the key the booth makes for itself when it registers).
func Start(st State, save func(State) error) (*Link, error) {
	addr, err := netip.ParsePrefix(st.Address)
	if err != nil {
		return nil, fmt.Errorf("tunnel address: %w", err)
	}
	var allowed []netip.Prefix
	for _, a := range st.Allowed {
		p, err := netip.ParsePrefix(a)
		if err != nil {
			return nil, fmt.Errorf("tunnel network %s: %w", a, err)
		}
		allowed = append(allowed, p.Masked())
	}
	if _, err := parseKey(st.PrivateKey); err != nil {
		return nil, fmt.Errorf("tunnel key: %w", err)
	}
	if _, err := parseKey(st.ServerKey); err != nil {
		return nil, fmt.Errorf("server key: %w", err)
	}
	tdev, tnet, err := netstack.CreateNetTUN([]netip.Addr{addr.Addr()}, nil, mtu)
	if err != nil {
		return nil, err
	}
	logger := &device.Logger{Verbosef: device.DiscardLogf, Errorf: func(f string, a ...any) {
		if msg := fmt.Sprintf(f, a...); !strings.Contains(msg, "no known endpoint") { // the status says it already
			log.Print("wireguard: " + msg)
		}
	}}
	l := &Link{save: save, addr: addr, allowed: allowed, tnet: tnet, st: st, done: make(chan struct{})}
	l.routes = routable(allowed, addr, netip.Addr{}, localNetworks())
	l.dev = device.NewDevice(tdev, conn.NewDefaultBind(), logger)
	l.http = &http.Client{Timeout: 10 * time.Second, Transport: &http.Transport{
		DialContext: func(ctx context.Context, _, address string) (net.Conn, error) {
			ap, err := netip.ParseAddrPort(address)
			if err != nil {
				return nil, err
			}
			return l.DialTCP(ctx, ap)
		},
	}}
	l.resolve()
	if err := l.configure(); err != nil {
		l.dev.Close()
		return nil, err
	}
	if err := l.dev.Up(); err != nil {
		l.dev.Close()
		return nil, err
	}
	ctx, cancel := context.WithCancel(context.Background())
	l.cancel = cancel
	go l.run(ctx)
	return l, nil
}

// Close takes the tunnel down.
func (l *Link) Close() {
	l.cancel()
	<-l.done
	l.dev.Close()
}

// Routes says whether an address is reached through the tunnel.
func (l *Link) Routes(ip netip.Addr) bool {
	ip = ip.Unmap()
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, p := range l.routes {
		if p.Contains(ip) {
			return true
		}
	}
	return false
}

// routable is what of the server's networks goes through the tunnel, as a joined Nodo decides it
// (agent/internal/tunnel Join): always the tunnel's own subnet; not a network with the server's outside address
// in it (that address is reached directly), nor one this computer is on (its own LAN stays local).
func routable(allowed []netip.Prefix, addr netip.Prefix, endpoint netip.Addr, local []netip.Prefix) []netip.Prefix {
	sub := addr.Masked()
	out := []netip.Prefix{sub}
	for _, p := range allowed {
		if p == sub || (endpoint.IsValid() && p.Contains(endpoint)) {
			continue
		}
		mine := false
		for _, n := range local {
			if n.Overlaps(p) {
				mine = true
			}
		}
		if !mine {
			out = append(out, p)
		}
	}
	return out
}

// localNetworks are the IPv4 networks of this computer's interfaces (loopback and link-local left out).
func localNetworks() []netip.Prefix {
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return nil
	}
	var out []netip.Prefix
	for _, a := range addrs {
		ipn, ok := a.(*net.IPNet)
		if !ok {
			continue
		}
		ip, ok := netip.AddrFromSlice(ipn.IP)
		ip = ip.Unmap()
		if !ok || !ip.Is4() || ip.IsLoopback() || ip.IsLinkLocalUnicast() {
			continue
		}
		bits, _ := ipn.Mask.Size()
		out = append(out, netip.PrefixFrom(ip, bits).Masked())
	}
	return out
}

// DialTCP connects through the tunnel.
func (l *Link) DialTCP(ctx context.Context, addr netip.AddrPort) (net.Conn, error) {
	return l.tnet.DialContextTCPAddrPort(ctx, addr)
}

// Listen takes TCP connections that come through the tunnel to this booth.
func (l *Link) Listen(port int) (net.Listener, error) {
	return l.tnet.ListenTCP(&net.TCPAddr{Port: port})
}

// Address is this booth in the tunnel.
func (l *Link) Address() netip.Addr { return l.addr.Addr() }

// DialUDP opens a UDP socket to addr through the tunnel.
func (l *Link) DialUDP(addr netip.AddrPort) (net.Conn, error) {
	return l.tnet.DialUDPAddrPort(netip.AddrPort{}, addr)
}

// Status reads the tunnel's state and counters.
func (l *Link) Status() Status {
	l.mu.Lock()
	st, notice := l.st, l.notice
	l.mu.Unlock()
	s := Status{Address: l.addr.Addr().String(), Endpoint: st.Endpoint, Networks: []string{},
		Registered: st.Registered, Handshake: -1, Notice: notice}
	l.mu.Lock()
	for _, p := range l.routes {
		s.Networks = append(s.Networks, p.String())
	}
	l.mu.Unlock()
	if u, err := url.Parse(st.RegisterURL); err == nil {
		s.Server = u.Hostname()
	}
	last, rx, tx := l.stats()
	if !last.IsZero() {
		s.Handshake = int64(time.Since(last).Seconds())
		s.Connected = time.Since(last) < stale
	}
	s.RxBytes, s.TxBytes = rx, tx
	return s
}

// stats reads the server peer's last handshake and byte counters from the device.
func (l *Link) stats() (last time.Time, rx, tx int64) {
	text, err := l.dev.IpcGet()
	if err != nil {
		return
	}
	var sec, nsec int64
	sc := bufio.NewScanner(strings.NewReader(text))
	for sc.Scan() {
		k, v, _ := strings.Cut(sc.Text(), "=")
		n, _ := strconv.ParseInt(v, 10, 64)
		switch k {
		case "last_handshake_time_sec":
			sec = n
		case "last_handshake_time_nsec":
			nsec = n
		case "rx_bytes":
			rx = n
		case "tx_bytes":
			tx = n
		}
	}
	if sec > 0 {
		last = time.Unix(sec, nsec)
	}
	return
}

// resolve looks the server's address up; a failure (no internet yet) is tried again later.
func (l *Link) resolve() bool {
	l.mu.Lock()
	ep := l.st.Endpoint
	l.mu.Unlock()
	ua, err := net.ResolveUDPAddr("udp", ep)
	l.mu.Lock()
	defer l.mu.Unlock()
	if err != nil {
		l.notice = "cannot find the server " + ep + ": " + err.Error()
		return false
	}
	got := ua.AddrPort()
	if !got.IsValid() {
		return false
	}
	got = netip.AddrPortFrom(got.Addr().Unmap(), got.Port())
	changed := got.String() != l.endpoint
	l.endpoint = got.String()
	l.routes = routable(l.allowed, l.addr, got.Addr(), localNetworks())
	if strings.HasPrefix(l.notice, "cannot find the server") {
		l.notice = ""
	}
	return changed
}

// configure gives the device its key and the server peer.
func (l *Link) configure() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.configureLocked()
}

func (l *Link) configureLocked() error {
	active := l.st.PrivateKey
	if l.usePending && l.st.PendingKey != "" {
		active = l.st.PendingKey
	}
	priv, err := parseKey(active)
	if err != nil {
		return err
	}
	server, _ := parseKey(l.st.ServerKey)
	var b strings.Builder
	fmt.Fprintf(&b, "private_key=%s\nreplace_peers=true\npublic_key=%s\n", priv.hex(), server.hex())
	if l.endpoint != "" {
		fmt.Fprintf(&b, "endpoint=%s\n", l.endpoint)
	}
	fmt.Fprintf(&b, "persistent_keepalive_interval=%d\nreplace_allowed_ips=true\n", keepAlive)
	for _, p := range l.allowed {
		fmt.Fprintf(&b, "allowed_ip=%s\n", p)
	}
	return l.dev.IpcSet(b.String())
}

// run registers with the server until it works, and looks the server up again when the tunnel goes quiet.
func (l *Link) run(ctx context.Context) {
	defer close(l.done)
	wait := time.Second
	for fails := 0; ; {
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		last, _, _ := l.stats()
		l.mu.Lock()
		noEndpoint, registered := l.endpoint == "", l.st.Registered
		l.mu.Unlock()
		if noEndpoint || time.Since(last) > stale {
			if l.resolve() {
				l.mu.Lock()
				err := l.configureLocked()
				l.mu.Unlock()
				if err != nil {
					log.Printf("tunnel: %v", err)
				}
			}
		}
		if registered {
			wait = 30 * time.Second
			continue
		}
		err := l.register(ctx)
		if err == nil || ctx.Err() != nil {
			fails, wait = 0, time.Second
			continue
		}
		fails++
		l.mu.Lock()
		l.notice = "registering with the server: " + err.Error()
		// The server may already run with the pending key (the booth closed between its answer and the switch):
		// alternate between the two keys until one of them gets through.
		if fails%3 == 0 && l.st.PendingKey != "" {
			l.usePending = !l.usePending
			if err := l.configureLocked(); err != nil {
				log.Printf("tunnel: %v", err)
			}
		}
		l.mu.Unlock()
		if wait < 30*time.Second {
			wait *= 2
		}
	}
}

// registerRequest is what a Nodo server takes at its registration URL (agent/internal/tunnel RegisterRequest). A
// booth offers no networks of its own.
type registerRequest struct {
	Token     string   `json:"token"`
	PublicKey string   `json:"publicKey"`
	Networks  []string `json:"networks"`
}

// register gives the server a key made here, which replaces the bootstrap key of the join code.
func (l *Link) register(ctx context.Context) error {
	// Only this loop changes l.st, and it saves without l.mu: the booth asks for routes while it holds its own lock.
	l.mu.Lock()
	st := l.st
	l.mu.Unlock()
	if st.PendingKey == "" {
		k, err := newKey()
		if err != nil {
			return err
		}
		st.PendingKey = k.String()
		if err := l.save(st); err != nil {
			return err
		}
	}
	l.mu.Lock()
	l.st = st
	pending, _ := parseKey(l.st.PendingKey)
	body, _ := json.Marshal(registerRequest{Token: l.st.Token, PublicKey: pending.public().String(), Networks: []string{}})
	u := l.st.RegisterURL
	l.mu.Unlock()

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := l.http.Do(req)
	if err != nil {
		return err
	}
	data, _ := io.ReadAll(io.LimitReader(res.Body, 64<<10))
	res.Body.Close()
	if res.StatusCode != http.StatusOK {
		if res.StatusCode == http.StatusForbidden {
			return fmt.Errorf("the server refused the code (it was used already or made again: ask for a new one)")
		}
		return fmt.Errorf("the server answered %d: %s", res.StatusCode, strings.TrimSpace(string(data)))
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(clientSwitch):
	}
	st.PrivateKey, st.PendingKey, st.Registered = st.PendingKey, "", true
	if err := l.save(st); err != nil {
		return err
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.st, l.usePending, l.notice = st, false, ""
	return l.configureLocked()
}
