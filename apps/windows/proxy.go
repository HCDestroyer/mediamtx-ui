package main

import (
	"errors"
	"fmt"
	"hash/fnv"
	"html"
	"log"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strings"
	"sync"
)

// Servers opens each Nodo server through the app's local address, under a name of its own:
// http://s<hash>.localhost:<port>. The window then sees the server at that address: the app's own copy of Nodo TV
// (/tv/) and its /play/ (FFmpeg's copy of the channel) are on the same address as the server's device API, so the
// window plays without cross-site or local-network rules, and each server keeps its own saved data (its device token,
// favourites) because each has its own name. Chromium sends every *.localhost name to this computer.
type Servers struct {
	log    *log.Logger
	player *Player
	port   int // the local port, shared by every name

	mu    sync.Mutex
	local map[string]*proxied // by local host name (s1a2b3c4d.localhost)
}

type proxied struct {
	base   *url.URL // http://10.0.0.1:8080
	host   string   // s1a2b3c4d.localhost
	origin string   // http://s1a2b3c4d.localhost:47390
	proxy  http.Handler
}

// hostFor gives a server the same local name every time, so its saved data survives a restart of the app.
func hostFor(base string) string {
	h := fnv.New32a()
	_, _ = h.Write([]byte(strings.ToLower(base)))
	return fmt.Sprintf("s%08x.localhost", h.Sum32())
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

// Open finds (or makes) the local name of a server and returns its local address.
func (s *Servers) Open(raw string) (string, error) {
	base, err := normalizeBase(raw)
	if err != nil {
		s.log.Printf("server %q: %v", raw, err)
		return "", err
	}
	host := hostFor(base.String())
	s.mu.Lock()
	defer s.mu.Unlock()
	if p, ok := s.local[host]; ok {
		return p.origin, nil
	}
	p := &proxied{base: base, host: host, origin: fmt.Sprintf("http://%s:%d", host, s.port)}
	p.proxy = s.reverseProxy(p)
	s.local[host] = p
	s.log.Printf("server %s opens at %s", base, p.origin)
	return p.origin, nil
}

// find gives the server behind a request's Host ("s1a2b3c4d.localhost:47390"), nil when it is none of the app's.
func (s *Servers) find(hostport string) *proxied {
	host, port, err := net.SplitHostPort(hostport)
	if err != nil || port != fmt.Sprint(s.port) {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.local[strings.ToLower(host)]
}

func (s *Servers) reverseProxy(p *proxied) http.Handler {
	forwarded := strings.TrimPrefix(p.origin, "http://")
	return &httputil.ReverseProxy{
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.SetURL(p.base)
			pr.Out.Host = p.base.Host // the server may sit behind a name-based web server
			// The server writes its absolute addresses (channels, events) with these, so they come back here.
			pr.Out.Header.Set("X-Forwarded-Host", forwarded)
			pr.Out.Header.Set("X-Forwarded-Proto", "http")
		},
		// «Otro servidor» runs on the launcher's name and asks a server of the apps' list through its own: that one
		// answer may be read there, and only there.
		ModifyResponse: func(res *http.Response) error {
			if launcher := s.launcher(); res.Request.Header.Get("Origin") == launcher {
				res.Header.Set("Access-Control-Allow-Origin", launcher)
				res.Header.Add("Vary", "Origin")
			}
			return nil
		},
		FlushInterval: -1, // events and live streams go through as they come
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			s.log.Printf("server %s: %s %s: %v", p.base, r.Method, r.URL.Path, err)
			if r.Method == http.MethodGet && strings.Contains(r.Header.Get("Accept"), "text/html") {
				unreachablePage(w, p.base.Host, s.launcher())
				return
			}
			http.Error(w, "server unreachable", http.StatusBadGateway)
		},
	}
}

// serve answers a request to one of the servers' names: the app's Nodo TV, the app's player, or the server itself.
func (s *Servers) serve(p *proxied, w http.ResponseWriter, r *http.Request) {
	switch {
	case strings.HasPrefix(r.URL.Path, "/play/"):
		s.player.ServeHTTP(w, r)
	case serveTV(w, r):
	default:
		p.proxy.ServeHTTP(w, r)
	}
}

func (s *Servers) launcher() string { return fmt.Sprintf("http://%s:%d", launcherHost, s.port) }

// unreachablePage is what the window shows when the server does not answer: it tries again by itself every few
// seconds, and Back or «Cambiar servidor» goes to the launcher's list of servers.
func unreachablePage(w http.ResponseWriter, host, launcher string) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusBadGateway)
	fmt.Fprintf(w, unreachableHTML, html.EscapeString(host), html.EscapeString(launcher+"/?cambiar=1"))
}

const unreachableHTML = `<!DOCTYPE html><html lang="es"><head><meta charset="utf-8"><title>Nodo Play</title><style>
body{margin:0;min-height:100vh;display:flex;align-items:center;justify-content:center;background:#0f1115;color:#f2f4f7;
font:18px/1.5 "Segoe UI",system-ui,sans-serif;text-align:center}
main{max-width:34em;padding:2em}h1{font-size:1.6em;margin:0 0 .4em}p{color:#aab1bd;margin:.3em 0}
b{color:#f2f4f7}.row{display:flex;flex-wrap:wrap;gap:.8em;justify-content:center;margin-top:1.6em}
a{display:inline-block;padding:.7em 1.6em;border-radius:999px;background:#262b33;color:#f2f4f7;text-decoration:none;
font-weight:600}a:first-child{background:#b5f23d;color:#0f1115}a:focus{outline:3px solid #fff;outline-offset:3px}
</style></head><body><main><h1>No hay conexión con el servidor</h1>
<p><b>%[1]s</b> no responde. Revise que la PC tenga red y que la dirección sea la correcta.</p>
<p id="t">Se vuelve a intentar en 10 s.</p>
<div class="row"><a href="" id="again">Reintentar</a><a href="%[2]s" id="change">Cambiar servidor</a></div></main>
<script>
var n = 10, t = document.getElementById("t");
setInterval(function () { n--; if (n <= 0) location.reload(); else t.textContent = "Se vuelve a intentar en " + n + " s."; }, 1000);
document.getElementById("again").focus();
document.addEventListener("keydown", function (e) {
  if (e.key === "Escape" || e.key === "Backspace" || e.key === "BrowserBack") { e.preventDefault(); location.href = document.getElementById("change").href; }
  if (e.key === "ArrowLeft" || e.key === "ArrowRight") { e.preventDefault(); (document.activeElement.id === "again" ? document.getElementById("change") : document.getElementById("again")).focus(); }
});
</script></body></html>`

// BaseOf gives the server behind a local address ("" when it is not one of the app's).
func (s *Servers) BaseOf(origin string) string {
	u, err := url.Parse(strings.TrimRight(origin, "/"))
	if err != nil {
		return ""
	}
	if p := s.find(u.Host); p != nil {
		return p.base.String()
	}
	return ""
}

// Upstream turns an address on one of the servers' local names into the server's own, for FFmpeg. Addresses that
// are not the app's (another site's, a file) are refused, so a page cannot make FFmpeg read anything else.
func (s *Servers) Upstream(raw string) (string, bool) {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "http" {
		return "", false
	}
	p := s.find(u.Host)
	if p == nil {
		return "", false
	}
	out := *u
	out.Scheme, out.Host = p.base.Scheme, p.base.Host
	return out.String(), true
}
