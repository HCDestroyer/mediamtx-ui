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
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "Nodo TV") || !strings.Contains(w.Header().Get("Content-Security-Policy"), "script-src 'self'") {
		t.Fatalf("%d", w.Code)
	}
	for _, f := range []string{"tv.js", "tv.css", "hls.light.min.js", "THIRD_PARTY_HLSJS_LICENSE.txt"} {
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
