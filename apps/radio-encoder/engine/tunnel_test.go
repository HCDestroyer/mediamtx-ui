package engine

import (
	"context"
	"net"
	"net/netip"
	"sync/atomic"
	"testing"
	"time"
)

// fakeTunnel routes 10.9.0.0/24 and reaches 10.9.0.1:<port> at 127.0.0.1:<port>, counting what went through it.
type fakeTunnel struct{ tcp, udp atomic.Int32 }

func (f *fakeTunnel) Routes(ip netip.Addr) bool {
	return netip.MustParsePrefix("10.9.0.0/24").Contains(ip)
}

func (f *fakeTunnel) DialTCP(ctx context.Context, ap netip.AddrPort) (net.Conn, error) {
	f.tcp.Add(1)
	var d net.Dialer
	return d.DialContext(ctx, "tcp", netip.AddrPortFrom(netip.MustParseAddr("127.0.0.1"), ap.Port()).String())
}

func (f *fakeTunnel) DialUDP(ap netip.AddrPort) (net.Conn, error) {
	f.udp.Add(1)
	return net.Dial("udp", netip.AddrPortFrom(netip.MustParseAddr("127.0.0.1"), ap.Port()).String())
}

func useFakeTunnel(t *testing.T) *fakeTunnel {
	f := &fakeTunnel{}
	SetTunnel(f)
	t.Cleanup(func() { SetTunnel(nil) })
	return f
}

func TestProbesThroughTheTunnel(t *testing.T) {
	ice := fakeCheck(t)
	srtAddr := fakeSRTCheck(t)
	f := useFakeTunnel(t)
	ctx := context.Background()
	_, icePort, _ := net.SplitHostPort(ice)
	_, srtPort, _ := net.SplitHostPort(srtAddr)

	r := Probe(ctx, Output{ID: "a", URL: "icecast://source:secret@10.9.0.1:" + icePort + "/live", Codec: "mp3", Kbps: 128}, time.Second)
	if steps(r) != "dns=ok connect=ok password=ok speed=ok" || f.tcp.Load() < 2 { // the connection step, then the checks (one kept-alive connection)
		t.Fatalf("Icecast through the tunnel: %s, %d TCP dials", steps(r), f.tcp.Load())
	}
	r = Probe(ctx, Output{ID: "s", URL: "srt://10.9.0.1:" + srtPort + "?streamid=live:secret", Codec: "aac", Kbps: 96}, time.Second)
	if steps(r) != "dns=ok connect=ok password=ok speed=ok" || r.UpKbps <= 0 || f.udp.Load() != 1 {
		t.Fatalf("SRT through the tunnel: %s %+v, %d UDP dials", steps(r), r, f.udp.Load())
	}
	// An address the tunnel does not route goes directly.
	before := f.tcp.Load()
	if r = Probe(ctx, Output{ID: "b", URL: "icecast://source:secret@" + ice + "/live", Codec: "mp3", Kbps: 128}, 0); steps(r) != "dns=ok connect=ok password=ok" || f.tcp.Load() != before {
		t.Fatalf("direct: %s, tunnel dials %d -> %d", steps(r), before, f.tcp.Load())
	}
}

func TestRelayTakesOnlyItsCaller(t *testing.T) {
	echo, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer echo.Close()
	go func() {
		buf := make([]byte, 1500)
		for {
			n, from, err := echo.ReadFromUDP(buf)
			if err != nil {
				return
			}
			_, _ = echo.WriteToUDP(buf[:n], from)
		}
	}()
	remote, _ := net.Dial("udp", echo.LocalAddr().String())
	r, err := newUDPRelay(remote)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	caller, _ := net.Dial("udp", r.addr())
	other, _ := net.Dial("udp", r.addr())
	defer caller.Close()
	defer other.Close()
	read := func(c net.Conn) string {
		_ = c.SetReadDeadline(time.Now().Add(500 * time.Millisecond))
		buf := make([]byte, 64)
		n, _ := c.Read(buf)
		return string(buf[:n])
	}
	_, _ = caller.Write([]byte("hola"))
	if got := read(caller); got != "hola" {
		t.Fatalf("echo through the relay: %q", got)
	}
	_, _ = other.Write([]byte("intruso"))
	if got := read(other); got != "" {
		t.Fatalf("another sender got %q", got)
	}
}
