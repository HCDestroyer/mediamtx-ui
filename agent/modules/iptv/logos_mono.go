package iptv

import (
	"bytes"
	"errors"
	"image"
	"image/png"
	"strings"
	"sync"

	_ "image/jpeg" // the gallery takes PNG, JPEG and WebP (messageImageTypes)

	xdraw "golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
)

// Black-and-white logos: with Config.MonoLogos on, Nodo hands every player the gallery's logos in black and white,
// so a lineup of logos in many colours looks like one set. The gallery keeps the original: the grey copy has an
// address of its own (logoMonoQuery), made on the first request and kept in memory, so turning the option off
// brings the colours back at once and the players' caches (logos are cached for good) never mix the two.

// logoMonoQuery marks the black-and-white copy of a gallery logo: /nodo/v1/logos/{hash}?bn=1.
const logoMonoQuery = "?bn=1"

// maxMonoSide is the largest side of a grey copy: a channel logo is drawn at a few hundred pixels at most.
const maxMonoSide = 512

// maxMonoCache bounds the copies kept in memory (a gallery has a few hundred logos).
const maxMonoCache = 2000

type monoCache struct {
	mu   sync.Mutex
	data map[string][]byte
}

func (c *monoCache) get(hash string) ([]byte, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	b, ok := c.data[hash]
	return b, ok
}

func (c *monoCache) put(hash string, b []byte) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.data == nil || len(c.data) >= maxMonoCache {
		c.data = map[string][]byte{} // a hash names the same bytes for good: starting over only costs a conversion
	}
	c.data[hash] = b
}

// monoLogo is the gallery logo of that hash in black and white, as a PNG.
func (m *Module) monoLogo(hash string, data []byte) ([]byte, error) {
	if b, ok := m.mono.get(hash); ok {
		return b, nil
	}
	b, err := grayPNG(data)
	if err != nil {
		return nil, err
	}
	m.mono.put(hash, b)
	return b, nil
}

// grayPNG turns a PNG, JPEG or WebP into a grey PNG that keeps its transparency, no larger than maxMonoSide.
func grayPNG(data []byte) ([]byte, error) {
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > 8192 || cfg.Height > 8192 {
		return nil, errors.New("logo size out of range")
	}
	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	w, h := cfg.Width, cfg.Height
	if w > maxMonoSide || h > maxMonoSide {
		if w >= h {
			w, h = maxMonoSide, max(1, h*maxMonoSide/w)
		} else {
			w, h = max(1, w*maxMonoSide/h), maxMonoSide
		}
	}
	rgba := image.NewNRGBA(image.Rect(0, 0, w, h))
	xdraw.CatmullRom.Scale(rgba, rgba.Bounds(), src, src.Bounds(), xdraw.Src, nil)
	for i := 0; i < len(rgba.Pix); i += 4 {
		p := rgba.Pix[i : i+4 : i+4]
		// Rec. 601 luma on the colour as stored (NRGBA is not premultiplied, so the alpha stays apart).
		y := (299*uint32(p[0]) + 587*uint32(p[1]) + 114*uint32(p[2]) + 500) / 1000
		p[0], p[1], p[2] = uint8(y), uint8(y), uint8(y)
	}
	var out bytes.Buffer
	enc := png.Encoder{CompressionLevel: png.BestCompression}
	if err := enc.Encode(&out, opaqueOrNot(rgba)); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// opaqueOrNot stores a logo without transparency as plain grey, a smaller file.
func opaqueOrNot(img *image.NRGBA) image.Image {
	for i := 3; i < len(img.Pix); i += 4 {
		if img.Pix[i] != 0xff {
			return img
		}
	}
	g := image.NewGray(img.Bounds())
	for i, j := 0, 0; i < len(img.Pix); i, j = i+4, j+1 {
		g.Pix[j] = img.Pix[i]
	}
	return g
}

// galleryLogoURL is a channel's logo as it goes to the players: with black-and-white logos on, a gallery logo points
// at its grey copy. Outside addresses go as they are (Nodo does not fetch them; the gallery can bring them in once).
func galleryLogoURL(logo string, mono bool) string {
	if mono && isGalleryLogo(logo) && !strings.Contains(logo, "?") {
		return logo + logoMonoQuery
	}
	return logo
}
