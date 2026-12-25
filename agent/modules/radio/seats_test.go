package radio

import (
	"bufio"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestCrowded(t *testing.T) {
	for _, c := range []struct {
		mine, live, places int64
		want               bool
	}{
		{7, 9, 10, false}, // a household gets the last place
		{8, 8, 10, true},
		{8, 8, 5000, false},
		{37, 37, 50, false}, // a hotel alone in a small station
		{38, 38, 50, true},
		{11, 49, 50, false}, // or with others there: under a quarter, up to the last place
		{249, 999, 1000, false},
		{749, 749, 1000, false},
		{750, 750, 1000, true},
		{4, 4, 5, false}, // too small to share out
	} {
		if got := crowded(c.mine, c.live, c.places); got != c.want {
			t.Errorf("%d of %d taken, of %d: %v", c.mine, c.live, c.places, got)
		}
	}
}

func TestListenerKey(t *testing.T) {
	a, b := net.Pipe()
	defer a.Close()
	defer b.Close()
	for _, c := range []struct{ peer, xff, want string }{
		{"127.0.0.1:5", "", ""},
		{"10.0.0.1:5", "", ""}, // a router or a proxy that does not say who is behind
		{"127.0.0.1:5", "203.0.113.9, 198.51.100.7", "198.51.100.7"},
		{"10.0.0.1:5", "203.0.113.9, 198.51.100.7", "198.51.100.7"},
		{"127.0.0.1:5", "2001:db8:1:2:3:4:5:6", "2001:db8:1:2::/64"},
		{"127.0.0.1:5", "127.0.0.1", ""},
		{"127.0.0.1:5", "whatever", ""},
		{"192.0.2.1:5", "203.0.113.9", "192.0.2.1"},
		{"[2001:db8:1:2::9]:5", "", "2001:db8:1:2::/64"},
	} {
		h := http.Header{}
		if c.xff != "" {
			h.Set("X-Forwarded-For", c.xff)
		}
		if got := listenerKey(fakeAddr{a, c.peer}, h); got != c.want {
			t.Errorf("%s, %q: %q, not %q", c.peer, c.xff, got, c.want)
		}
	}
}

// listenFrom asks for a station through a proxy on this machine that says from is who listens, and gives the status.
func listenFrom(t *testing.T, addr, mount, from string) (net.Conn, string) {
	t.Helper()
	c, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	fmt.Fprintf(c, "GET /%s HTTP/1.0\r\nX-Forwarded-For: %s\r\n\r\n", mount, from)
	_ = c.SetReadDeadline(time.Now().Add(5 * time.Second))
	line, err := bufio.NewReader(c).ReadString('\n')
	if err != nil {
		t.Fatal(err)
	}
	return c, strings.TrimSpace(line)
}

func TestOneAddressLeavesPlaces(t *testing.T) {
	s := newSuite(t)
	s.demo() // ten places
	st := s.station("one", Input{ID: "main", Password: "password-1"})
	addr, _ := s.addrs()
	src := startSource(t, addr, "one", "password-1", 3)
	defer src.close()
	waitFor(t, "on the air", func() bool { return s.live("one").OnAir })

	in := func(from string, want int) {
		t.Helper()
		if _, line := listenFrom(t, addr, "one", from); !strings.Contains(line, fmt.Sprint(want)) {
			t.Fatalf("%s: %s, not %d", from, line, want)
		}
	}
	first, line := listenFrom(t, addr, "one", "203.0.113.9")
	if !strings.Contains(line, "200") {
		t.Fatal(line)
	}
	for range seatFloor - 1 {
		in("203.0.113.9", 200)
	}
	in("203.0.113.9", 503)
	in("198.51.100.7, 203.0.113.9", 503) // what it says of itself does not help
	hls := func(from, session string) int {
		req, _ := http.NewRequest(http.MethodGet, "http://"+addr+listenPath(st)+"/hls.m3u8?s="+session, nil)
		req.Header.Set("X-Forwarded-For", from)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = io.Copy(io.Discard, res.Body)
		res.Body.Close()
		return res.StatusCode
	}
	if code := hls("203.0.113.9", "crowd0001"); code != 503 {
		t.Fatalf("the same address with a playlist: %d", code)
	}
	waitFor(t, "another one's playlist", func() bool { return hls("10.0.0.2", "other0001") == 200 })
	if code := hls("10.0.0.2", "other0001"); code != 200 { // now it has a place
		t.Fatalf("its second request: %d", code)
	}
	in("10.0.0.3", 200)
	in("10.0.0.4", 503) // full
	waitFor(t, "ten listeners", func() bool { return s.live("one").Listeners == 10 })

	first.Close()
	waitFor(t, "a place", func() bool { return s.m.srv.live.Load() == 9 })
	in("10.0.0.4", 200)

	s.m.srv.dropHLS(time.Time{})
	s.call("DELETE", "/api/v1/radio/stations/one", nil, nil)
	waitFor(t, "nobody left", func() bool {
		s.m.srv.seatMu.Lock()
		defer s.m.srv.seatMu.Unlock()
		return s.m.srv.live.Load() == 0 && len(s.m.srv.seats) == 0
	})
}

func TestOneAddressLeavesPlacesInAStation(t *testing.T) {
	m := newMount("live", quietLog())
	l := &listener{key: "203.0.113.9"}
	for range 8 {
		if !m.join(&listener{key: l.key}, 0, 10) {
			t.Fatal("no place")
		}
	}
	if m.join(l, 0, 10) || m.follow(l, true, 10) || m.room(l.key, 10) {
		t.Fatal("it took the last places")
	}
	if !m.join(l, 0, 0) || !m.room("10.0.0.2", 10) || !m.room("", 10) {
		t.Fatal("others wait too")
	}
	m.leave(l)
	m.leave(l) // twice is once
	if m.seats[l.key] != 8 {
		t.Fatalf("%d places", m.seats[l.key])
	}
}

func TestWrongPasswordsOfAnIPv6Network(t *testing.T) {
	m := &Module{log: quietLog(), fails: map[string]*authFail{}}
	for i := range failLimit {
		m.failed(fmt.Sprintf("2001:db8:1:2::%x", i+1))
	}
	if !m.banned("2001:db8:1:2:ffff::1") || m.banned("2001:db8:1:3::1") || m.banned("10.0.0.1") {
		t.Fatal("a /64 counts as one address")
	}
	for i := range failMax + 500 {
		m.failed(fmt.Sprintf("10.%d.%d.%d", i>>16, i>>8&255, i&255))
	}
	if len(m.fails) > failMax || !m.banned("2001:db8:1:2::1") {
		t.Fatalf("%d addresses, banned %v", len(m.fails), m.banned("2001:db8:1:2::1"))
	}
}

func TestAnswersThatNeverEnd(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	sent := make(chan int, 64)
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				req, err := bufio.NewReader(c).ReadString('\n')
				if err != nil || strings.Contains(req, "/admin/metadata") {
					return
				}
				line, n := "x-a: b\r\n", 0
				if strings.Contains(req, "/line") {
					line = strings.Repeat("a", 1024)
				} else {
					_, _ = io.WriteString(c, "HTTP/1.0 200 OK\r\n")
				}
				for n < 64<<20 {
					k, err := io.WriteString(c, strings.Repeat(line, 64))
					n += k
					if err != nil {
						break
					}
				}
				select {
				case sent <- n:
				default:
				}
			}()
		}
	}()
	s := newSuite(t)
	st := s.station("live", Input{ID: "far", URL: "http://" + ln.Addr().String() + "/headers", Priority: 1},
		Input{ID: "line", URL: "http://" + ln.Addr().String() + "/line", Priority: 2}, Input{ID: "main", Password: "password-1", Priority: 5})
	addr, _ := s.addrs()
	src := startSource(t, addr, "live", "password-1", 1)
	defer src.close()
	st.Forwards = []Forward{{ID: "out", URL: "http://" + ln.Addr().String() + "/live", Password: "password-2"}}
	if code := s.call("PUT", "/api/v1/radio/stations/live", st, nil); code != 200 {
		t.Fatalf("forward: %d", code)
	}
	for range 3 {
		select {
		case n := <-sent:
			if n >= 64<<20 {
				t.Fatalf("it took %d bytes of headers", n)
			}
		case <-time.After(8 * time.Second):
			t.Fatal("it is still reading headers")
		}
	}
	waitFor(t, "the reasons", func() bool {
		n := 0
		for _, l := range s.links("live") {
			if !l.Connected && strings.Contains(l.Error, errHead.Error()) {
				n++
			}
		}
		return n == 3
	})
}
