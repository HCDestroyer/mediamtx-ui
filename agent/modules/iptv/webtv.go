package iptv

import (
	"embed"
	"io/fs"
	"net/http"
	"path"
)

// The light web app (Nodo TV) for a browser, and the base of the LG and Samsung apps: served on the subscribers'
// listener at /tv/, beside the device API it calls. hls.js (Apache-2.0) is carried as it is, with its license.
//
//go:embed tv
var tvFiles embed.FS

func (m *Module) webTVRoutes(mux *http.ServeMux) {
	files, _ := fs.Sub(tvFiles, "tv")
	serve := func(w http.ResponseWriter, r *http.Request, name string) {
		data, err := fs.ReadFile(files, name)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		types := map[string]string{".html": "text/html; charset=utf-8", ".js": "text/javascript; charset=utf-8", ".css": "text/css; charset=utf-8",
			".txt": "text/plain; charset=utf-8"}
		ct, ok := types[path.Ext(name)]
		if !ok {
			http.NotFound(w, r)
			return
		}
		h := w.Header()
		h.Set("Content-Type", ct)
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		// Logos may live anywhere; video comes from this listener (hls.js feeds it through a blob).
		h.Set("Content-Security-Policy", "default-src 'self'; img-src * data:; media-src 'self' blob:; connect-src 'self'; style-src 'self'; script-src 'self'; frame-ancestors 'none'")
		if name == "index.html" {
			h.Set("Cache-Control", "no-cache")
		} else {
			h.Set("Cache-Control", "max-age=300")
		}
		_, _ = w.Write(data)
	}
	mux.HandleFunc("GET /tv", func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/tv/", http.StatusFound) })
	mux.HandleFunc("GET /tv/{$}", func(w http.ResponseWriter, r *http.Request) { serve(w, r, "index.html") })
	mux.HandleFunc("GET /tv/{file}", func(w http.ResponseWriter, r *http.Request) { serve(w, r, r.PathValue("file")) })
}
