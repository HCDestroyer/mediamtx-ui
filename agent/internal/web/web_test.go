package web

import (
	"compress/gzip"
	"crypto/sha256"
	"encoding/base64"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"testing/fstest"
)

func site() http.Handler {
	return NewHandler(fstest.MapFS{
		"index.html":         {Data: []byte("<!doctype html><title>Nodo</title>" + strings.Repeat("x", 1000))},
		"assets/app-1a2b.js": {Data: []byte(strings.Repeat("console.log(1);", 100))},
		"icon.png":           {Data: []byte{0x89, 'P', 'N', 'G'}},
	})
}

func get(h http.Handler, target string, headers map[string]string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, target, nil)
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestServesIndexAtRootAndForClientRoutes(t *testing.T) {
	for _, target := range []string{"/", "/index.html", "/channels/canal63", "/services"} {
		rec := get(site(), target, nil)
		if rec.Code != 200 || !strings.Contains(rec.Body.String(), "<title>Nodo</title>") {
			t.Errorf("%s: code %d", target, rec.Code)
		}
		if cc := rec.Header().Get("Cache-Control"); cc != "no-cache" {
			t.Errorf("%s: index must be revalidated, got %q", target, cc)
		}
	}
}

func TestMissingFileWithExtensionIs404(t *testing.T) {
	if rec := get(site(), "/assets/missing.js", nil); rec.Code != 404 {
		t.Fatalf("code %d", rec.Code)
	}
}

func TestHashedAssetsAreImmutableWithTheRightType(t *testing.T) {
	rec := get(site(), "/assets/app-1a2b.js", nil)
	if rec.Code != 200 || !strings.Contains(rec.Header().Get("Cache-Control"), "immutable") {
		t.Fatalf("code %d cache %q", rec.Code, rec.Header().Get("Cache-Control"))
	}
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/javascript") {
		t.Fatalf("content type %q", ct)
	}
}

func TestGzipOnlyWhenAccepted(t *testing.T) {
	plain := get(site(), "/assets/app-1a2b.js", nil)
	if plain.Header().Get("Content-Encoding") != "" {
		t.Fatal("must not compress without Accept-Encoding")
	}
	zipped := get(site(), "/assets/app-1a2b.js", map[string]string{"Accept-Encoding": "br, gzip"})
	if zipped.Header().Get("Content-Encoding") != "gzip" {
		t.Fatal("expected gzip")
	}
	zr, err := gzip.NewReader(zipped.Body)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(zr)
	if string(body) != plain.Body.String() {
		t.Fatal("decompressed body differs")
	}
	refused := get(site(), "/assets/app-1a2b.js", map[string]string{"Accept-Encoding": "gzip;q=0"})
	if refused.Header().Get("Content-Encoding") != "" {
		t.Fatal("gzip;q=0 means refused")
	}
	if get(site(), "/icon.png", map[string]string{"Accept-Encoding": "gzip"}).Header().Get("Content-Encoding") != "" {
		t.Fatal("binary files are not compressed")
	}
}

func TestConditionalRequest(t *testing.T) {
	first := get(site(), "/", nil)
	again := get(site(), "/", map[string]string{"If-None-Match": first.Header().Get("ETag")})
	if again.Code != http.StatusNotModified || again.Body.Len() != 0 {
		t.Fatalf("code %d", again.Code)
	}
}

func TestRejectsWrites(t *testing.T) {
	rec := httptest.NewRecorder()
	site().ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/", nil))
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("code %d", rec.Code)
	}
}

func TestPathTraversalStaysInside(t *testing.T) {
	rec := get(site(), "/../../etc/passwd", nil)
	if strings.Contains(rec.Body.String(), "root:") {
		t.Fatal("escaped the root")
	}
}

// The built panel is committed so `go build` alone yields the full installable. If this fails, run
// scripts/build-agent.sh --panel-only and commit agent/internal/web/dist.
func TestEmbeddedPanelIsTheRealApp(t *testing.T) {
	rec := get(Handler("full"), "/", nil)
	body := rec.Body.String()
	if rec.Code != 200 || !strings.Contains(body, `id="root"`) {
		t.Fatalf("embedded index.html is not the panel (code %d)", rec.Code)
	}
	m := regexp.MustCompile(`assets/[^"]+\.js`).FindString(body)
	if m == "" {
		t.Fatal("index.html references no script")
	}
	if rec := get(Handler("full"), "/"+m, nil); rec.Code != 200 {
		t.Fatalf("%s: code %d (stale or partial dist)", m, rec.Code)
	}
}

// The radio edition shows its own brand: this fails when index.html changes and dress no longer finds its places.
func TestRadioEditionHasItsOwnBrand(t *testing.T) {
	radio, full := Handler("radio"), Handler("full")
	page := get(radio, "/", nil).Body.String()
	for _, want := range []string{`<html lang="es" data-product="radio"`, "<title>Nodo Radio</title>", `/favicon-radio.svg"`} {
		if !strings.Contains(page, want) {
			t.Errorf("the radio panel lacks %s", want)
		}
	}
	if rec := get(radio, "/favicon-radio.svg", nil); rec.Code != 200 {
		t.Errorf("its icon: code %d", rec.Code)
	}
	if page := get(full, "/", nil).Body.String(); strings.Contains(page, "adio") {
		t.Error("the full edition shows the radio brand")
	}
}

func TestThePageCarriesItsPolicy(t *testing.T) {
	index := "<html><script>\r\n  var a = 1;\r\n</script><script type=\"module\" src=\"/assets/a.js\"></script></html>"
	h := NewHandler(fstest.MapFS{"index.html": {Data: []byte(index)}, "assets/a.js": {Data: []byte("1")}})
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/canales", nil))
	csp := w.Header().Get("Content-Security-Policy")
	sum := sha256.Sum256([]byte("\n  var a = 1;\n"))
	if !strings.Contains(csp, "script-src 'self' 'sha256-"+base64.StdEncoding.EncodeToString(sum[:])+"';") {
		t.Fatalf("the page's own script would not run: %s", csp)
	}
	if script := strings.Split(strings.Split(csp, "script-src")[1], ";")[0]; strings.Contains(script, "unsafe") || strings.Contains(script, "*") {
		t.Fatalf("anything runs: %s", script)
	}
	for k, v := range map[string]string{"X-Frame-Options": "DENY", "Referrer-Policy": "no-referrer"} {
		if w.Header().Get(k) != v {
			t.Errorf("%s: %q", k, w.Header().Get(k))
		}
	}
	w = httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/assets/a.js", nil))
	if w.Header().Get("Content-Security-Policy") != "" {
		t.Error("a script needs no policy of its own")
	}
}
