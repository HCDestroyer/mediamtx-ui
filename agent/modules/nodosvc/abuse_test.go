package nodosvc

import (
	"fmt"
	"math"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestClientIPBehindProxy(t *testing.T) {
	for _, c := range []struct {
		remote string
		xff    []string
		want   string
	}{
		{"127.0.0.1:5000", []string{"203.0.113.7"}, "203.0.113.7"},
		{"10.0.0.1:5000", []string{"203.0.113.7"}, "203.0.113.7"},                  // the proxy on another machine
		{"127.0.0.1:5000", []string{"198.51.100.1, 203.0.113.7"}, "203.0.113.7"},   // the first hop is the client's claim
		{"127.0.0.1:5000", []string{"198.51.100.1", "203.0.113.7"}, "203.0.113.7"}, // also as a header of its own
		{"127.0.0.1:5000", []string{"2001:db8:1:2:3:4:5:6"}, "2001:db8:1:2::/64"},
		{"[2001:db8:1:2::9]:5000", nil, "2001:db8:1:2::/64"},
		{"127.0.0.1:5000", []string{strings.Repeat("x", 5000)}, "127.0.0.1"},
		{"10.0.0.1:5000", nil, "10.0.0.1"},
		{"203.0.113.9:5000", []string{"198.51.100.1"}, "203.0.113.9"}, // not a proxy of ours
	} {
		r := httptest.NewRequest("GET", "/", nil)
		r.RemoteAddr = c.remote
		for _, x := range c.xff {
			r.Header.Add("X-Forwarded-For", x)
		}
		if got := clientIP(r); got != c.want {
			t.Errorf("clientIP(%s, %.40q) = %s, want %s", c.remote, c.xff, got, c.want)
		}
	}
}

func TestACrowdOfAddressesFreesNobody(t *testing.T) {
	now := time.Unix(1797650000, 0)
	m := &Module{rate: map[string]*window{}}
	for range failuresPerMinute + 1 {
		m.hit("ip:203.0.113.7", failuresPerMinute, now)
	}
	for i := range 3 * maxRate {
		now = now.Add(time.Millisecond / 2) // half a minute in all
		m.hit(fmt.Sprintf("ip:crowd-%d", i), failuresPerMinute, now)
		if len(m.rate) > maxRate {
			t.Fatalf("%d addresses kept", len(m.rate))
		}
	}
	if ok, wait := m.hit("ip:203.0.113.7", failuresPerMinute, now); ok || wait <= 0 {
		t.Fatal("the crowd set free the address being held back")
	}
	if ok, _ := m.hit(licenseRate+"a", licensePerMinute, now); !ok || m.rate[licenseRate+"a"] == nil {
		t.Fatal("a license lost its count")
	}
}

func (s *svc) usage() []Usage {
	s.t.Helper()
	var use []Usage
	s.admin("GET", "/usage?days=400", nil, &use)
	return use
}

func TestOnlyAuthorizedServersCountAsUse(t *testing.T) {
	s := newSvc(t, t.TempDir())
	s.admin("POST", "/catalog", map[string]any{"id": "tv1", "name": "TV Uno", "server": "http://tv.example"}, nil)
	var lic licenseView
	s.admin("POST", "/licenses", map[string]any{"client": "Cable Norte"}, &lic)
	check := func(nodo string, servers ...map[string]any) {
		t.Helper()
		if code, _ := s.ask(lic.Key, "/api/v1/relay/check", nodo, map[string]any{"servers": servers}); code != 200 {
			t.Fatalf("check: %d", code)
		}
	}
	made := []map[string]any{}
	for i := range 40 {
		made = append(made, map[string]any{"id": fmt.Sprintf("made-up-%d", i), "bytes": 5, "sessions": 1})
	}
	check(nodoA, made...)
	if use := s.usage(); len(use) != 0 {
		t.Fatalf("made up servers counted: %+v", use)
	}
	// The same server twice is one report, and no number is past a day's possible use.
	s.ask(lic.Key, "/api/v1/relay/authorize", nodoA, map[string]any{"id": "tv1"})
	huge := map[string]any{"id": "tv1", "bytes": int64(math.MaxInt64), "sessions": int64(math.MaxInt64)}
	check(nodoA, map[string]any{"id": "tv1", "bytes": 5, "sessions": 1}, huge)
	if use := s.usage(); len(use) != 1 || use[0].Bytes != 5 || use[0].Sessions != 1 {
		t.Fatalf("a server twice: %+v", use)
	}
	for range 3 {
		check(nodoA, huge)
	}
	if use := s.usage(); len(use) != 1 || use[0].Bytes != maxDayBytes || use[0].Sessions != maxDaySessions {
		t.Fatalf("huge numbers: %+v", use)
	}
	// An expired license: what its Nodo used while it was authorized counts, another Nodo's is made up.
	s.admin("PUT", "/licenses/"+lic.ID, map[string]any{"client": "Cable Norte", "suspended": true}, nil)
	s.now = s.now.Add(24 * time.Hour)
	check(nodoA, map[string]any{"id": "tv1", "bytes": 7, "sessions": 1})
	check(nodoB, map[string]any{"id": "tv1", "bytes": 7, "sessions": 1})
	if use := s.usage(); len(use) != 2 || use[0].Bytes != 7 || use[0].Nodo != nodoA {
		t.Fatalf("suspended: %+v", use)
	}
}

func TestUseAndNodoOfALicenseHaveAnEnd(t *testing.T) {
	s := newSvc(t, t.TempDir())
	s.admin("POST", "/catalog", map[string]any{"id": "tv1", "name": "TV Uno", "server": "http://tv.example"}, nil)
	var lic licenseView
	s.admin("POST", "/licenses", map[string]any{"client": "Cable Norte"}, &lic)
	day := s.now.AddDate(0, 0, -2).Format("2006-01-02")
	s.m.mu.Lock()
	s.m.st.Usage = append(s.m.st.Usage, Usage{Day: day, License: "other", Nodo: nodoB, Server: "tv1", Bytes: 1})
	for i := range maxUsage {
		s.m.st.Usage = append(s.m.st.Usage, Usage{Day: day, License: lic.ID, Nodo: fmt.Sprintf("%032x", i), Server: "tv1", Bytes: 1})
	}
	for i := range maxSeen {
		s.m.st.Seen = append(s.m.st.Seen, Seen{License: lic.ID, Nodo: fmt.Sprintf("%032x", i)})
	}
	s.m.mu.Unlock()
	known := fmt.Sprintf("%032x", 3)
	if _, a := s.ask(lic.Key, "/api/v1/relay/check", known, map[string]any{"servers": []map[string]any{{"id": "tv1", "bytes": 9}}}); a["servers"] == nil {
		t.Fatalf("check: %v", a)
	}
	use := s.m.st.Usage
	if len(use) != maxUsage+1 || use[0].License != "other" || use[1].Nodo != fmt.Sprintf("%032x", 1) || use[len(use)-1].Bytes != 9 {
		t.Fatalf("%d rows, first %+v, last %+v", len(use), use[:2], use[len(use)-1])
	}
	if _, a := s.ask(lic.Key, "/api/v1/relay/authorize", nodoA, map[string]any{"id": "tv1"}); a["code"] != "limite_nodos" {
		t.Fatalf("one Nodo too many: %v", a)
	}
}

func TestNodoUseIsWrittenOnCloseAtTheLatest(t *testing.T) {
	dir := t.TempDir()
	s := newSvc(t, dir)
	s.admin("POST", "/catalog", map[string]any{"id": "tv1", "name": "TV Uno", "server": "http://tv.example"}, nil)
	var lic licenseView
	s.admin("POST", "/licenses", map[string]any{"client": "Cable Norte"}, &lic)
	s.ask(lic.Key, "/api/v1/relay/authorize", nodoA, map[string]any{"id": "tv1"})
	file := func() string {
		b, err := os.ReadFile(filepath.Join(dir, stateFile))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	if !strings.Contains(file(), nodoA) || !strings.Contains(file(), `"tv1": `) {
		t.Fatal("an authorization waits to be written")
	}
	s.ask(lic.Key, "/api/v1/relay/check", nodoA, map[string]any{"servers": []map[string]any{{"id": "tv1", "bytes": 4242}}})
	if strings.Contains(file(), "4242") {
		t.Fatal("a check writes the whole state")
	}
	s.m.Close()
	if !strings.Contains(file(), "4242") {
		t.Fatal("the use was lost on close")
	}
}
