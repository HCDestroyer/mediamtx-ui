package iptv

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestWebTVIsServed(t *testing.T) {
	m, _ := newModule(t)
	h := m.Handler()
	get := func(p string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, p, nil))
		return w
	}
	if w := get("/tv"); w.Code != http.StatusFound || w.Header().Get("Location") != "/tv/" {
		t.Fatalf("%d %s", w.Code, w.Header().Get("Location"))
	}
	w := get("/tv/")
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "Nodo Play") || !strings.Contains(w.Header().Get("Content-Security-Policy"), "script-src 'self'") {
		t.Fatalf("%d", w.Code)
	}
	// The page asks for its own files with the version of the app, and those are kept for long.
	page := w.Body.String()
	i := strings.Index(page, `src="tv.js?v=`)
	if i < 0 || !strings.Contains(page, `href="tv.css?v=`) || w.Header().Get("Cache-Control") != "no-cache" {
		t.Fatalf("page not versioned: %q", w.Header().Get("Cache-Control"))
	}
	src := page[i+5 : i+5+strings.Index(page[i+5:], `"`)]
	if w := get("/tv/" + src); w.Code != http.StatusOK || !strings.Contains(w.Header().Get("Cache-Control"), "immutable") {
		t.Fatalf("%s: %d %q", src, w.Code, w.Header().Get("Cache-Control"))
	}
	if w := get("/tv/tv.js?v=old"); strings.Contains(w.Header().Get("Cache-Control"), "immutable") {
		t.Fatal("another version is kept for long")
	}
	for _, f := range []string{"tv.js", "tv.css", "hls.light.min.js", "qrcode.js", "nunito-latin.woff2", "THIRD_PARTY_HLSJS_LICENSE.txt", "THIRD_PARTY_QRCODE_LICENSE.txt", "THIRD_PARTY_NUNITO_LICENSE.txt"} {
		if w := get("/tv/" + f); w.Code != http.StatusOK {
			t.Errorf("%s: %d", f, w.Code)
		}
	}
	if w := get("/tv/nada.js"); w.Code != http.StatusNotFound {
		t.Fatal(w.Code)
	}
	// The Xtream short form keeps working beside it.
	if w := get("/a/b/1.ts"); w.Code == http.StatusOK {
		t.Fatal("unexpected")
	}
}
