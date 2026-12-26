package landing

import (
	"bytes"
	"compress/gzip"
	"embed"
	"html"
	"io/fs"
	"net/http"
	"path"
	"regexp"
	"strconv"
	"strings"
	"sync"

	"nodo/agent/internal/web"
)

// dist is the landing built by Vite (vite.landing.config.ts, base /sitio/).
//
//go:embed all:dist
var embedded embed.FS

var (
	titleRe = regexp.MustCompile(`(?is)<title>.*?</title>`)
	descRe  = regexp.MustCompile(`(?is)<meta\s+name=["']description["'][^>]*>`)
)

// indexCache is index.html with the SEO of the content, rendered again when the title or description change.
type indexCache struct {
	mu        sync.Mutex
	key       string
	body, gz  []byte
	etag      string
	policy    string
	loaded    bool
	src       []byte
	fileFound bool
}

func distFS() fs.FS {
	sub, err := fs.Sub(embedded, "dist")
	if err != nil {
		panic(err) // the directory is part of the embed pattern
	}
	return sub
}

// siteRoutes adds the landing at the root, its files under /sitio/ and the uploaded images.
func (m *Module) siteRoutes(mux *http.ServeMux) {
	files := distFS()
	static := http.StripPrefix("/sitio", web.NewHandler(files))
	mux.HandleFunc("GET /{$}", m.serveIndex)
	m.legalRoutes(mux)
	// GET /panel/{$} alone would make the mux send /panel to /panel/ (and back): /panel gets its own exact route,
	// the panel's index.html as the core's catch-all would serve it.
	mux.HandleFunc("GET /panel", func(w http.ResponseWriter, r *http.Request) {
		r2 := r.Clone(r.Context())
		r2.URL.Path, r2.URL.RawPath = "/", ""
		web.Handler("service").ServeHTTP(w, r2) // the landing only ships in the Servicio edition
	})
	mux.HandleFunc("GET /panel/{$}", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/panel", http.StatusFound)
	})
	mux.HandleFunc("GET /sitio/", func(w http.ResponseWriter, r *http.Request) {
		name := strings.TrimPrefix(path.Clean("/"+strings.TrimPrefix(r.URL.Path, "/sitio")), "/")
		if name == "" || name == "index.html" {
			http.Redirect(w, r, "/", http.StatusFound)
			return
		}
		// web.NewHandler answers unknown paths with index.html (the panel's client routes): here a missing file is 404.
		if st, err := fs.Stat(files, name); err != nil || st.IsDir() {
			http.NotFound(w, r)
			return
		}
		static.ServeHTTP(w, r)
	})
	mux.HandleFunc("GET /sitio/media/{name}", m.serveMedia)
	mux.HandleFunc("GET /sitio/descargas/{name}", m.serveDownload)
}

// serveIndex answers the root of the service: the landing with the current title and description, or the panel when
// the site is off.
func (m *Module) serveIndex(w http.ResponseWriter, r *http.Request) {
	m.mu.Lock()
	on, title, desc := m.st.Settings.Enabled, m.st.Content.SEO.Title, m.st.Content.SEO.Description
	m.mu.Unlock()
	if !on {
		http.Redirect(w, r, "/panel", http.StatusFound)
		return
	}
	c := &m.index
	c.mu.Lock()
	if !c.loaded {
		c.src, c.loaded = nil, true
		if b, err := fs.ReadFile(distFS(), "index.html"); err == nil {
			c.src, c.fileFound = b, true
		}
	}
	if !c.fileFound {
		c.mu.Unlock()
		http.Redirect(w, r, "/panel", http.StatusFound)
		return
	}
	if key := title + "\x00" + desc; c.body == nil || c.key != key {
		c.key, c.body = key, renderIndex(c.src, title, desc)
		c.etag = `"` + hashToken(string(c.body))[:16] + `"`
		c.policy = web.Policy(c.body)
		c.gz = nil
		if len(c.body) > 512 {
			var buf bytes.Buffer
			zw, _ := gzip.NewWriterLevel(&buf, gzip.BestCompression)
			_, _ = zw.Write(c.body)
			_ = zw.Close()
			c.gz = buf.Bytes()
		}
	}
	body, gz, etag, policy := c.body, c.gz, c.etag, c.policy
	c.mu.Unlock()

	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Cache-Control", "no-cache")
	h.Set("X-Content-Type-Options", "nosniff")
	web.SecurePage(h, policy)
	h.Set("ETag", etag)
	if r.Header.Get("If-None-Match") == etag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	if gz != nil {
		h.Add("Vary", "Accept-Encoding")
		if strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
			h.Set("Content-Encoding", "gzip")
			body = gz
		}
	}
	h.Set("Content-Length", strconv.Itoa(len(body)))
	if r.Method == http.MethodGet {
		_, _ = w.Write(body)
	}
}

// renderIndex puts the title and description of the content in index.html.
func renderIndex(src []byte, title, desc string) []byte {
	out := src
	if title != "" {
		t := []byte("<title>" + html.EscapeString(title) + "</title>")
		out = titleRe.ReplaceAllFunc(out, func([]byte) []byte { return t })
	}
	if desc != "" {
		d := []byte(`<meta name="description" content="` + html.EscapeString(desc) + `" />`)
		out = descRe.ReplaceAllFunc(out, func([]byte) []byte { return d })
	}
	return out
}
