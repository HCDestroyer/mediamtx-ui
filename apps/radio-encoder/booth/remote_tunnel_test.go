package booth

import (
	"encoding/json"
	"net"
	"strings"
	"testing"
)

func TestPhoneThroughTheTunnel(t *testing.T) {
	b, v := remoteBooth(t)
	_ = b.OpenPairing()
	p := newPhone(v.Port)
	_, body := p.pair(t, code(b), "Celular", "")
	var got struct{ Token string }
	_ = json.Unmarshal([]byte(body), &got)
	session := func(p *phoneClient) string {
		t.Helper()
		_, body := do(t, p.Client, "GET", p.base+"/api/session", "")
		return body
	}
	if err := b.JoinTunnel(encodedTestCode(t)); err != nil {
		t.Fatal(err)
	}
	if body := session(p); strings.Contains(body, "tunnel") {
		t.Fatalf("anybody learns the tunnel's address: %s", body)
	}
	p.sign(got.Token)
	if body := session(p); !strings.Contains(body, `"tunnel":"10.255.0.2"`) {
		t.Fatalf("a paired phone does not learn it: %s", body)
	}
	// Nothing answers at the test's server: an ordinary port stands for what comes out of the tunnel.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go b.rem.takeFromTunnel(ln)
	q := newPhone(ln.Addr().(*net.TCPAddr).Port)
	q.sign(got.Token)
	if status, _ := do(t, q.Client, "GET", q.base+"/api/state", ""); status != 200 || q.finger != p.finger {
		t.Fatalf("through the tunnel: %d", status)
	}
	if err := b.SetRemote(false); err != nil {
		t.Fatal(err)
	}
	if _, err := q.Get(q.base + "/api/state"); err == nil {
		t.Fatal("off, it still answers in the tunnel")
	}
	if err := b.SetRemote(true); err != nil {
		t.Fatal(err)
	}
	if status, _ := do(t, q.Client, "GET", q.base+"/api/state", ""); status != 200 {
		t.Fatalf("on again: %d", status)
	}
	if err := b.LeaveTunnel(); err != nil {
		t.Fatal(err)
	}
	if body := session(p); !strings.Contains(body, `"tunnel":""`) {
		t.Fatalf("after leaving: %s", body)
	}
}
