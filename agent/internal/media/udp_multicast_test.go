//go:build linux

package media

import (
	"net"
	"testing"
	"time"
)

// A multicast input joins by interface index, so it must receive on an interface even when it is picked by name.
func TestMulticastJoinByInterfaceIndex(t *testing.T) {
	ifaces, _ := net.Interfaces()
	var ifi *net.Interface
	for i := range ifaces {
		f := ifaces[i]
		if f.Flags&net.FlagUp != 0 && f.Flags&net.FlagMulticast != 0 {
			if addrs, _ := f.Addrs(); len(addrs) > 0 {
				ifi = &f
				break
			}
		}
	}
	if ifi == nil {
		t.Skip("no multicast-capable interface here")
	}
	group := &net.UDPAddr{IP: net.IPv4(239, 255, 77, 7), Port: 47123}
	rx, err := listenMulticast(ifi, group)
	if err != nil {
		t.Fatal(err)
	}
	defer rx.Close()
	tx, err := net.DialUDP("udp4", nil, group)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Close()
	if err := setMulticast(tx, 1, ifi); err != nil {
		t.Fatal(err)
	}
	// the sender uses the same interface, and loopback of multicast is on by default
	rx.SetReadDeadline(time.Now().Add(3 * time.Second))
	go func() {
		for i := 0; i < 10; i++ {
			tx.Write([]byte("hello"))
			time.Sleep(50 * time.Millisecond)
		}
	}()
	buf := make([]byte, 64)
	n, _, err := rx.ReadFromUDP(buf)
	if err != nil || string(buf[:n]) != "hello" {
		t.Fatalf("got %q, %v", buf[:n], err)
	}
}
