package multicast

import (
	"context"
	"errors"
	"net"
	"testing"
	"time"

	"nodo/agent/internal/ts"
)

type fakeConn struct {
	grams [][]byte
	from  *net.UDPAddr
}

func (f *fakeConn) ReadFromUDP(b []byte) (int, *net.UDPAddr, error) {
	if len(f.grams) == 0 {
		return 0, nil, errors.New("closed")
	}
	g := f.grams[0]
	f.grams = f.grams[1:]
	return copy(b, g), f.from, nil
}

func psiPackets(pid uint16, sec []byte) []byte {
	var cc byte
	var out []byte
	for _, p := range ts.SectionPackets(pid, sec, &cc) {
		out = append(out, p...)
	}
	return out
}

func TestCheckCountsATestGroup(t *testing.T) {
	var cc byte
	now := time.Now()
	gram := func(seqs ...uint64) []byte {
		var b []byte
		for _, s := range seqs {
			b = append(b, testPacket(s, now, &cc)...)
		}
		return b
	}
	first := gram(0, 1, 2, 3, 4, 5, 6)
	cc = (cc + 3) & 0x0F // the sender numbered the three packets that get lost
	conn := &fakeConn{from: &net.UDPAddr{IP: net.IPv4(10, 0, 0, 2), Port: 40000}, grams: [][]byte{
		psiPackets(ts.PIDSDT, ts.BuildSDT(1, 1, testServiceID, "headend", testName)),
		psiPackets(ts.PIDNIT, ts.BuildNIT(1, "Nodo", 1, 1, testServiceID, 1, 42)),
		first,
		gram(10, 11, 12), // 7, 8 and 9 lost
	}}
	res := listen(context.Background(), conn, "239.10.0.254:1234", "eth1")
	if res.Datagrams != 4 || res.Packets != 12 {
		t.Fatalf("datagrams %d packets %d", res.Datagrams, res.Packets)
	}
	if res.Test == nil || res.Test.Received != 10 || res.Test.Lost != 3 || res.Test.LossPct != 23.07 {
		t.Fatalf("test %+v", res.Test)
	}
	if res.Service != testName || res.Provider != "headend" || res.LCN != 42 {
		t.Fatalf("service %q provider %q lcn %d", res.Service, res.Provider, res.LCN)
	}
	if len(res.Sources) != 1 || res.Sources[0] != "10.0.0.2" || res.FirstMs < 0 || res.RTP {
		t.Fatalf("%+v", res)
	}
	if res.CCErrors == 0 {
		t.Fatal("the gap in the data PID is a continuity error too")
	}
}

func TestCheckReadsRTPAndReportsSilence(t *testing.T) {
	var cc byte
	rtp := append([]byte{0x80, 33, 0, 1, 0, 0, 0, 0, 1, 2, 3, 4}, testPacket(0, time.Now(), &cc)...)
	res := listen(context.Background(), &fakeConn{grams: [][]byte{rtp}}, "239.1.1.1:5000", "")
	if !res.RTP || res.Test == nil || res.Test.Received != 1 {
		t.Fatalf("%+v", res)
	}
	res = listen(context.Background(), &fakeConn{}, "239.1.1.1:5000", "")
	if res.FirstMs != -1 || res.Packets != 0 || res.Test != nil || res.Sources == nil {
		t.Fatalf("silence: %+v", res)
	}
}

func TestTestGroupChecks(t *testing.T) {
	m, _ := newPlan(t, map[string][]string{"dos": {"udp://239.10.0.254:1234"}})
	if g := m.plan.suggestedTestGroup(); g != "239.10.0.254:1234" {
		t.Fatalf("suggested %s", g)
	}
	if _, err := m.startTest(TestRequest{}); !errors.Is(err, ErrTaken) {
		t.Fatalf("a group a service sends to was accepted: %v", err)
	}
	if _, err := m.startTest(TestRequest{Group: "10.0.0.1:1234"}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("unicast accepted: %v", err)
	}
	if _, err := m.startTest(TestRequest{Group: "239.10.0.253:1234", Kbps: 90000}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("rate accepted: %v", err)
	}
	if _, err := m.check(context.Background(), CheckRequest{Group: "239.10.0.1:1234", Seconds: 99}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("long listen accepted: %v", err)
	}
	m.plan.Range = "239.20.0.0/23"
	if g := m.plan.suggestedTestGroup(); g != "239.20.1.254:1234" {
		t.Fatalf("suggested %s", g)
	}
}
