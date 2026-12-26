package uplink

import (
	"context"
	"encoding/binary"
	"net"
	"sync"
	"testing"
	"time"
)

// server is the least a receiver does: it registers the links, echoes the keepalives, acknowledges and keeps the data it gets.
type server struct {
	c  *net.UDPConn
	mu sync.Mutex
	// got: how many times each sequence came by each source port.
	got  map[int]map[uint32]int
	mute map[int]bool
}

func newServer(t *testing.T) *server {
	t.Helper()
	c, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	s := &server{c: c, got: map[int]map[uint32]int{}, mute: map[int]bool{}}
	t.Cleanup(func() { c.Close() })
	go func() {
		buf := make([]byte, 2048)
		for {
			n, from, err := c.ReadFromUDP(buf)
			if err != nil {
				return
			}
			s.mu.Lock()
			if s.mute[from.Port] {
				s.mu.Unlock()
				continue
			}
			p := append([]byte{}, buf[:n]...)
			switch kind := binary.BigEndian.Uint16(p); {
			case kind == 0x9200: // the server completes the group's name
				p[0], p[1] = 0x92, 0x01
				copy(p[2+128:], make([]byte, 128))
				p[200] = 7
				c.WriteToUDP(p, from)
			case kind == 0x9201:
				c.WriteToUDP([]byte{0x92, 0x02}, from)
			case kind == 0x9000:
				c.WriteToUDP(p, from)
			case p[0]&0x80 == 0:
				if s.got[from.Port] == nil {
					s.got[from.Port] = map[uint32]int{}
				}
				s.got[from.Port][binary.BigEndian.Uint32(p)]++
				ack := make([]byte, 44) // ten sequences: here the same one
				ack[0] = 0x91
				for i := range 10 {
					copy(ack[4+4*i:], p[:4])
				}
				c.WriteToUDP(ack, from)
			}
			s.mu.Unlock()
		}
	}()
	return s
}

func (s *server) counts() (all map[uint32]int, byPort map[int]int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	all, byPort = map[uint32]int{}, map[int]int{}
	for port, m := range s.got {
		for q, n := range m {
			all[q] += n
			byPort[port] += n
		}
	}
	return all, byPort
}

func plain(ctx context.Context, to *net.UDPAddr) (net.Conn, error) {
	return (&net.Dialer{}).DialContext(ctx, "udp4", to.String())
}

func start(t *testing.T, s *server, mirror bool, paths ...Path) (*Sender, *net.UDPConn) {
	t.Helper()
	u, err := Listen(Config{Server: s.c.LocalAddr().String(), Mirror: mirror})
	if err != nil {
		t.Fatal(err)
	}
	u.SetPaths(paths)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); _ = u.Run(ctx) }()
	t.Cleanup(func() { cancel(); <-done })
	c, err := net.Dial("udp4", u.Addr())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	until(t, "the links", func() bool {
		n, want := 0, 0
		for _, l := range u.Status().Links {
			if l.Use != UseOff {
				want++
			}
			if l.State == StateIdle || l.State == StateLive {
				n++
			}
		}
		return n == want
	})
	hand := make([]byte, 64)
	hand[0] = 0x80
	c.Write(hand)
	return u, c.(*net.UDPConn)
}

func until(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(8 * time.Second); !ok(); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("%s: it did not come", what)
		}
	}
}

func data(seq uint32) []byte {
	p := make([]byte, 1332)
	binary.BigEndian.PutUint32(p, seq)
	return p
}

func send(c *net.UDPConn, from, n uint32) {
	for i := range n {
		c.Write(data(from + i))
		time.Sleep(time.Millisecond)
	}
}

func TestMirrorSendsEverythingByEveryLink(t *testing.T) {
	s := newServer(t)
	_, c := start(t, s, true, Path{ID: "a", Dial: plain}, Path{ID: "b", Dial: plain})
	send(c, 100, 200)
	until(t, "both copies", func() bool {
		all, _ := s.counts()
		n := 0
		for _, k := range all {
			if k == 2 {
				n++
			}
		}
		return n >= 195
	})
}

func TestTheReserveWaitsAndALinkComesAndGoes(t *testing.T) {
	s := newServer(t)
	paths := []Path{{ID: "a", Dial: plain}, {ID: "b", Dial: plain, Use: UseReserve}, {ID: "c", Dial: plain, Use: UseOff}}
	u, c := start(t, s, false, paths...)
	send(c, 0, 100)
	until(t, "the data", func() bool { all, _ := s.counts(); return len(all) == 100 })
	if _, by := s.counts(); len(by) != 1 {
		t.Errorf("the reserve was used without need: %v", by)
	}
	if st := u.Status(); st.Links[2].State != StateOff || !st.Source || st.Links[1].State != StateIdle {
		t.Errorf("%+v", st)
	}
	u.SetPaths(paths[1:2]) // the first one is unplugged: the reserve takes over
	send(c, 100, 100)
	until(t, "the data by the reserve", func() bool { all, _ := s.counts(); return len(all) == 200 })
	if _, by := s.counts(); len(by) != 2 {
		t.Errorf("%v", by)
	}
}

// A link may lose its way up and go on bringing what the server says.
func TestALinkThatOnlyComesDownIsLeft(t *testing.T) {
	s := newServer(t)
	u, c := start(t, s, false, Path{ID: "a", Dial: plain}, Path{ID: "b", Dial: plain})
	for i := range uint32(200) { // faster than one of them answers
		c.Write(data(i))
	}
	until(t, "both links", func() bool { _, by := s.counts(); return len(by) == 2 })
	_, by := s.counts()
	for port := range by {
		s.mu.Lock()
		s.mute[port] = true
		s.mu.Unlock()
		go func() {
			said := append([]byte{0x80, 0x01}, make([]byte, 14)...) // SRT's own keepalive
			for t.Context().Err() == nil {
				if _, err := s.c.WriteToUDP(said, &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: port}); err != nil {
					return
				}
				time.Sleep(10 * time.Millisecond)
			}
		}()
		break
	}
	until(t, "the silence", func() bool {
		for _, l := range u.Status().Links {
			if l.State == StateSilent || l.State == StateConnecting {
				return true
			}
		}
		return false
	})
	send(c, 1000, 100)
	until(t, "everything by the other", func() bool {
		all, _ := s.counts()
		for q := uint32(1000); q < 1100; q++ {
			if all[q] == 0 {
				return false
			}
		}
		return true
	})
}

func TestASecondProgramWaitsItsTurn(t *testing.T) {
	s := newServer(t)
	u, c := start(t, s, false, Path{ID: "a", Dial: plain})
	send(c, 0, 20)
	other, err := net.Dial("udp4", u.Addr())
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	hand := make([]byte, 64)
	hand[0] = 0x80
	other.Write(hand)
	other.Write(data(5000))
	send(c, 20, 20)
	until(t, "the first one's", func() bool { all, _ := s.counts(); return len(all) == 40 })
	if all, _ := s.counts(); all[5000] != 0 {
		t.Error("two programs at once would mix their streams")
	}
}

func TestVirtualNamesAreTold(t *testing.T) {
	for _, n := range []string{"docker0", "veth12ab", "vEthernet (WSL)", "wg0", "tailscale0", "VirtualBox Host-Only Ethernet Adapter"} {
		if !virtualName(n) {
			t.Errorf("%s", n)
		}
	}
	for _, n := range []string{"eth0", "enp3s0", "Wi-Fi", "Ethernet", "wlan0", "wwan0", "usb0"} {
		if virtualName(n) {
			t.Errorf("%s is a real one", n)
		}
	}
}
