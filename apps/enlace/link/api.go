package link

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/url"
)

const cookieName = "nodo_enlace"

// Server is the page and its API, only for this computer: the first address has a key, and the cookie it leaves opens
// the rest.
type Server struct {
	a   *App
	ui  fs.FS
	key string
	ses string
}

// NewServer serves a's page.
func NewServer(a *App, ui fs.FS) *Server {
	return &Server{a: a, ui: ui, key: word(), ses: word()}
}

func word() string {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// Enter is the first address of a server that listens at addr.
func (s *Server) Enter(addr string) string { return "http://" + addr + "/enter?k=" + s.key }

func same(a, b string) bool { return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1 }

// here says whether a request comes to this computer by its own address: another name may point at it.
func here(host string) bool {
	h, _, err := net.SplitHostPort(host)
	return err == nil && (h == "127.0.0.1" || h == "localhost")
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("X-Frame-Options", "DENY")
	h.Set("Referrer-Policy", "no-referrer")
	if !here(r.Host) || r.Method != http.MethodGet && !fromPage(r) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	if r.URL.Path == "/enter" {
		if !same(r.URL.Query().Get("k"), s.key) {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		http.SetCookie(w, &http.Cookie{Name: cookieName, Value: s.ses, Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode})
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return
	}
	if c, err := r.Cookie(cookieName); err != nil || !same(c.Value, s.ses) {
		http.Error(w, "open it from Nodo Enlace", http.StatusUnauthorized)
		return
	}
	var err error
	switch r.Method + " " + r.URL.Path {
	case "GET /api/state":
	case "PUT /api/settings":
		var set struct {
			Settings
			Pass *string `json:"obsPassword"` // absent: the one there is
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&set); err != nil {
			http.Error(w, "invalid settings", http.StatusBadRequest)
			return
		}
		s.a.mu.Lock()
		set.OBSPass = s.a.set.OBSPass
		s.a.mu.Unlock()
		if set.Pass != nil {
			set.OBSPass = *set.Pass
		}
		err = s.a.Apply(set.Settings)
	case "POST /api/connect":
		err = s.a.Connect()
	case "POST /api/disconnect":
		err = s.a.Disconnect()
	case "POST /api/obs/setup":
		err = s.a.SetUpOBS()
	case "POST /api/obs/find":
		err = s.a.FindOBS()
	case "POST /api/obs/restore":
		err = s.a.RestoreOBS()
	case "POST /api/obs/lighten":
		err = s.a.LightenOBS()
	case "POST /api/measure":
		err = s.a.Measure()
	case "POST /api/obs/start":
		err = s.a.StreamOBS(true)
	case "POST /api/obs/stop":
		err = s.a.StreamOBS(false)
	default:
		if r.Method != http.MethodGet {
			http.NotFound(w, r)
			return
		}
		http.FileServerFS(s.ui).ServeHTTP(w, r)
		return
	}
	h.Set("Content-Type", "application/json")
	h.Set("Cache-Control", "no-store")
	if err != nil {
		w.WriteHeader(http.StatusUnprocessableEntity)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
		return
	}
	_ = json.NewEncoder(w).Encode(s.a.State())
}

func fromPage(r *http.Request) bool {
	u, err := url.Parse(r.Header.Get("Origin"))
	return err == nil && u.Host == r.Host
}
