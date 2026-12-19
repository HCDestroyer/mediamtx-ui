package iptv

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func pngBytes(t *testing.T, shade uint8) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 4, 4))
	img.Set(1, 1, color.RGBA{shade, 10, 20, 255})
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestLogoGallery(t *testing.T) {
	m, _ := newModule(t)
	if _, err := m.store.AddLogo("x.svg", []byte(`<svg xmlns="http://www.w3.org/2000/svg"></svg>`)); !errors.Is(err, ErrInvalid) {
		t.Fatalf("an SVG must be refused: %v", err)
	}
	l, err := m.store.AddLogo("C:\\logos\\Canal Local.png", pngBytes(t, 1))
	if err != nil {
		t.Fatal(err)
	}
	if l.Name != "Canal Local" || !strings.HasPrefix(l.Path, logoPrefix) {
		t.Fatalf("stored logo: %+v", l)
	}
	again, _ := m.store.AddLogo("otro nombre.png", pngBytes(t, 1))
	if again.ID != l.ID || again.Name != "otro nombre" {
		t.Fatalf("the same bytes keep one copy and take the newer name: %+v", again)
	}
	if _, err := m.store.SetChannelMeta(ChannelMeta{ServiceID: "noticias", Logo: logoPrefix + strings.Repeat("0", 32)}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("a logo not in the gallery: %v", err)
	}
	if _, err := m.store.SetChannelMeta(ChannelMeta{ServiceID: "noticias", Logo: l.Path}); err != nil {
		t.Fatalf("a gallery logo: %v", err)
	}
	list, _ := m.store.Logos()
	if len(list) != 1 || list[0].Used != 1 {
		t.Fatalf("list: %+v", list)
	}
	// The picture is served without a token, cached for good.
	req := httptest.NewRequest("GET", l.Path, nil)
	req.SetPathValue("hash", l.Hash)
	rec := httptest.NewRecorder()
	m.serveLogo(rec, req)
	if rec.Code != 200 || rec.Header().Get("Content-Type") != "image/png" || !strings.Contains(rec.Header().Get("Cache-Control"), "immutable") {
		t.Fatalf("serve: %d %v", rec.Code, rec.Header())
	}
	// Players get an absolute address on the server they asked.
	if got := logoURL(httptest.NewRequest("GET", "http://tv.example:8080/player_api.php", nil), l.Path, false); got != "http://tv.example:8080"+l.Path {
		t.Fatalf("logoURL: %s", got)
	}
	if err := m.store.DeleteLogo(l.ID); err != nil {
		t.Fatal(err)
	}
	metas, _ := m.store.ChannelMetas([]string{"noticias"})
	if metas["noticias"].Logo != "" {
		t.Fatalf("a deleted logo leaves its channels without one: %q", metas["noticias"].Logo)
	}
}

func TestLogoKeysMatchChannelNames(t *testing.T) {
	for a, b := range map[string]string{"Canal Local HD": "canal-local", "Telenoticias 7": "TELENOTICIAS_7", "Señal Ñandú": "senal nandu"} {
		if logoKey(a) != logoKey(b) {
			t.Errorf("%q and %q should match: %q vs %q", a, b, logoKey(a), logoKey(b))
		}
	}
	if logoSlug("Canal 13 HD", "-") != "canal-13-hd" {
		t.Errorf("slug: %s", logoSlug("Canal 13 HD", "-"))
	}
}

func TestAutoLogosFromTheGalleryAndOutside(t *testing.T) {
	m, _ := newModule(t)
	local, _ := m.store.AddLogo("canal local.png", pngBytes(t, 2))
	outside := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/logos/noticias-24.png" {
			_, _ = w.Write(pngBytes(t, 3))
			return
		}
		http.NotFound(w, r)
	}))
	defer outside.Close()

	rep, err := m.autoLogos(context.Background(), outside.URL+"/logos/{slug}.png", false, true, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !rep.DryRun || len(rep.Matched) != 2 || rep.Imported != 0 {
		t.Fatalf("dry run: %+v", rep)
	}
	if metas, _ := m.store.ChannelMetas([]string{"canal-local"}); metas["canal-local"].Logo != "" {
		t.Fatal("a dry run changes nothing")
	}
	rep, err = m.autoLogos(context.Background(), outside.URL+"/logos/{slug}.png", false, false, nil)
	if err != nil {
		t.Fatal(err)
	}
	if rep.Imported != 1 || len(rep.Matched) != 2 {
		t.Fatalf("apply: %+v", rep)
	}
	metas, _ := m.store.ChannelMetas([]string{"canal-local", "noticias"})
	if metas["canal-local"].Logo != local.Path || !isGalleryLogo(metas["noticias"].Logo) {
		t.Fatalf("assigned: %+v", metas)
	}
	// A second run keeps what is set.
	rep, _ = m.autoLogos(context.Background(), "", false, false, nil)
	if len(rep.Matched) != 0 || rep.Kept < 2 {
		t.Fatalf("second run: %+v", rep)
	}
	if err := validLogoTemplate("ftp://x/{slug}"); err == nil {
		t.Fatal("only http(s)")
	}
	if err := validLogoTemplate("https://x/logo.png"); err == nil {
		t.Fatal("a placeholder is needed")
	}
}

func TestAutoLogosBySimilarName(t *testing.T) {
	m, _ := newModule(t)
	l, _ := m.store.AddLogo("MX Noticias 24 logo.png", pngBytes(t, 2))
	rep, err := m.autoLogos(context.Background(), "", false, true, nil)
	if err != nil {
		t.Fatal(err)
	}
	var got *LogoMatch
	for i := range rep.Matched {
		if rep.Matched[i].ServiceID == "noticias" {
			got = &rep.Matched[i]
		}
	}
	if got == nil || got.Logo != l.Path || got.Score < 75 {
		t.Fatalf("similar name: %+v", rep)
	}
	// Turned down: the channel stays as it is.
	rep, _ = m.autoLogos(context.Background(), "", false, false, []string{"noticias"})
	if metas, _ := m.store.ChannelMetas([]string{"noticias"}); metas["noticias"].Logo != "" || len(rep.Matched) != 0 {
		t.Fatalf("excluded channel changed: %+v %+v", metas, rep)
	}
	// A logo another channel has is not offered again.
	if _, err := m.store.SetChannelMeta(ChannelMeta{ServiceID: "canal-local", Logo: l.Path}); err != nil {
		t.Fatal(err)
	}
	if rep, _ = m.autoLogos(context.Background(), "", false, true, nil); len(rep.Matched) != 0 {
		t.Fatalf("a used logo went to another channel: %+v", rep.Matched)
	}
}
