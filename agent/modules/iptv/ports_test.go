package iptv

import (
	"errors"
	"net"
	"net/http"
	"strconv"
	"testing"
)

func freePort(t *testing.T) int {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port
}

func TestCleanPorts(t *testing.T) {
	got, err := cleanPorts(":8080", []int{25461, 80, 80})
	if err != nil || len(got) != 2 || got[0] != 80 || got[1] != 25461 {
		t.Fatalf("sorted and unique: %v %v", got, err)
	}
	for _, bad := range [][]int{{0}, {70000}, {8080}} {
		if _, err := cleanPorts(":8080", bad); !errors.Is(err, ErrInvalid) {
			t.Errorf("%v must be refused: %v", bad, err)
		}
	}
	if _, err := cleanPorts("", []int{80}); !errors.Is(err, ErrInvalid) {
		t.Error("extra ports need the main listener")
	}
}

func TestExtraPortsServeAndReportTheTakenOne(t *testing.T) {
	m, _ := newModule(t)
	main, extra := freePort(t), freePort(t)
	taken, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer taken.Close()
	busy := taken.Addr().(*net.TCPAddr).Port

	m.mu.Lock()
	err = m.listen("127.0.0.1:"+strconv.Itoa(main), []int{extra, busy})
	m.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { m.mu.Lock(); _ = m.listen("", nil); m.mu.Unlock() }()

	resp, err := http.Get("http://127.0.0.1:" + strconv.Itoa(extra) + "/player_api.php?username=x&password=y")
	if err != nil {
		t.Fatalf("the extra port must answer: %v", err)
	}
	resp.Body.Close()
	states := m.portStates()
	if len(states) != 3 || !states[0].Main || !states[1].Up || states[2].Up || states[2].Error == "" {
		t.Fatalf("states: %+v", states)
	}
}
