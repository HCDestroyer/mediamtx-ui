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
)

// Server is the booth's local API and its interface. In the window it takes only the window (a one-time key in
// the first address, then a cookie, and only on 127.0.0.1); in the cloud booth it asks for the password.
type Server struct {
	b     *Booth
	ui    fs.FS
	cloud bool
	key   string // the window's key

	mu       sync.Mutex
	sessions map[string]time.Time
	fails    map[string][]time.Time
}

// NewWindowServer serves the window; Enter is the first address the window opens.
func NewWindowServer(b *Booth, ui fs.FS) *Server {
	return &Server{b: b, ui: ui, key: randomHex(32), sessions: map[string]time.Time{}, fails: map[string][]time.Time{}}
}

// NewCloudServer serves the cloud booth, behind its password.
func NewCloudServer(b *Booth, ui fs.FS) *Server {
	return &Server{b: b, ui: ui, cloud: true, sessions: map[string]time.Time{}, fails: map[string][]time.Time{}}
}

// Enter is the window's first address on a server listening at addr.
func (s *Server) Enter(addr string) string { return "http://" + addr + "/enter?k=" + s.key }

func randomHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if !s.cloud && !localHost(r.Host) {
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
	case r.URL.Path == "/enter" && !s.cloud:
		if subtle.ConstantTimeCompare([]byte(r.URL.Query().Get("k")), []byte(s.key)) != 1 {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		s.startSession(w, r)
		http.Redirect(w, r, "/", http.StatusSeeOther)
	case r.URL.Path == "/api/session":
		writeJSON(w, map[string]any{"cloud": s.cloud, "in": s.signedIn(r), "password": s.b.HasPassword()})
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
	if s.autoAPI(w, r) || s.hostAPI(w, r) || s.updateAPI(w, r) || s.backupAPI(w, r) {
		return
	}
	switch r.Method + " " + r.URL.Path {
	case "GET /api/state":
		writeJSON(w, s.b.State())
	case "GET /api/settings":
		set := s.b.Settings()
		set.Login, set.OnAir, set.Tunnel = nil, false, nil // on the air is in the state; passwords and keys never leave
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
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		writeJSON(w, map[string]bool{"ok": true})
	case "POST /api/title":
		var v struct{ Title string }
		if !readJSON(w, r, &v) {
			return
		}
		if err := s.b.SetTitle(strings.TrimSpace(v.Title)); err != nil {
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

// blocked says whether the request's address gave too many wrong passwords in the last minute.
func (s *Server) blocked(r *http.Request) bool {
	ip, _, _ := net.SplitHostPort(r.RemoteAddr)
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	recent := s.fails[ip][:0]
	for _, t := range s.fails[ip] {
		if now.Sub(t) < loginWait {
			recent = append(recent, t)
		}
	}
	s.fails[ip] = recent
	return len(recent) >= loginFails
}

// failed counts a wrong password.
func (s *Server) failed(r *http.Request) {
	ip, _, _ := net.SplitHostPort(r.RemoteAddr)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.fails[ip] = append(s.fails[ip], time.Now())
}

func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	if s.blocked(r) {
		http.Error(w, "too many wrong passwords, wait a minute", http.StatusTooManyRequests)
		return
	}
	var v struct{ Password string }
	if !readJSON(w, r, &v) {
		return
	}
	if !s.b.checkPassword(v.Password) {
		s.failed(r)
		http.Error(w, "wrong password", http.StatusUnauthorized)
		return
	}
	s.startSession(w, r)
	writeJSON(w, map[string]bool{"ok": true})
}

func (s *Server) startSession(w http.ResponseWriter, r *http.Request) {
	id := randomHex(32)
	s.mu.Lock()
	now := time.Now()
	for k, t := range s.sessions {
		if now.After(t) {
			delete(s.sessions, k)
		}
	}
	s.sessions[id] = now.Add(sessionLife)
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
	defer s.mu.Unlock()
	t, ok := s.sessions[c.Value]
	return ok && time.Now().Before(t)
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
	return r.URL.Path == "/api/logout" || strings.HasPrefix(r.Header.Get("Content-Type"), "application/json")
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
