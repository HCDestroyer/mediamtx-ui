package iptv

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestMonoLogosTurnTheGalleryGrey(t *testing.T) {
	m, _ := newModule(t)
	seed(t, m, 2)
	// A red logo with a transparent corner, larger than the grey copy may be.
	img := image.NewNRGBA(image.Rect(0, 0, 1024, 512))
	for i := 0; i < len(img.Pix); i += 4 {
		img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = 220, 30, 30, 255
	}
	img.SetNRGBA(0, 0, color.NRGBA{0, 0, 255, 0})
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	l, err := m.store.AddLogo("rojo.png", b.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.store.SetChannelMeta(ChannelMeta{ServiceID: "noticias", Logo: l.Path}); err != nil {
		t.Fatal(err)
	}
	h := m.Handler()
	streams := func() string {
		return get(t, h, "/player_api.php?username=abonado-1&password=clave-segura&action=get_live_streams", "10.0.0.5").Body.String()
	}
	if s := streams(); strings.Contains(s, logoMonoQuery) {
		t.Fatalf("off: the logos keep their colours: %s", s)
	}

	cfg := m.config()
	cfg.MonoLogos = true
	if _, err := m.setConfig(cfg); err != nil {
		t.Fatal(err)
	}
	s := streams()
	if !strings.Contains(s, l.Path+logoMonoQuery) {
		t.Fatalf("on: a gallery logo points at its grey copy: %s", s)
	}
	if !strings.Contains(s, "https://example.com/l.png") || strings.Contains(s, "https://example.com/l.png"+logoMonoQuery) {
		t.Fatalf("an outside logo goes as it is: %s", s)
	}
	m3u := get(t, h, "/get.php?username=abonado-1&password=clave-segura&type=m3u_plus", "10.0.0.5").Body.String()
	if !strings.Contains(m3u, l.Path+logoMonoQuery) {
		t.Fatalf("the M3U list too: %s", m3u)
	}

	// The grey copy: a PNG, no larger than maxMonoSide, grey, keeping the transparency. The original stays.
	req := httptest.NewRequest("GET", l.Path+logoMonoQuery, nil)
	req.SetPathValue("hash", l.Hash)
	rec := httptest.NewRecorder()
	m.serveLogo(rec, req)
	if rec.Code != 200 || rec.Header().Get("Content-Type") != "image/png" {
		t.Fatalf("grey copy: %d %v", rec.Code, rec.Header())
	}
	grey, err := png.Decode(rec.Body)
	if err != nil {
		t.Fatal(err)
	}
	if bd := grey.Bounds(); bd.Dx() != maxMonoSide || bd.Dy() != maxMonoSide/2 {
		t.Fatalf("size: %v", bd)
	}
	r, g, bl, a := grey.At(100, 100).RGBA()
	if r != g || g != bl || a != 0xffff {
		t.Fatalf("not grey: %d %d %d %d", r, g, bl, a)
	}
	if _, _, _, a := grey.At(0, 0).RGBA(); a == 0xffff {
		t.Fatal("the transparent corner must stay transparent")
	}
	req = httptest.NewRequest("GET", l.Path, nil)
	req.SetPathValue("hash", l.Hash)
	rec = httptest.NewRecorder()
	m.serveLogo(rec, req)
	if !bytes.Equal(rec.Body.Bytes(), b.Bytes()) {
		t.Fatal("the gallery keeps the original")
	}
}

func TestGrayPNGRefusesWhatIsNotAPicture(t *testing.T) {
	if _, err := grayPNG([]byte("not a picture")); err == nil {
		t.Fatal("garbage must fail")
	}
}
