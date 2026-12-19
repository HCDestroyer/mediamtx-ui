package iptv

import (
	"errors"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
)

func TestListKeyPlaysInPlaceOfThePassword(t *testing.T) {
	m, _ := newModule(t)
	sub := seed(t, m, 1)
	key, err := m.store.ListKey(sub.ID, false)
	if err != nil || !strings.HasPrefix(key, listKeyPrefix) || len(key) < 20 {
		t.Fatalf("key: %q %v", key, err)
	}
	if again, _ := m.store.ListKey(sub.ID, false); again != key {
		t.Fatal("the key stays until rotated")
	}
	if _, err := m.store.Login(sub.Username, key); err != nil {
		t.Fatalf("the key logs in: %v", err)
	}
	if _, err := m.store.Login(sub.Username, key+"x"); !errors.Is(err, ErrBadLogin) {
		t.Fatalf("a wrong key: %v", err)
	}
	fresh, _ := m.store.ListKey(sub.ID, true)
	if fresh == key {
		t.Fatal("rotate makes a new key")
	}
	if _, err := m.store.Login(sub.Username, key); !errors.Is(err, ErrBadLogin) {
		t.Fatalf("the old key must stop working at once: %v", err)
	}

	m.mu.Lock()
	m.cfg.Listen = ":8080"
	m.mu.Unlock()
	req := httptest.NewRequest("GET", "http://panel.example:9990/api/v1/iptv/subscribers/"+strconv.FormatInt(sub.ID, 10)+"/lists/file", nil)
	req.SetPathValue("id", strconv.FormatInt(sub.ID, 10))
	rec := httptest.NewRecorder()
	m.getListFile(rec, req)
	body := rec.Body.String()
	if rec.Code != 200 || !strings.Contains(body, "http://panel.example:8080/live/"+sub.Username+"/"+fresh+"/") || !strings.Contains(body, "#EXTINF:-1 tvg-id=") {
		t.Fatalf("file: %d\n%s", rec.Code, body)
	}
	links := m.listLinks(req, sub, fresh)
	if !strings.HasPrefix(links.M3UPlus, "http://panel.example:8080/get.php?username=") || !strings.Contains(links.EPG, "xmltv.php") {
		t.Fatalf("links: %+v", links)
	}
}

func TestLinksFollowTheWayThePlayerCame(t *testing.T) {
	// Straight in, or through a DST-NAT: the Host header is the public address.
	r := httptest.NewRequest("GET", "http://203.0.113.5:25461/get.php", nil)
	if got := publicOrigin(r); got != "http://203.0.113.5:25461" {
		t.Fatalf("direct/NAT: %s", got)
	}
	// Behind Nginx Proxy Manager: https on the usual port, the proxy's host.
	r = httptest.NewRequest("GET", "http://10.0.0.1:8080/get.php", nil)
	r.Header.Set("X-Forwarded-Proto", "https")
	r.Header.Set("X-Forwarded-Host", "tv.example")
	if got := publicOrigin(r); got != "https://tv.example" {
		t.Fatalf("proxy: %s", got)
	}
	r.Header.Set("X-Forwarded-Host", "tv.example:8443")
	if got := publicOrigin(r); got != "https://tv.example:8443" {
		t.Fatalf("proxy with port: %s", got)
	}
	r.Header.Set("X-Forwarded-Host", "evil.example/path")
	if got := publicOrigin(r); got != "https://10.0.0.1:8080" {
		t.Fatalf("a forwarded host with a path is ignored: %s", got)
	}
}

func TestListsUseThePublicAddresses(t *testing.T) {
	m, _ := newModule(t)
	sub := seed(t, m, 1)
	if _, err := cleanPublicURLs([]string{"ftp://x"}); !errors.Is(err, ErrInvalid) {
		t.Fatal("only http(s)")
	}
	if _, err := cleanPublicURLs([]string{"https://tv.example/path"}); !errors.Is(err, ErrInvalid) {
		t.Fatal("no path")
	}
	urls, _ := cleanPublicURLs([]string{"https://tv.example/", "http://203.0.113.5:25461"})
	m.mu.Lock() // the module is running: its outbox reads the configuration
	m.cfg.Listen, m.cfg.PublicURLs = ":8080", urls
	m.mu.Unlock()
	key, _ := m.store.ListKey(sub.ID, false)
	r := httptest.NewRequest("GET", "http://10.0.0.1:9990/x", nil)
	l := m.listLinks(r, sub, key)
	if l.Server != "https://tv.example" || len(l.Origins) != 3 || l.Origins[2] != "http://10.0.0.1:8080" {
		t.Fatalf("links: %+v", l)
	}
	r = httptest.NewRequest("GET", "http://10.0.0.1:9990/x?origin=1", nil)
	if l := m.listLinks(r, sub, key); !strings.HasPrefix(l.M3UPlus, "http://203.0.113.5:25461/get.php") {
		t.Fatalf("chosen origin: %+v", l)
	}
}
