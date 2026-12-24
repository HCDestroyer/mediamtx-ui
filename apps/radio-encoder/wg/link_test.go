package wg

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.zx2c4.com/wireguard/conn"
	"golang.zx2c4.com/wireguard/device"
	"golang.zx2c4.com/wireguard/tun/netstack"
)

func TestParseJoinCode(t *testing.T) {
	k1, _ := newKey()
	k2, _ := newKey()
	jc := JoinCode{Endpoint: "tv.example:51820", ServerKey: k1.public().String(), Key: k2.String(), Address: "10.0.0.2/24",
		Allowed: []string{"10.0.0.0/24"}, Register: "http://10.0.0.1:51820/nodo-wg/register", Token: "t"}
	code := jc.Encode()
	// A copy from a chat wraps the code: spaces and line breaks do not matter.
	got, err := ParseJoinCode(" " + code[:20] + "\n" + code[20:] + " ")
	if err != nil || got.Address != jc.Address || got.Token != "t" {
		t.Fatalf("parse: %+v %v", got, err)
	}
	for _, bad := range []string{"", "hola", "nodo-wg1:!!", strings.Replace(code, "nodo-wg1:", "nodo-wg2:", 1)} {
		if _, err := ParseJoinCode(bad); err == nil {
			t.Fatalf("%q was taken", bad)
		}
	}
	noToken := jc
	noToken.Token = ""
	if _, err := ParseJoinCode(noToken.Encode()); err == nil {
		t.Fatal("a code without its secret was taken")
	}
}

func TestKeys(t *testing.T) {
	// RFC 7748 6.1: Alice's private key and its public key.
	var k key
	for i, s := 0, "77076d0a7318a57d3c16c17251b26645df4c2f87ebc0992ab177fba51db92c2a"; i < 32; i++ {
		fmt.Sscanf(s[2*i:2*i+2], "%02x", &k[i])
	}
	if got := k.public().hex(); got != "8520f0098930a754748b7ddcb43ef75a0dbf3a0d26381af4eba4a98eaa9b4e6a" {
		t.Fatalf("public key %s", got)
	}
}

// fakeServer is a Nodo tunnel server as the booth sees it: WireGuard on 127.0.0.1, 10.0.0.1 inside, the
// registration of agent/internal/tunnel (the key the booth sends replaces the bootstrap key a second after the
// answer), and an echo on TCP 8000 and UDP 8890.
type fakeServer struct {
	dev   *device.Device
	net   *netstack.Net
	code  JoinCode
	mu    sync.Mutex
	times int
}

func newFakeServer(t *testing.T) *fakeServer {
	t.Helper()
	sk, _ := newKey()
	boot, _ := newKey()
	pc, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := pc.LocalAddr().(*net.UDPAddr).Port
	pc.Close()
	tdev, tnet, err := netstack.CreateNetTUN([]netip.Addr{netip.MustParseAddr("10.0.0.1")}, nil, mtu)
	if err != nil {
		t.Fatal(err)
	}
	s := &fakeServer{net: tnet, dev: device.NewDevice(tdev, conn.NewDefaultBind(), device.NewLogger(device.LogLevelError, "server: "))}
	t.Cleanup(s.dev.Close)
	if err := s.dev.IpcSet(fmt.Sprintf("private_key=%s\nlisten_port=%d\npublic_key=%s\nallowed_ip=10.0.0.2/32\n", sk.hex(), port, boot.public().hex())); err != nil {
		t.Fatal(err)
	}
	if err := s.dev.Up(); err != nil {
		t.Fatal(err)
	}
	s.code = JoinCode{Endpoint: fmt.Sprintf("localhost:%d", port), ServerKey: sk.public().String(), Key: boot.String(),
		Address: "10.0.0.2/24", Allowed: []string{"10.0.0.0/24"}, Register: "http://10.0.0.1:51820/nodo-wg/register", Token: "secreto"}

	reg, err := tnet.ListenTCPAddrPort(netip.MustParseAddrPort("10.0.0.1:51820"))
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /nodo-wg/register", func(w http.ResponseWriter, r *http.Request) {
		var req registerRequest
		if json.NewDecoder(r.Body).Decode(&req) != nil || req.Token != "secreto" {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		pub, err := parseKey(req.PublicKey)
		if err != nil {
			http.Error(w, "bad key", http.StatusUnprocessableEntity)
			return
		}
		s.mu.Lock()
		s.times++
		s.mu.Unlock()
		_ = json.NewEncoder(w).Encode(map[string]any{"accepted": []string{}})
		time.AfterFunc(time.Second, func() {
			_ = s.dev.IpcSet(fmt.Sprintf("public_key=%s\nremove=true\npublic_key=%s\nallowed_ip=10.0.0.2/32\n", boot.public().hex(), pub.hex()))
		})
	})
	srv := &http.Server{Handler: mux}
	go func() { _ = srv.Serve(reg) }()
	t.Cleanup(func() { srv.Close() })

	echoTCP, err := tnet.ListenTCPAddrPort(netip.MustParseAddrPort("10.0.0.1:8000"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { echoTCP.Close() })
	go func() {
		for {
			c, err := echoTCP.Accept()
			if err != nil {
				return
			}
			go func() { defer c.Close(); _, _ = io.Copy(c, c) }()
		}
	}()
	echoUDP, err := tnet.ListenUDPAddrPort(netip.MustParseAddrPort("10.0.0.1:8890"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { echoUDP.Close() })
	go func() {
		buf := make([]byte, 1500)
		for {
			n, from, err := echoUDP.ReadFrom(buf)
			if err != nil {
				return
			}
			_, _ = echoUDP.WriteTo(buf[:n], from)
		}
	}()
	return s
}

func roundTrip(t *testing.T, c net.Conn, msg string) {
	t.Helper()
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(5 * time.Second))
	if _, err := c.Write([]byte(msg)); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 64)
	n, err := c.Read(buf)
	if err != nil || string(buf[:n]) != msg {
		t.Fatalf("echo of %q: %q %v", msg, buf[:n], err)
	}
}

func TestJoinRegisterAndReach(t *testing.T) {
	s := newFakeServer(t)
	var mu sync.Mutex
	var saved []State
	save := func(st State) error { mu.Lock(); saved = append(saved, st); mu.Unlock(); return nil }
	l, err := Start(FromCode(s.code), save)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	deadline := time.Now().Add(20 * time.Second)
	for !l.Status().Registered {
		if time.Now().After(deadline) {
			t.Fatalf("not registered: %+v", l.Status())
		}
		time.Sleep(100 * time.Millisecond)
	}
	mu.Lock()
	last := saved[len(saved)-1]
	mu.Unlock()
	if !last.Registered || last.PendingKey != "" || last.PrivateKey == s.code.Key {
		t.Fatalf("saved after registering: registered=%v pending=%v same key=%v", last.Registered, last.PendingKey != "", last.PrivateKey == s.code.Key)
	}
	// After the switch to its own key the booth still reaches the server, by TCP and by UDP.
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	c, err := l.DialTCP(ctx, netip.MustParseAddrPort("10.0.0.1:8000"))
	if err != nil {
		t.Fatalf("TCP through the tunnel: %v", err)
	}
	roundTrip(t, c, "al aire")
	u, err := l.DialUDP(netip.MustParseAddrPort("10.0.0.1:8890"))
	if err != nil {
		t.Fatal(err)
	}
	roundTrip(t, u, "srt")
	st := l.Status()
	if !st.Connected || st.Server != "10.0.0.1" || st.Address != "10.0.0.2" || st.RxBytes == 0 || st.TxBytes == 0 {
		t.Fatalf("status: %+v", st)
	}
	if !l.Routes(netip.MustParseAddr("10.0.0.1")) || l.Routes(netip.MustParseAddr("192.0.2.1")) {
		t.Fatal("routes")
	}

	// Started again (the booth reopened) with the saved state, it goes straight in with its own key.
	l.Close()
	l2, err := Start(last, save)
	if err != nil {
		t.Fatal(err)
	}
	defer l2.Close()
	c, err = l2.DialTCP(ctx, netip.MustParseAddrPort("10.0.0.1:8000"))
	if err != nil {
		t.Fatalf("after reopening: %v", err)
	}
	roundTrip(t, c, "otra vez")
	// And the other way: the server passes a phone's connection on to the booth.
	if l2.Address().String() != "10.0.0.2" {
		t.Fatalf("address %s", l2.Address())
	}
	ln, err := l2.Listen(8097)
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		_, _ = io.Copy(c, c)
	}()
	c, err = s.net.DialContextTCPAddrPort(ctx, netip.MustParseAddrPort("10.0.0.2:8097"))
	if err != nil {
		t.Fatalf("to the booth: %v", err)
	}
	roundTrip(t, c, "hola cabina")
	_ = ln.Close()
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.times != 1 {
		t.Fatalf("registered %d times", s.times)
	}
}

func TestRoutable(t *testing.T) {
	p := func(ss ...string) []netip.Prefix {
		var out []netip.Prefix
		for _, s := range ss {
			out = append(out, netip.MustParsePrefix(s))
		}
		return out
	}
	allowed := p("10.255.0.0/24", "172.22.96.0/20", "192.168.10.0/24", "192.168.1.0/24")
	got := routable(allowed, netip.MustParsePrefix("10.255.0.2/24"), netip.MustParseAddr("172.22.109.111"), p("192.168.1.0/24"))
	want := p("10.255.0.0/24", "192.168.10.0/24") // not the server's own outside network, not this computer's LAN
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("routable: %v, want %v", got, want)
	}
}
