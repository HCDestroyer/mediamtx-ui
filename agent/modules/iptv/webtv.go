package iptv

import (
	"bytes"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"io/fs"
	"net/http"
	"path"
	"sort"
)

// The light web app (Nodo TV) for a browser, and the base of the LG and Samsung apps: served on the subscribers'
// listener at /tv/, beside the device API it calls. hls.js (Apache-2.0) and the Nunito font (SIL OFL 1.1) are carried
// as they are, with their licenses, so every TV shows the same type without fetching anything from outside.
//
//go:embed tv
var tvFiles embed.FS

// tvVersion is a digest of the app's files: the page asks for its scripts and styles with ?v=<it>, so a TV that
// keeps the page never mixes it with the files of another Nodo version, and the files can be kept a long time.
func tvVersion(files fs.FS) string {
	names, _ := fs.Glob(files, "*")
	sort.Strings(names)
	sum := sha256.New()
	for _, n := range names {
		data, _ := fs.ReadFile(files, n)
		sum.Write([]byte(n))
		sum.Write(data)
	}
	return hex.EncodeToString(sum.Sum(nil))[:12]
}

// webTVVersion is the version of the web app this server carries; the lineup names it, so a TV that kept an older
// page open (days on the same channel) reloads at a quiet moment after Nodo is updated.
var webTVVersion = func() string {
	files, _ := fs.Sub(tvFiles, "tv")
	return tvVersion(files)
}()

// versionedPage puts ?v=<version> on the page's own scripts and styles.
func versionedPage(page []byte, version string) []byte {
	for _, f := range []string{"tv.css", "tv.js", "qrcode.js", "hls.light.min.js"} {
		page = bytes.ReplaceAll(page, []byte(`"`+f+`"`), []byte(`"`+f+"?v="+version+`"`))
	}
	return page
}

func (m *Module) webTVRoutes(mux *http.ServeMux) {
	files, _ := fs.Sub(tvFiles, "tv")
	version := webTVVersion
	page, _ := fs.ReadFile(files, "index.html")
	page = versionedPage(page, version)
	serve := func(w http.ResponseWriter, r *http.Request, name string) {
		data, err := fs.ReadFile(files, name)
		if name == "index.html" {
			data = page
		}
		if err != nil {
			http.NotFound(w, r)
			return
		}
		types := map[string]string{".html": "text/html; charset=utf-8", ".js": "text/javascript; charset=utf-8", ".css": "text/css; charset=utf-8",
			".txt": "text/plain; charset=utf-8", ".woff2": "font/woff2"}
		ct, ok := types[path.Ext(name)]
		if !ok {
			http.NotFound(w, r)
			return
		}
		h := w.Header()
		h.Set("Content-Type", ct)
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		// Logos may live anywhere. Video and data come from this listener (the relay too) and, for «Otro servidor», from
		// the Nodo service's list for the apps and the servers it offers, asked directly: those may be anywhere. Scripts
		// and styles stay this listener's.
		h.Set("Content-Security-Policy", "default-src 'self'; img-src * data:; media-src 'self' blob: http: https:; connect-src 'self' http: https:; style-src 'self'; script-src 'self'; frame-ancestors 'none'")
		switch {
		case name == "index.html":
			h.Set("Cache-Control", "no-cache")
		case r.URL.Query().Get("v") == version:
			h.Set("Cache-Control", "public, max-age=31536000, immutable")
		default:
			h.Set("Cache-Control", "max-age=300")
		}
		_, _ = w.Write(data)
	}
	mux.HandleFunc("GET /tv", func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/tv/", http.StatusFound) })
	mux.HandleFunc("GET /tv/{$}", func(w http.ResponseWriter, r *http.Request) { serve(w, r, "index.html") })
	mux.HandleFunc("GET /tv/{file}", func(w http.ResponseWriter, r *http.Request) { serve(w, r, r.PathValue("file")) })
}
