package landing

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"nodo/agent/internal/httpx"
)

// mediaRe is the name of an uploaded image: always made by the server, never the client's.
var mediaRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,60}\.(png|jpg|webp|gif|svg)$`)

var mediaTypes = map[string]string{".png": "image/png", ".jpg": "image/jpeg", ".webp": "image/webp", ".gif": "image/gif",
	".svg": "image/svg+xml"}

// MediaFile is an uploaded image.
type MediaFile struct {
	Name string `json:"name"`
	Type string `json:"type"`
	Size int64  `json:"size"`
}

// imageExt is the extension of an image by its first bytes: PNG, JPEG, WebP, GIF or SVG; "" is anything else.
func imageExt(b []byte) string {
	switch t := receiptType(b); {
	case t == "image/png":
		return ".png"
	case t == "image/jpeg":
		return ".jpg"
	case t == "image/webp":
		return ".webp"
	case bytes.HasPrefix(b, []byte("GIF87a")) || bytes.HasPrefix(b, []byte("GIF89a")):
		return ".gif"
	}
	head := b
	if len(head) > 1024 {
		head = head[:1024]
	}
	head = bytes.TrimPrefix(head, []byte("\xef\xbb\xbf"))
	low := bytes.ToLower(bytes.TrimSpace(head))
	if (bytes.HasPrefix(low, []byte("<?xml")) || bytes.HasPrefix(low, []byte("<svg")) || bytes.HasPrefix(low, []byte("<!--")) ||
		bytes.HasPrefix(low, []byte("<!doctype svg"))) && bytes.Contains(low, []byte("<svg")) {
		return ".svg"
	}
	return ""
}

func (m *Module) mediaPath(name string) string { return filepath.Join(m.dir, mediaDir, name) }

// serveMedia answers GET /sitio/media/{name}: an uploaded image, for the landing.
func (m *Module) serveMedia(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if !mediaRe.MatchString(name) {
		http.NotFound(w, r)
		return
	}
	f, err := os.Open(m.mediaPath(name))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() {
		http.NotFound(w, r)
		return
	}
	h := w.Header()
	ext := filepath.Ext(name)
	h.Set("Content-Type", mediaTypes[ext])
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Cache-Control", "public, max-age=86400")
	if ext == ".svg" {
		// An SVG opened by itself runs nothing and loads nothing.
		h.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'")
	}
	http.ServeContent(w, r, "", st.ModTime(), f)
}

func (m *Module) listMedia(w http.ResponseWriter, _ *http.Request) {
	httpx.WriteJSON(w, http.StatusOK, m.mediaFiles())
}

func (m *Module) mediaFiles() []MediaFile {
	out := []MediaFile{}
	entries, _ := os.ReadDir(filepath.Join(m.dir, mediaDir))
	for _, e := range entries {
		if !e.Type().IsRegular() || !mediaRe.MatchString(e.Name()) {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		out = append(out, MediaFile{Name: e.Name(), Type: mediaTypes[filepath.Ext(e.Name())], Size: info.Size()})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// postMedia answers POST /api/v1/landing/media: the image is the raw body, ?name= only suggests the file's name.
func (m *Module) postMedia(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(io.LimitReader(r.Body, mediaMax+1))
	if err != nil {
		fail(w, fmt.Errorf("%w: could not read the image", ErrInvalid))
		return
	}
	if len(body) > mediaMax {
		httpx.WriteError(w, http.StatusRequestEntityTooLarge, "the image is larger than 2 MB")
		return
	}
	ext := imageExt(body)
	if ext == "" {
		fail(w, fmt.Errorf("%w: the image is PNG, JPEG, WebP, GIF or SVG", ErrInvalid))
		return
	}
	if len(m.mediaFiles()) >= mediaFiles {
		fail(w, fmt.Errorf("%w: there are %d images already; delete some first", ErrInvalid, mediaFiles))
		return
	}
	base := httpx.Slug(strings.TrimSuffix(filepath.Base(r.URL.Query().Get("name")), filepath.Ext(r.URL.Query().Get("name"))))
	if base == "" {
		base = "imagen"
	}
	name := base + "-" + randomHex(3) + ext
	p := m.mediaPath(name)
	if err := os.WriteFile(p+".tmp", body, 0o644); err != nil {
		fail(w, err)
		return
	}
	if err := os.Rename(p+".tmp", p); err != nil {
		fail(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, MediaFile{Name: name, Type: mediaTypes[ext], Size: int64(len(body))})
}

func (m *Module) deleteMedia(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if !mediaRe.MatchString(name) {
		fail(w, fmt.Errorf("%w: no such image", ErrNotFound))
		return
	}
	if err := os.Remove(m.mediaPath(name)); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			fail(w, fmt.Errorf("%w: no such image", ErrNotFound))
			return
		}
		fail(w, err)
		return
	}
	m.mu.Lock()
	if m.st.Content.Brand.Logo == name {
		m.st.Content.Brand.Logo = ""
		_ = m.save()
	}
	m.mu.Unlock()
	w.WriteHeader(http.StatusNoContent)
}

var receiptExt = map[string]string{"image/jpeg": ".jpg", "image/png": ".png", "image/webp": ".webp", "application/pdf": ".pdf"}

// getReceipt answers GET /api/v1/landing/orders/{id}/receipt: the file the customer uploaded.
func (m *Module) getReceipt(w http.ResponseWriter, r *http.Request) {
	m.mu.Lock()
	i := m.orderIndex(r.PathValue("id"))
	var o Order
	if i >= 0 {
		o = m.st.Orders[i].Order
	}
	m.mu.Unlock()
	if i < 0 || o.Receipt == nil {
		fail(w, fmt.Errorf("%w: no receipt", ErrNotFound))
		return
	}
	f, err := os.Open(filepath.Join(m.dir, receiptDir, o.ID))
	if err != nil {
		fail(w, fmt.Errorf("%w: no receipt", ErrNotFound))
		return
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		fail(w, err)
		return
	}
	h := w.Header()
	h.Set("Content-Type", o.Receipt.Type)
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Cache-Control", "private, no-store")
	h.Set("Content-Disposition", `inline; filename="comprobante-`+o.Ref+receiptExt[o.Receipt.Type]+`"`)
	http.ServeContent(w, r, "", st.ModTime(), f)
}
