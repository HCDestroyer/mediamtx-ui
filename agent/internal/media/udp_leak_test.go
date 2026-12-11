package media

import (
	"net"
	"testing"
	"time"
)

func TestMulticastGroupsDoNotLeakBetweenSockets(t *testing.T) {
	ifs, _ := net.Interfaces()
	var ifi *net.Interface
	for i := range ifs {
		if ifs[i].Flags&net.FlagMulticast != 0 && ifs[i].Flags&net.FlagUp != 0 {
			ifi = &ifs[i]
			break
		}
	}
	if ifi == nil {
		t.Skip("no multicast iface")
	}
	a, err := listenMulticast(ifi, &net.UDPAddr{IP: net.ParseIP("239.255.9.1"), Port: 4321})
	if err != nil {
		t.Fatal(err)
	}
	b, err := listenMulticast(ifi, &net.UDPAddr{IP: net.ParseIP("239.255.9.2"), Port: 4321})
	if err != nil {
		t.Fatal(err)
	}
	tx, _ := net.DialUDP("udp4", nil, &net.UDPAddr{IP: net.ParseIP("239.255.9.1"), Port: 4321})
	_ = setMulticast(tx, 1, ifi)
	for i := 0; i < 5; i++ {
		tx.Write([]byte("x"))
	}
	buf := make([]byte, 10)
	cnt := func(c *net.UDPConn) int {
		n := 0
		for {
			c.SetReadDeadline(time.Now().Add(200 * time.Millisecond))
			if _, _, err := c.ReadFromUDP(buf); err != nil {
				return n
			}
			n++
		}
	}
	defer a.Close()
	defer b.Close()
	got, leaked := cnt(a), cnt(b)
	if got != 5 || leaked != 0 {
		t.Fatalf("on %s the joined group got %d of 5 datagrams and the other group got %d (must be 0)", ifi.Name, got, leaked)
	}
}
