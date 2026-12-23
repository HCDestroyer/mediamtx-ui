package main

import (
	"errors"
	"fmt"
	"hash/fnv"
	"log"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strings"
	"sync"
	"time"
)

// Servers opens each Nodo server through a proxy on this computer, one fixed port per server. The window then sees
// the server at http://127.0.0.1:<port>: the app's own /play/ (FFmpeg's copy of the channel) is on the same address
// as the server's pages, so the window plays it without cross-site or local-network rules, and each server keeps its
// own saved data (its device token, favourites) because each has its own address.
type Servers struct {
	log    *log.Logger
	player *Player

	mu    sync.Mutex
	local map[string]*proxied // by server base URL
}

type proxied struct {
	base   *url.URL // http://10.0.0.1:8080
	origin string   // http://127.0.0.1:47512
}

const (
	firstPort = 47400
	portSpan  = 500
)

// portFor gives a server the same port every time, so its saved data survives a restart of the app.
func portFor(base string) int {
	h := fnv.New32a()
	_, _ = h.Write([]byte(strings.ToLower(base)))
	return firstPort + int(h.Sum32()%portSpan)
}

// normalizeBase accepts "10.0.0.1:8080", "nodo.example" or a full URL, and gives scheme://host[:port].
func normalizeBase(s string) (*url.URL, error) {
	s = strings.TrimRight(strings.TrimSpace(s), "/")
	if s == "" {
		return nil, errors.New("empty server address")
	}
	if !strings.Contains(s, "://") {
		s = "http://" + s
	}
	u, err := url.Parse(s)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || (u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.User != nil {
		return nil, errors.New("invalid server address")
	}
	return &url.URL{Scheme: u.Scheme, Host: u.Host}, nil
}

// Open starts (or finds) the proxy of a server and returns its local address.
func (s *Servers) Open(raw string) (string, error) {
	base, err := normalizeBase(raw)
	if err != nil {
		return "", err
	}
	key := base.String()
	s.mu.Lock()
	defer s.mu.Unlock()
	if p, ok := s.local[key]; ok {
		return p.origin, nil
	}
	start := portFor(key)
	var ln net.Listener
	for i := 0; i < 20; i++ {
		if ln, err = net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", start+i)); err == nil {
			break
		}
	}
	if ln == nil {
		return "", fmt.Errorf("no free local port for %s: %w", key, err)
	}
	p := &proxied{base: base, origin: "http://" + ln.Addr().String()}
	s.local[key] = p
	srv := &http.Server{Handler: s.handler(p), ReadHeaderTimeout: 10 * time.Second}
	go func() { s.log.Printf("proxy %s -> %s ended: %v", p.origin, key, srv.Serve(ln)) }()
	s.log.Printf("proxy %s -> %s", p.origin, key)
	return p.origin, nil
}

func (s *Servers) handler(p *proxied) http.Handler {
	host := strings.TrimPrefix(p.origin, "http://")
	rp := &httputil.ReverseProxy{
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.SetURL(p.base)
			pr.Out.Host = p.base.Host // the server may sit behind a name-based web server
			// The server writes its absolute addresses (channels, events) with these, so they come back here.
			pr.Out.Header.Set("X-Forwarded-Host", host)
			pr.Out.Header.Set("X-Forwarded-Proto", "http")
		},
		FlushInterval: -1, // events and live streams go through as they come
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			s.log.Printf("proxy %s %s: %v", r.Method, r.URL.Path, err)
			http.Error(w, "server unreachable", http.StatusBadGateway)
		},
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/play/") {
			s.player.ServeHTTP(w, r)
			return
		}
		rp.ServeHTTP(w, r)
	})
}

// BaseOf gives the server behind a local address ("" when it is not one of the app's).
func (s *Servers) BaseOf(origin string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, p := range s.local {
		if p.origin == strings.TrimRight(origin, "/") {
			return p.base.String()
		}
	}
	return ""
}

// Upstream turns an address on one of the proxies into the server's own, for FFmpeg. Addresses that are not the
// app's (another site's, a file) are refused, so a page cannot make FFmpeg read anything else.
func (s *Servers) Upstream(raw string) (string, bool) {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "http" {
		return "", false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, p := range s.local {
		if "http://"+u.Host == p.origin {
			out := *u
			out.Scheme, out.Host = p.base.Scheme, p.base.Host
			return out.String(), true
		}
	}
	return "", false
}
