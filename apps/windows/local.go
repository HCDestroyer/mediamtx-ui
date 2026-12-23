package main

import (
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

// launcherHost is the launcher's local name: it keeps the saved servers in its own storage, which is tied to it.
const launcherHost = "nodo.localhost"

// The app answers on one port of this computer. The first choice is kept in the app's folder so the names keep their
// saved data; Windows reserves some ranges of ports (Hyper-V, WSL, Docker) and changes them on restart, so when the
// kept port is taken another is chosen.
var portChoices = []int{47390, 37390, 27390, 17390, 47290, 37290}

//go:embed launcher
var launcherFiles embed.FS

// The app's own copy of Nodo TV, the same one the servers carry (build.sh copies it): the window always runs this
// app's version, with its fixes, whatever Nodo version the server has. Its device API is the server's.
//
//go:embed tv
var tvEmbedded embed.FS

var tvFiles = func() fs.FS { f, _ := fs.Sub(tvEmbedded, "tv"); return f }()

// listenLocal opens the app's port on 127.0.0.1 (and ::1 when the computer has it, as *.localhost may go to
// either), trying the kept port first.
func listenLocal(dataDir string, lg *log.Logger) ([]net.Listener, int, error) {
	keep := filepath.Join(dataDir, "puerto")
	choices := portChoices
	if b, err := os.ReadFile(keep); err == nil {
		if p, err := strconv.Atoi(strings.TrimSpace(string(b))); err == nil && p > 1024 && p < 65536 {
			choices = append([]int{p}, choices...)
		}
	}
	choices = append(choices, 0) // any free port, as the last resort
	var last error
	for _, p := range choices {
		ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", p))
		if err != nil {
			last = err
			lg.Printf("local port %d: %v", p, err)
			continue
		}
		port := ln.Addr().(*net.TCPAddr).Port
		lns := []net.Listener{ln}
		if ln6, err := net.Listen("tcp", fmt.Sprintf("[::1]:%d", port)); err == nil {
			lns = append(lns, ln6)
		}
		_ = os.WriteFile(keep, []byte(strconv.Itoa(port)), 0o644)
		return lns, port, nil
	}
	return nil, 0, fmt.Errorf("no local port: %w", last)
}

// serveLocal answers the launcher's name and the servers' names; any other name is refused, so a page elsewhere
// cannot reach the app through a name of its own that points at this computer.
func serveLocal(lns []net.Listener, servers *Servers, lg *log.Logger) {
	launcher := http.FileServer(http.FS(mustSub(launcherFiles, "launcher")))
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host, port, _ := net.SplitHostPort(r.Host)
		if port == strconv.Itoa(servers.port) && strings.EqualFold(host, launcherHost) {
			// The launcher's «Otro servidor» opens the app's Nodo TV beside it (tv/index.html?direct=1), and plays
			// that server's channels through the app's player.
			if strings.HasPrefix(r.URL.Path, "/play/") && servers.player != nil {
				servers.player.ServeHTTP(w, r)
				return
			}
			if serveTV(w, r) {
				return
			}
			w.Header().Set("Cache-Control", "no-store")
			launcher.ServeHTTP(w, r)
			return
		}
		if p := servers.find(r.Host); p != nil {
			servers.serve(p, w, r)
			return
		}
		http.Error(w, "not one of Nodo Play's addresses", http.StatusMisdirectedRequest)
	})
	for _, ln := range lns {
		srv := &http.Server{Handler: h, ReadHeaderTimeout: 10 * time.Second}
		go func() {
			if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
				lg.Printf("local %s: %v", ln.Addr(), err)
			}
		}()
	}
}

func mustSub(f fs.FS, dir string) fs.FS {
	s, err := fs.Sub(f, dir)
	if err != nil {
		panic(err)
	}
	return s
}

var tvTypes = map[string]string{".html": "text/html; charset=utf-8", ".js": "text/javascript; charset=utf-8",
	".css": "text/css; charset=utf-8", ".txt": "text/plain; charset=utf-8", ".woff2": "font/woff2"}

// serveTV answers /tv/ and its files from the app's copy, with the headers the servers give them; false when the
// path is not one of them (the server's own /tv/xc/ relay, for one), which then goes to the server.
func serveTV(w http.ResponseWriter, r *http.Request) bool {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		return false
	}
	name, ok := strings.CutPrefix(r.URL.Path, "/tv/")
	if r.URL.Path == "/tv" {
		http.Redirect(w, r, "/tv/", http.StatusFound)
		return true
	}
	if !ok || strings.Contains(name, "/") {
		return false
	}
	if name == "" {
		name = "index.html"
	}
	ct, known := tvTypes[path.Ext(name)]
	data, err := fs.ReadFile(tvFiles, name)
	if !known || err != nil {
		return false
	}
	h := w.Header()
	h.Set("Content-Type", ct)
	h.Set("Cache-Control", "no-cache")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("Content-Security-Policy", "default-src 'self'; img-src * data:; media-src 'self' blob: http: https:; connect-src 'self' http: https:; style-src 'self'; script-src 'self'; frame-ancestors 'none'")
	if r.Method == http.MethodGet {
		_, _ = w.Write(data)
	}
	return true
}

// Saved keeps the launcher's list of servers in the app's folder too: if the local port ever has to change, the
// launcher's own storage starts empty and takes the list back from here.
type Saved struct {
	path string
	mu   sync.Mutex
}

type savedServers struct {
	List    []string `json:"list"`
	Current string   `json:"current"`
}

func (s *Saved) Load() savedServers {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out savedServers
	if b, err := os.ReadFile(s.path); err == nil {
		_ = json.Unmarshal(b, &out)
	}
	if out.List == nil {
		out.List = []string{}
	}
	return out
}

func (s *Saved) Store(list []string, current string) error {
	if len(list) > 8 {
		list = list[:8]
	}
	b, err := json.Marshal(savedServers{List: list, Current: current})
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return os.WriteFile(s.path, b, 0o644)
}
