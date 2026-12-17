package slate

import (
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"io"
	"math"
	"sync"

	xdraw "golang.org/x/image/draw"
	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
)

// The card is drawn here, not by FFmpeg: drawtext needs libfreetype and a font on disk, which old hosts lack, and
// the text then silently disappeared. The fonts (Go Regular and Go Bold, BSD licence) are compiled in.

// Backgrounds of the card.
const (
	BgDark     = "dark"     // the plain dark card (default)
	BgBars     = "bars"     // colour bars
	BgGradient = "gradient" // a soft diagonal gradient
	BgGrid     = "grid"     // an alignment grid with a centre circle
)

// Backgrounds lists the backgrounds in the order the panel shows them.
var Backgrounds = []string{BgDark, BgBars, BgGradient, BgGrid}

// ValidBackground reports whether b names a background ("" is the default).
func ValidBackground(b string) bool {
	if b == "" {
		return true
	}
	for _, x := range Backgrounds {
		if x == b {
			return true
		}
	}
	return false
}

const cardW, cardH = 1280, 720

var (
	fontsOnce           sync.Once
	titleFont, textFont *opentype.Font
	fontsErr            error
)

func loadFonts() error {
	fontsOnce.Do(func() {
		if titleFont, fontsErr = opentype.Parse(gobold.TTF); fontsErr != nil {
			return
		}
		textFont, fontsErr = opentype.Parse(goregular.TTF)
	})
	return fontsErr
}

// RenderCard draws the card of a spec (background, channel name, text) as a 1280x720 picture.
func RenderCard(sp Spec) (*image.RGBA, error) { return render(sp, nil) }

// RenderPicture draws a spec over an uploaded picture: the picture fitted into 1280x720 on black, with the title and
// the text on a band across its lower part (where they hide the least of it), unless the spec hides them.
func RenderPicture(sp Spec, pic image.Image) (*image.RGBA, error) { return render(sp, pic) }

func render(sp Spec, pic image.Image) (*image.RGBA, error) {
	if err := loadFonts(); err != nil {
		return nil, err
	}
	img := image.NewRGBA(image.Rect(0, 0, cardW, cardH))
	titleY, textY := cardH/2-40, cardH/2+45 // baselines on the card: the middle
	if pic == nil {
		paintBackground(img, sp.Background)
	} else {
		fitPicture(img, pic)
		if sp.HideText {
			return img, nil
		}
		titleY, textY = lowerTitleY, lowerTextY
	}
	if err := drawText(img, sp, titleY, textY); err != nil {
		return nil, err
	}
	return img, nil
}

// Baselines of the title and the text over a picture or a video: the lower third, where they hide the least of it.
const lowerTitleY, lowerTextY = cardH - 160, cardH - 75

// RenderTextLayer draws only the band with the title and the text, on a transparent 1280x720 picture, for FFmpeg to
// lay over a video.
func RenderTextLayer(sp Spec) (*image.RGBA, error) {
	if err := loadFonts(); err != nil {
		return nil, err
	}
	img := image.NewRGBA(image.Rect(0, 0, cardW, cardH))
	if err := drawText(img, sp, lowerTitleY, lowerTextY); err != nil {
		return nil, err
	}
	return img, nil
}

// drawText draws the title and the text with their baselines at titleY and textY.
func drawText(img *image.RGBA, sp Spec, titleY, textY int) error {
	// The text sits on a translucent band, so it reads on every background, picture and video.
	band := image.Rect(0, titleY-90, cardW, textY+45)
	draw.Draw(img, band, &image.Uniform{color.RGBA{0, 0, 0, 150}}, image.Point{}, draw.Over)
	if err := drawCentered(img, titleFont, sp.Name, 72, titleY, color.White); err != nil {
		return err
	}
	return drawCentered(img, textFont, sp.Text, 40, textY, color.RGBA{0xcb, 0xd5, 0xe1, 0xff})
}

// fitPicture paints pic as large as it fits in dst, centred, keeping its proportions, on black: what FFmpeg's
// scale+pad did when it was handed the picture itself.
func fitPicture(dst *image.RGBA, pic image.Image) {
	draw.Draw(dst, dst.Bounds(), &image.Uniform{color.Black}, image.Point{}, draw.Src)
	b := pic.Bounds()
	if b.Dx() <= 0 || b.Dy() <= 0 {
		return
	}
	w, h := cardW, b.Dy()*cardW/b.Dx()
	if h > cardH {
		w, h = b.Dx()*cardH/b.Dy(), cardH
	}
	r := image.Rect((cardW-w)/2, (cardH-h)/2, (cardW-w)/2+w, (cardH-h)/2+h)
	xdraw.CatmullRom.Scale(dst, r, pic, b, xdraw.Over, nil)
}

func writePNG(w io.Writer, img image.Image) error {
	return (&png.Encoder{CompressionLevel: png.BestSpeed}).Encode(w, img)
}

// PreviewWidth and PreviewHeight are the size of the picture the panel shows.
const PreviewWidth, PreviewHeight = 480, 270

// writePreview writes a small copy of a frame, for the panel to show what the channel will carry.
func writePreview(w io.Writer, img image.Image) error {
	small := image.NewRGBA(image.Rect(0, 0, PreviewWidth, PreviewHeight))
	xdraw.ApproxBiLinear.Scale(small, small.Bounds(), img, img.Bounds(), xdraw.Src, nil)
	return writePNG(w, small)
}

func paintBackground(img *image.RGBA, bg string) {
	switch bg {
	case BgBars:
		// The seven bars of the classic pattern (75 %), with a dark strip under them.
		bars := []color.RGBA{{191, 191, 191, 255}, {191, 191, 0, 255}, {0, 191, 191, 255}, {0, 191, 0, 255},
			{191, 0, 191, 255}, {191, 0, 0, 255}, {0, 0, 191, 255}}
		w := cardW / len(bars)
		for i, c := range bars {
			x1 := (i + 1) * w
			if i == len(bars)-1 {
				x1 = cardW
			}
			draw.Draw(img, image.Rect(i*w, 0, x1, cardH*3/4), &image.Uniform{c}, image.Point{}, draw.Src)
		}
		draw.Draw(img, image.Rect(0, cardH*3/4, cardW, cardH), &image.Uniform{color.RGBA{16, 16, 16, 255}}, image.Point{}, draw.Src)
	case BgGradient:
		from, to := color.RGBA{0x1e, 0x3a, 0x8a, 255}, color.RGBA{0x0f, 0x76, 0x6e, 255}
		for y := 0; y < cardH; y++ {
			for x := 0; x < cardW; x++ {
				t := float64(x+y) / float64(cardW+cardH)
				img.SetRGBA(x, y, color.RGBA{lerp(from.R, to.R, t), lerp(from.G, to.G, t), lerp(from.B, to.B, t), 255})
			}
		}
	case BgGrid:
		draw.Draw(img, img.Bounds(), &image.Uniform{color.RGBA{0x11, 0x18, 0x27, 255}}, image.Point{}, draw.Src)
		line := color.RGBA{0x47, 0x55, 0x69, 255}
		for x := 0; x < cardW; x += 80 {
			for y := 0; y < cardH; y++ {
				img.SetRGBA(x, y, line)
			}
		}
		for y := 0; y < cardH; y += 80 {
			for x := 0; x < cardW; x++ {
				img.SetRGBA(x, y, line)
			}
		}
		// A centre circle, as on a test card.
		cx, cy, r := cardW/2, cardH/2, 300
		for a := 0; a < 3600; a++ {
			x, y := circlePoint(cx, cy, r, a)
			img.SetRGBA(x, y, color.RGBA{0x94, 0xa3, 0xb8, 255})
			x, y = circlePoint(cx, cy, r+1, a)
			img.SetRGBA(x, y, color.RGBA{0x94, 0xa3, 0xb8, 255})
		}
	default: // dark
		draw.Draw(img, img.Bounds(), &image.Uniform{color.RGBA{0x0f, 0x17, 0x2a, 255}}, image.Point{}, draw.Src)
	}
}

func circlePoint(cx, cy, r, tenths int) (int, int) {
	a := float64(tenths) / 1800 * math.Pi
	return cx + int(math.Round(float64(r)*math.Cos(a))), cy + int(math.Round(float64(r)*math.Sin(a)))
}

func lerp(a, b uint8, t float64) uint8 { return uint8(float64(a) + (float64(b)-float64(a))*t) }

// drawCentered draws a line centred horizontally with its baseline at y, shrinking the size until it fits.
func drawCentered(img *image.RGBA, f *opentype.Font, s string, size float64, y int, c color.Color) error {
	if s == "" {
		return nil
	}
	for ; size >= 12; size -= 4 {
		face, err := opentype.NewFace(f, &opentype.FaceOptions{Size: size, DPI: 72, Hinting: font.HintingFull})
		if err != nil {
			return fmt.Errorf("slate font: %w", err)
		}
		d := &font.Drawer{Dst: img, Src: image.NewUniform(c), Face: face}
		w := d.MeasureString(s).Ceil()
		if w <= cardW-80 || size-4 < 12 {
			d.Dot = fixed.P((cardW-w)/2, y)
			d.DrawString(s)
			_ = face.Close()
			return nil
		}
		_ = face.Close()
	}
	return nil
}
