package slate

import (
	"bytes"
	"context"
	"image"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// brightIn counts near-white pixels in r: the title is white, no background is.
func brightIn(img image.Image, r image.Rectangle) int {
	n := 0
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			cr, cg, cb, _ := img.At(x, y).RGBA()
			if cr > 0xf000 && cg > 0xf000 && cb > 0xf000 {
				n++
			}
		}
	}
	return n
}

func TestRenderCardDrawsTheTitleOnEveryBackground(t *testing.T) {
	titleBand := image.Rect(0, cardH/2-110, cardW, cardH/2-20)
	for _, bg := range Backgrounds {
		img, err := RenderCard(Spec{Name: "Deportes HD", Text: "Volvemos enseguida", Background: bg})
		if err != nil {
			t.Fatal(err)
		}
		if n := brightIn(img, titleBand); n < 2000 {
			t.Fatalf("%s: the title left %d white pixels", bg, n)
		}
		empty, _ := RenderCard(Spec{Background: bg})
		if n := brightIn(empty, titleBand); n != 0 {
			t.Fatalf("%s: %d white pixels without a title", bg, n)
		}
		if dir := os.Getenv("SLATE_PREVIEW"); dir != "" {
			f, _ := os.Create(filepath.Join(dir, bg+".png"))
			_ = png.Encode(f, img)
			f.Close()
		}
	}
}

func TestRenderCardShrinksLongLines(t *testing.T) {
	long := strings.Repeat("W", MaxName)
	img, err := RenderCard(Spec{Name: long, Text: strings.Repeat("M", MaxText)})
	if err != nil {
		t.Fatal(err)
	}
	// Nothing drawn in the 30-pixel margins: the text was made smaller to fit.
	if n := brightIn(img, image.Rect(0, 0, 30, cardH)) + brightIn(img, image.Rect(cardW-30, 0, cardW, cardH)); n != 0 {
		t.Fatalf("%d white pixels in the margins", n)
	}
	if brightIn(img, image.Rect(0, cardH/2-110, cardW, cardH/2-20)) < 2000 {
		t.Fatal("the long title was not drawn")
	}
}

func TestResolveTitleAndBackground(t *testing.T) {
	def := Settings{Enabled: true, Background: BgBars}
	sp, ok := Resolve(nil, def, "Canal 5")
	if !ok || sp.Name != "Canal 5" || sp.Background != BgBars || sp.Text != DefaultText {
		t.Fatalf("%+v", sp)
	}
	sp, _ = Resolve(&Channel{Title: "Volvemos pronto"}, def, "Canal 5") // follows the default, own title
	if sp.Name != "Volvemos pronto" || sp.Background != BgBars {
		t.Fatalf("%+v", sp)
	}
	sp, _ = Resolve(&Channel{Mode: On}, Settings{}, "Canal 5")
	if sp.Background != BgDark {
		t.Fatalf("%+v", sp)
	}
	sp, _ = Resolve(&Channel{Mode: On, Background: BgGrid, Image: "0123456789abcdef.png"}, Settings{}, "C")
	if sp.Background != "" {
		t.Fatalf("a picture is the whole card: %+v", sp)
	}
	a, _ := Resolve(&Channel{Mode: On, Background: BgGrid}, Settings{}, "C")
	b, _ := Resolve(&Channel{Mode: On, Background: BgBars}, Settings{}, "C")
	if a.Key() == b.Key() {
		t.Fatal("the background is not part of the clip key")
	}
}

func TestValidateBackgroundAndTitle(t *testing.T) {
	for _, c := range []Channel{
		{Background: "plaid"},
		{Title: strings.Repeat("x", MaxName+1)},
		{Title: "a\nb"},
	} {
		if err := c.Validate(); err == nil {
			t.Fatalf("%+v accepted", c)
		}
	}
	if err := (Settings{Background: "plaid"}).Validate(); err == nil {
		t.Fatal("bad default background accepted")
	}
	for _, bg := range append([]string{""}, Backgrounds...) {
		if err := (&Channel{Mode: On, Background: bg, Title: "Señal ñ"}).Validate(); err != nil {
			t.Fatal(err)
		}
	}
}

// The clip FFmpeg builds shows the drawn card: its first frame has the white title in the middle.
func TestClipShowsTheCard(t *testing.T) {
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg not installed")
	}
	dir := t.TempDir()
	s, err := Open(dir, ffmpeg)
	if err != nil {
		t.Fatal(err)
	}
	sp, _ := Resolve(&Channel{Mode: On, Background: BgBars}, Settings{}, "Deportes HD")
	res, err := s.Ensure(context.Background(), sp)
	if err != nil || res.Note != "" {
		t.Fatalf("%+v %v", res, err)
	}
	frame, err := exec.Command(ffmpeg, "-hide_banner", "-loglevel", "error", "-i", res.Path, "-frames:v", "1", "-f", "image2pipe", "-vcodec", "png", "-").Output()
	if err != nil {
		t.Fatal(err)
	}
	img, err := png.Decode(bytes.NewReader(frame))
	if err != nil {
		t.Fatal(err)
	}
	if n := brightIn(img, image.Rect(0, cardH/2-110, cardW, cardH/2-20)); n < 1000 {
		t.Fatalf("the title is not in the clip (%d white pixels)", n)
	}
}

// The agent's text and background are universal: a channel with its own slate only overrides what it fills in.
func TestChannelTakesTheUniversalTextAndBackground(t *testing.T) {
	def := Settings{Text: "Volvemos enseguida", Background: BgGradient}
	sp, _ := Resolve(&Channel{Mode: On}, def, "Canal 5")
	if sp.Text != "Volvemos enseguida" || sp.Background != BgGradient || sp.Name != "Canal 5" {
		t.Fatalf("%+v", sp)
	}
	sp, _ = Resolve(&Channel{Mode: On, Text: "Propio", Background: BgBars, Title: "C5"}, def, "Canal 5")
	if sp.Text != "Propio" || sp.Background != BgBars || sp.Name != "C5" {
		t.Fatalf("%+v", sp)
	}
	sp, _ = Resolve(&Channel{Mode: On}, Settings{}, "Canal 5")
	if sp.Text != DefaultText || sp.Background != BgDark {
		t.Fatalf("%+v", sp)
	}
}
