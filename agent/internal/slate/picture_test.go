package slate

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"os/exec"
	"testing"
)

// lowerBand is where the title goes over a picture.
var lowerBand = image.Rect(0, cardH-230, cardW, cardH-120)

// solidPNG is a picture of one colour with no white in it, so every white pixel of a frame is text.
func solidPNG(t *testing.T, w, h int, c color.RGBA) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, c)
		}
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// A waiting screen with a picture still carries the channel's title and text (unless asked not to).
func TestFrameDrawsTheTextOverThePicture(t *testing.T) {
	s, _ := Open(t.TempDir(), "ffmpeg")
	blue := color.RGBA{0x20, 0x40, 0xa0, 255}
	id, err := s.SaveImage(solidPNG(t, 640, 360, blue))
	if err != nil {
		t.Fatal(err)
	}
	sp, ok := Resolve(&Channel{Mode: On, Image: id, Text: "Volvemos enseguida"}, Settings{}, "Deportes HD")
	if !ok || sp.Image != id || sp.HideText {
		t.Fatalf("%+v", sp)
	}
	img, err := s.Frame(sp)
	if err != nil {
		t.Fatal(err)
	}
	if n := brightIn(img, lowerBand); n < 2000 {
		t.Fatalf("the title left %d white pixels over the picture", n)
	}
	if got := img.RGBAAt(cardW/2, cardH/4); got != blue {
		t.Fatalf("the picture is not behind the text: %v", got)
	}

	sp.HideText = true
	bare, err := s.Frame(sp)
	if err != nil {
		t.Fatal(err)
	}
	if n := brightIn(bare, bare.Bounds()); n != 0 {
		t.Fatalf("%d white pixels with the text hidden", n)
	}

	// The preview the panel shows is the same frame, small.
	var buf bytes.Buffer
	if err := s.WritePreview(&buf, Spec{Name: "Deportes HD", Text: "t", Image: id}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Frame(Spec{Name: "x", Image: "0123456789abcdef.png"}); err == nil {
		t.Fatal("a missing picture must be an error")
	}
}

// A picture of another shape is fitted into the frame, keeping its proportions, on black.
func TestRenderPictureKeepsTheProportions(t *testing.T) {
	tall := image.NewRGBA(image.Rect(0, 0, 100, 400))
	for y := 0; y < 400; y++ {
		for x := 0; x < 100; x++ {
			tall.SetRGBA(x, y, color.RGBA{200, 0, 0, 255})
		}
	}
	img, err := RenderPicture(Spec{HideText: true}, tall)
	if err != nil {
		t.Fatal(err)
	}
	if got := img.RGBAAt(cardW/2, cardH/2); got.R != 200 {
		t.Fatalf("centre %v", got)
	}
	if got := img.RGBAAt(20, cardH/2); got != (color.RGBA{0, 0, 0, 255}) {
		t.Fatalf("side %v", got)
	}
}

func TestResolveHideTextAndTheGeneralPicture(t *testing.T) {
	const pic = "0123456789abcdef.png"
	def := Settings{Enabled: true, Image: pic, HideText: true, Text: "Universal"}
	// A channel following the agent gets its picture and its choice.
	if sp, _ := Resolve(nil, def, "C"); sp.Image != pic || !sp.HideText {
		t.Fatalf("%+v", sp)
	}
	// A channel of its own with the general background gets the agent's picture too.
	if sp, _ := Resolve(&Channel{Mode: On}, def, "C"); sp.Image != pic || !sp.HideText || sp.Background != "" || sp.Text != "Universal" {
		t.Fatalf("%+v", sp)
	}
	// Its own picture keeps its own choice.
	if sp, _ := Resolve(&Channel{Mode: On, Image: "fedcba9876543210.jpg"}, def, "C"); sp.HideText {
		t.Fatalf("%+v", sp)
	}
	// Its own background draws the card: there is nothing to hide the text in front of.
	if sp, _ := Resolve(&Channel{Mode: On, Background: BgBars, HideText: true}, def, "C"); sp.Image != "" || sp.HideText {
		t.Fatalf("%+v", sp)
	}
	a := Spec{Name: "A", Text: "t", Image: pic}
	b := a
	b.HideText = true
	if a.Key() == b.Key() {
		t.Fatal("hiding the text must be another clip")
	}
}

// The clip FFmpeg builds from a picture shows the title over it, or the picture alone when the text is hidden.
func TestClipShowsTheTextOverThePicture(t *testing.T) {
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg not installed")
	}
	s, _ := Open(t.TempDir(), ffmpeg)
	if err := s.Available(); err != nil {
		t.Skip(err)
	}
	id, err := s.SaveImage(solidPNG(t, 640, 360, color.RGBA{0x20, 0x40, 0xa0, 255}))
	if err != nil {
		t.Fatal(err)
	}
	firstFrame := func(sp Spec) image.Image {
		t.Helper()
		res, err := s.Ensure(context.Background(), sp)
		if err != nil || res.Note != "" {
			t.Fatalf("%+v %v", res, err)
		}
		out, err := exec.Command(ffmpeg, "-hide_banner", "-loglevel", "error", "-i", res.Path, "-frames:v", "1", "-f", "image2pipe", "-vcodec", "png", "-").Output()
		if err != nil {
			t.Fatal(err)
		}
		img, err := png.Decode(bytes.NewReader(out))
		if err != nil {
			t.Fatal(err)
		}
		return img
	}
	sp := Spec{Name: "Deportes HD", Text: "Volvemos", Image: id, AfterSec: 10}
	if n := brightIn(firstFrame(sp), lowerBand); n < 1000 {
		t.Fatalf("the title is not in the clip (%d white pixels)", n)
	}
	sp.HideText = true
	if n := brightIn(firstFrame(sp), lowerBand); n != 0 {
		t.Fatalf("%d white pixels with the text hidden", n)
	}
}
