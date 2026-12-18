package iptv

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestBlocksKeepAddressesAndPlayersOut(t *testing.T) {
	if _, err := cleanBlocks(Blocks{IPs: []string{"nope"}}); !errors.Is(err, ErrInvalid) {
		t.Fatal("a bad address is refused")
	}
	if _, err := cleanBlocks(Blocks{Agents: []string{"ab"}}); !errors.Is(err, ErrInvalid) {
		t.Fatal("a too short player is refused")
	}
	b, err := cleanBlocks(Blocks{IPs: []string{" 203.0.113.7 ", "198.51.100.9/24", "203.0.113.7"}, Agents: []string{"TiviMate", "tivimate"}})
	if err != nil || len(b.IPs) != 2 || b.IPs[1] != "198.51.100.0/24" || len(b.Agents) != 1 {
		t.Fatalf("%+v %v", b, err)
	}
	m := &Module{}
	m.blocks.set(b)
	h := m.guard(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(200) }))
	do := func(ip, ua, path string, hdr map[string]string) int {
		r := httptest.NewRequest("GET", "http://tv.example"+path, nil)
		r.RemoteAddr = ip + ":5000"
		r.Header.Set("User-Agent", ua)
		for k, v := range hdr {
			r.Header.Set(k, v)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code
	}
	if do("203.0.113.7", "VLC", "/get.php", nil) != 403 || do("198.51.100.200", "VLC", "/player_api.php", nil) != 403 {
		t.Fatal("blocked addresses")
	}
	if do("192.0.2.1", "TiviMate/4.7 (Android)", "/get.php", nil) != 403 {
		t.Fatal("blocked player")
	}
	if do("192.0.2.1", "IPTV Smarters", "/get.php", nil) != 200 {
		t.Fatal("others pass")
	}
	if do("203.0.113.7", "VLC", "/integracion/v1/x", nil) != 200 {
		t.Fatal("Argos's path is never blocked here")
	}
	// Behind a proxy on the LAN, the client in X-Forwarded-For counts; from outside the header is not trusted.
	if do("10.0.0.2", "VLC", "/get.php", map[string]string{"X-Forwarded-For": "203.0.113.7"}) != 403 {
		t.Fatal("client behind the proxy")
	}
	if do("192.0.2.1", "VLC", "/get.php", map[string]string{"X-Forwarded-For": "10.9.9.9"}) != 200 {
		t.Fatal("an outside peer cannot pick its address")
	}
	hits := m.blocks.report()
	if len(hits) != 3 || hits[0].Rule != "203.0.113.7" || hits[0].Hits != 2 {
		t.Fatalf("%+v", hits)
	}
	m.blocks.set(Blocks{IPs: []string{"203.0.113.7"}})
	if len(m.blocks.report()) != 1 {
		t.Fatal("a removed rule forgets its hits")
	}
}
