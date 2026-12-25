package booth

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"time"

	"nodo/radioenc/capture"
	"nodo/radioenc/engine"
	"nodo/radioenc/wg"
)

const (
	cookieName  = "nodo_booth"
	sessionLife = 30 * 24 * time.Hour
	probeSpeed  = 3 * time.Second
	loginFails  = 5 // wrong passwords from one address before it waits loginWait
	loginWait   = time.Minute
	loginQueue  = 5 * time.Second
)

// Server is the booth's local API and its interface. In the window it takes only the window (a one-time key in
// the first address, then a cookie, and only on 127.0.0.1); in the cloud booth it asks for the password.
type Server struct {
	b     *Booth
	ui    fs.FS
	cloud bool
	phone bool   // the remote control: paired phones only
	key   string // the window's key

	mu       sync.Mutex
	sessions map[string]session
	fails    map[string][]time.Time
	hashing  chan struct{} // one password checked at a time: each takes a while of processor, which the mixer needs
}

// NewWindowServer serves the window; Enter is the first address the window opens.
func NewWindowServer(b *Booth, ui fs.FS) *Server {
	return &Server{b: b, ui: ui, key: randomHex(32), sessions: map[string]session{}, fails: map[string][]time.Time{}}
}

// NewCloudServer serves the cloud booth, behind its password.
func NewCloudServer(b *Booth, ui fs.FS) *Server {
	b.setCloud()
	return &Server{b: b, ui: ui, cloud: true, sessions: map[string]session{}, fails: map[string][]time.Time{}, hashing: make(chan struct{}, 1)}
}

// newRemoteServer serves the phones of the remote control, each with its token.
func newRemoteServer(b *Booth, ui fs.FS) *Server {
	return &Server{b: b, ui: ui, phone: true}
}

// Enter is the window's first address on a server listening at addr.
func (s *Server) Enter(addr string) string { return "http://" + addr + "/enter?k=" + s.key }

func randomHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if !s.cloud && !s.phone && !localHost(r.Host) {
		http.Error(w, "forbidden", http.StatusForbidden) // another name pointing at 127.0.0.1
		return
	}
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("X-Frame-Options", "DENY")
	w.Header().Set("Referrer-Policy", "no-referrer")
	if r.Method != http.MethodGet && r.Method != http.MethodHead && !sameOrigin(r) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	switch {
	case r.URL.Path == "/enter" && !s.cloud && !s.phone:
		if subtle.ConstantTimeCompare([]byte(r.URL.Query().Get("k")), []byte(s.key)) != 1 {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		s.startSession(w, r, Login{})
		http.Redirect(w, r, "/", http.StatusSeeOther)
	case r.URL.Path == "/api/session":
		if s.phone {
			v := map[string]any{"cloud": false, "remote": true, "in": s.phoneSigned(r) != nil, "password": false}
			if v["in"] == true {
				v["tunnel"] = s.b.tunnelAddress() // for the day it is on another network
			}
			writeJSON(w, v)
			return
		}
		writeJSON(w, map[string]any{"cloud": s.cloud, "in": s.signedIn(r), "password": s.b.HasPassword()})
	case s.phone:
		s.serveFromPhone(w, r)
	case r.URL.Path == "/api/login" && s.cloud && r.Method == http.MethodPost:
		s.login(w, r)
	case r.URL.Path == "/api/logout" && r.Method == http.MethodPost:
		s.logout(w, r)
	case strings.HasPrefix(r.URL.Path, "/api/"):
		if !s.signedIn(r) {
			http.Error(w, "sign in", http.StatusUnauthorized)
			return
		}
		s.api(w, r)
	default:
		http.FileServerFS(s.ui).ServeHTTP(w, r)
	}
}

func (s *Server) api(w http.ResponseWriter, r *http.Request) {
	if s.autoAPI(w, r) || s.hostAPI(w, r) || s.updateAPI(w, r) || s.backupAPI(w, r) || s.voiceAPI(w, r) || s.remoteAPI(w, r) {
		return
	}
	switch r.Method + " " + r.URL.Path {
	case "GET /api/state":
		writeJSON(w, s.b.State())
	case "GET /api/settings":
		set := s.b.Settings()
		set.Login, set.OnAir, set.Tunnel, set.Remote = nil, false, nil, nil // on the air is in the state; passwords and keys never leave
		if set.Outputs == nil {
			set.Outputs = []engine.Output{} // a list, also before the first output: the page reads its length
		}
		writeJSON(w, set)
	case "PUT /api/settings":
		var set Settings
		if !readJSON(w, r, &set) {
			return
		}
		if err := s.b.Apply(set); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		writeJSON(w, map[string]bool{"ok": true})
	case "POST /api/onair":
		var v struct{ On bool }
		if !readJSON(w, r, &v) {
			return
		}
		if err := s.b.SetOnAir(v.On); err != nil {
			code := http.StatusInternalServerError
			if errors.Is(err, ErrNoOutputs) {
				code = http.StatusConflict
			}
			http.Error(w, err.Error(), code)
			return
		}
		writeJSON(w, map[string]bool{"ok": true})
	case "POST /api/title":
		var v struct {
			Title string
			Fixed *bool // left out, it stays as it is
		}
		if !readJSON(w, r, &v) {
			return
		}
		title := strings.TrimSpace(v.Title)
		err := error(nil)
		if v.Fixed != nil {
			err = s.b.FixTitle(title, *v.Fixed)
		} else {
			err = s.b.SetTitle(title)
		}
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		writeJSON(w, map[string]bool{"ok": true})
	case "GET /api/tunnel":
		writeJSON(w, s.b.Tunnel())
	case "POST /api/tunnel":
		var v struct{ Code string }
		if !readJSON(w, r, &v) {
			return
		}
		if err := s.b.JoinTunnel(v.Code); err != nil {
			code := http.StatusInternalServerError
			if errors.Is(err, wg.ErrCode) {
				code = http.StatusBadRequest
			}
			http.Error(w, err.Error(), code)
			return
		}
		writeJSON(w, s.b.Tunnel())
	case "DELETE /api/tunnel":
		if err := s.b.LeaveTunnel(); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		writeJSON(w, map[string]bool{"ok": true})
	case "GET /api/monitor":
		writeJSON(w, s.b.Monitor())
	case "PUT /api/monitor":
		var v MonitorSettings
		if !readJSON(w, r, &v) {
			return
		}
		if err := s.b.SetMonitor(v); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		writeJSON(w, s.b.Monitor())
	case "GET /api/devices":
		ds, err := capture.Devices()
		if err != nil && !errors.Is(err, capture.ErrUnsupported) {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		writeJSON(w, map[string]any{"devices": ds, "supported": err == nil})
	case "POST /api/probe":
		var v struct {
			Output engine.Output `json:"output"`
			Speed  bool          `json:"speed"`
		}
		if !readJSON(w, r, &v) {
			return
		}
		cfg := engine.Config{Outputs: []engine.Output{v.Output}}
		if err := cfg.Check(); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		speed := time.Duration(0)
		if v.Speed {
			speed = probeSpeed
		}
		ctx, cancel := context.WithTimeout(r.Context(), 40*time.Second)
		defer cancel()
		writeJSON(w, engine.Probe(ctx, cfg.Outputs[0], speed))
	default:
		http.NotFound(w, r)
	}
}

// clientAddr is who asks: behind a proxy on this machine, the address the proxy wrote (the last one: the ones before it
// are the client's own word). The addresses of one IPv6 network count as one.
func clientAddr(r *http.Request) string {
	host, _, _ := net.SplitHostPort(r.RemoteAddr)
	ip, err := netip.ParseAddr(host)
	if err != nil {
		return host
	}
	if v := r.Header.Values("X-Forwarded-For"); ip.IsLoopback() && len(v) > 0 {
		last := v[len(v)-1]
		if a, err := netip.ParseAddr(strings.TrimSpace(last[strings.LastIndexByte(last, ',')+1:])); err == nil {
			ip = a
		}
	}
	if ip = ip.Unmap().WithZone(""); ip.Is6() {
		p, _ := ip.Prefix(64)
		ip = p.Addr()
	}
	return ip.String()
}

// attempt counts a password about to be checked; false when the address gave too many wrong ones in the last minute.
func (s *Server) attempt(addr string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	for a, times := range s.fails {
		times = slices.DeleteFunc(times, func(t time.Time) bool { return now.Sub(t) >= loginWait })
		if s.fails[a] = times; len(times) == 0 {
			delete(s.fails, a)
		}
	}
	if len(s.fails[addr]) >= loginFails {
		return false
	}
	s.fails[addr] = append(s.fails[addr], now)
	return true
}

// forgive takes back the attempt that was right, and the ones before it.
func (s *Server) forgive(addr string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.fails, addr)
}

// rightPassword checks a password, and answers with wrong or the reason when it is not or cannot be told.
func (s *Server) rightPassword(w http.ResponseWriter, r *http.Request, password string, wrong int) bool {
	addr := clientAddr(r)
	if !s.attempt(addr) {
		http.Error(w, "too many wrong passwords, wait a minute", http.StatusTooManyRequests)
		return false
	}
	select {
	case s.hashing <- struct{}{}:
	case <-time.After(loginQueue):
		http.Error(w, "too many people signing in, try again", http.StatusServiceUnavailable)
		return false
	case <-r.Context().Done():
		return false
	}
	ok := s.b.checkPassword(password)
	<-s.hashing
	if !ok {
		http.Error(w, "wrong password", wrong)
		return false
	}
	s.forgive(addr)
	return true
}

func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	var v struct{ Password string }
	if !readJSON(w, r, &v) {
		return
	}
	login := s.b.login() // before the check: were it changed meanwhile, the session would not outlive the change
	if !s.rightPassword(w, r, v.Password, http.StatusUnauthorized) {
		return
	}
	s.startSession(w, r, login)
	writeJSON(w, map[string]bool{"ok": true})
}

// session is a signed-in browser.
type session struct {
	until time.Time
	login Login // the cloud booth's password it signed in with: a new one, from here or the command, ends it
}

func (s *Server) startSession(w http.ResponseWriter, r *http.Request, login Login) {
	id := randomHex(32)
	s.mu.Lock()
	now := time.Now()
	for k, v := range s.sessions {
		if now.After(v.until) {
			delete(s.sessions, k)
		}
	}
	s.sessions[id] = session{now.Add(sessionLife), login}
	s.mu.Unlock()
	http.SetCookie(w, &http.Cookie{Name: cookieName, Value: id, Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode,
		Secure: r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https", MaxAge: int(sessionLife.Seconds())})
}

func (s *Server) signedIn(r *http.Request) bool {
	c, err := r.Cookie(cookieName)
	if err != nil {
		return false
	}
	s.mu.Lock()
	v, ok := s.sessions[c.Value]
	s.mu.Unlock()
	return ok && time.Now().Before(v.until) && (!s.cloud || v.login == s.b.login())
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(cookieName); err == nil {
		s.mu.Lock()
		delete(s.sessions, c.Value)
		s.mu.Unlock()
	}
	http.SetCookie(w, &http.Cookie{Name: cookieName, Path: "/", MaxAge: -1, HttpOnly: true, SameSite: http.SameSiteStrictMode})
	writeJSON(w, map[string]bool{"ok": true})
}

// localHost says whether a Host header names this computer, so a page of another name cannot reach the window's API.
func localHost(host string) bool {
	h, _, err := net.SplitHostPort(host)
	if err != nil {
		h = host
	}
	return h == "127.0.0.1" || h == "localhost" || h == "::1"
}

// sameOrigin: a change must come from the booth's own page (JSON, and no other site's Origin).
func sameOrigin(r *http.Request) bool {
	if o := r.Header.Get("Origin"); o != "" {
		if strings.TrimPrefix(strings.TrimPrefix(o, "http://"), "https://") != r.Host {
			return false
		}
	}
	kind := r.Header.Get("Content-Type")
	if r.URL.Path == "/api/talk/audio" {
		return kind == "application/octet-stream"
	}
	return r.URL.Path == "/api/logout" || strings.HasPrefix(kind, "application/json")
}

func readJSON(w http.ResponseWriter, r *http.Request, v any) bool {
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(v); err != nil {
		http.Error(w, "bad request: "+err.Error(), http.StatusBadRequest)
		return false
	}
	return true
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(v)
}
