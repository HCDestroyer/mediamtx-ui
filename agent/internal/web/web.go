// Package web serves the Nodo panel embedded in the agent binary, the way Astra serves its own interface.
// The built files under dist/ are committed (scripts/build-agent.sh refreshes them), so a plain
// `go build` already produces the full installable.
package web

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"embed"
	"encoding/base64"
	"io/fs"
	"mime"
	"net/http"
	"path"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

//go:embed all:dist
var embedded embed.FS

// Handler serves the panel embedded in the binary, dressed as the edition's product. Every call for an edition
// returns the same handler, so a module that also answers a panel path (the landing's /panel) does not load the
// files twice.
func Handler(edition string) http.Handler {
	handlersMu.Lock()
	defer handlersMu.Unlock()
	if h, ok := handlers[edition]; ok {
		return h
	}
	sub, err := fs.Sub(embedded, "dist")
	if err != nil {
		panic(err) // the directory is part of the embed pattern
	}
	h := newHandler(sub, edition)
	handlers[edition] = h
	return h
}

var (
	handlersMu sync.Mutex
	handlers   = map[string]http.Handler{}
)

// dress gives index.html the name and icon of an edition with a brand of its own; the panel reads data-product to
// show that brand before it knows the server's edition.
func dress(index []byte, edition string) []byte {
	if edition != "radio" {
		return index
	}
	return []byte(strings.NewReplacer(`<html lang="es"`, `<html lang="es" data-product="radio"`, "<title>Nodo</title>", "<title>Nodo Radio</title>",
		"/favicon.svg", "/favicon-radio.svg").Replace(string(index)))
}

// inlineScript finds the scripts written in the page itself (the theme, set before the first paint).
var inlineScript = regexp.MustCompile(`(?s)<script>(.*?)</script>`)

// Policy is the Content-Security-Policy of a page built by Vite. Only its own files run, and the inline scripts it was
// built with, by their hash: text that some day got into the page as HTML would not run as code. Pictures, video and
// requests go anywhere, since the panel talks to other servers and shows their channels and logos.
func Policy(index []byte) string {
	scripts := "'self'"
	// A browser reads \r\n in a page as \n, and hashes what it read.
	for _, m := range inlineScript.FindAllSubmatch(bytes.ReplaceAll(index, []byte("\r\n"), []byte("\n")), -1) {
		sum := sha256.Sum256(m[1])
		scripts += " 'sha256-" + base64.StdEncoding.EncodeToString(sum[:]) + "'"
	}
	return "default-src 'self'; script-src " + scripts + "; style-src 'self' 'unsafe-inline'; img-src * data: blob:; " +
		"media-src * data: blob:; font-src 'self' data:; connect-src * data: blob:; worker-src 'self' blob:; " +
		"object-src 'none'; base-uri 'self'; form-action 'self'; frame-ancestors 'none'"
}

// SecurePage sets the headers of a page: its policy, no frames around it, no address of the panel sent to other sites
// and none of the devices it has no use for.
func SecurePage(h http.Header, policy string) {
	h.Set("Content-Security-Policy", policy)
	h.Set("X-Frame-Options", "DENY")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=(), payment=(), usb=()")
}

type asset struct {
	body    []byte
	gzipped []byte // nil when compression does not pay off
	ctype   string
	etag    string
}

type handler struct {
	assets  map[string]*asset
	policy  string // of index.html
	started time.Time
}

// NewHandler serves a built panel from files. Requests for paths that are not a file fall back to
// index.html so client-side routes survive a reload; paths with an extension that do not exist are 404.
func NewHandler(files fs.FS) http.Handler { return newHandler(files, "") }

func newHandler(files fs.FS, edition string) http.Handler {
	h := &handler{assets: map[string]*asset{}, started: time.Now()}
	_ = fs.WalkDir(files, ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		body, err := fs.ReadFile(files, name)
		if err != nil {
			return nil
		}
		if name == "index.html" {
			body = dress(body, edition)
			h.policy = Policy(body)
		}
		a := &asset{body: body, ctype: contentType(name), etag: etagOf(body)}
		if compressible(a.ctype) && len(body) > 512 {
			var buf bytes.Buffer
			zw, _ := gzip.NewWriterLevel(&buf, gzip.BestCompression)
			_, _ = zw.Write(body)
			_ = zw.Close()
			if buf.Len() < len(body) {
				a.gzipped = buf.Bytes()
			}
		}
		h.assets[name] = a
		return nil
	})
	return h
}

func (h *handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	name := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
	if name == "" {
		name = "index.html"
	}
	a := h.assets[name]
	if a == nil {
		if path.Ext(name) != "" {
			http.NotFound(w, r)
			return
		}
		name = "index.html" // client-side route
		a = h.assets[name]
	}
	if a == nil {
		http.NotFound(w, r)
		return
	}

	hdr := w.Header()
	hdr.Set("Content-Type", a.ctype)
	hdr.Set("ETag", a.etag)
	hdr.Set("X-Content-Type-Options", "nosniff")
	if name == "index.html" {
		SecurePage(hdr, h.policy)
	}
	// Vite names files under assets/ with a content hash; everything else must be revalidated.
	if strings.HasPrefix(name, "assets/") {
		hdr.Set("Cache-Control", "public, max-age=31536000, immutable")
	} else {
		hdr.Set("Cache-Control", "no-cache")
	}
	if match := r.Header.Get("If-None-Match"); match == a.etag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	body := a.body
	if a.gzipped != nil {
		hdr.Add("Vary", "Accept-Encoding")
		if acceptsGzip(r) {
			hdr.Set("Content-Encoding", "gzip")
			body = a.gzipped
		}
	}
	hdr.Set("Content-Length", strconv.Itoa(len(body)))
	if r.Method == http.MethodGet {
		_, _ = w.Write(body)
	}
}

func acceptsGzip(r *http.Request) bool {
	for _, part := range strings.Split(r.Header.Get("Accept-Encoding"), ",") {
		coding, params, _ := strings.Cut(strings.TrimSpace(part), ";")
		if strings.EqualFold(strings.TrimSpace(coding), "gzip") {
			return !strings.Contains(strings.ReplaceAll(params, " ", ""), "q=0") || strings.Contains(params, "q=0.")
		}
	}
	return false
}

func contentType(name string) string {
	switch strings.ToLower(path.Ext(name)) {
	case ".js", ".mjs":
		return "text/javascript; charset=utf-8"
	case ".css":
		return "text/css; charset=utf-8"
	case ".html":
		return "text/html; charset=utf-8"
	case ".json", ".webmanifest":
		return "application/json; charset=utf-8"
	case ".svg":
		return "image/svg+xml"
	}
	if t := mime.TypeByExtension(path.Ext(name)); t != "" {
		return t
	}
	return "application/octet-stream"
}

func compressible(ctype string) bool {
	return strings.HasPrefix(ctype, "text/") || strings.Contains(ctype, "json") || strings.Contains(ctype, "svg")
}

func etagOf(body []byte) string {
	// FNV-1a: cheap and enough to tell versions apart.
	h := uint64(14695981039346656037)
	for _, b := range body {
		h ^= uint64(b)
		h *= 1099511628211
	}
	return `"` + strconv.FormatUint(h, 16) + `"`
}
