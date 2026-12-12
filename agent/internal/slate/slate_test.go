package slate

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func pngBytes(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for x := 0; x < w; x++ {
		for y := 0; y < h; y++ {
			img.Set(x, y, color.RGBA{uint8(x), uint8(y), 120, 255})
		}
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func jpgBytes(t *testing.T, w, h int) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := jpeg.Encode(&b, image.NewRGBA(image.Rect(0, 0, w, h)), nil); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func ffmpegOrSkip(t *testing.T) string {
	t.Helper()
	p, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg is not installed")
	}
	return p
}

func TestResolveOffByDefault(t *testing.T) {
	if _, ok := Resolve(nil, Settings{}, "Canal"); ok {
		t.Fatal("a service with no slate settings and no agent default must have no slate")
	}
	if _, ok := Resolve(&Channel{}, Settings{Text: "x"}, "Canal"); ok {
		t.Fatal("a default that is not enabled must not apply")
	}
	if _, ok := Resolve(&Channel{Mode: Off}, Settings{Enabled: true}, "Canal"); ok {
		t.Fatal("off must beat the default")
	}
}

func TestResolveInheritsAndOverrides(t *testing.T) {
	def := Settings{Enabled: true, Text: "Volvemos pronto", AfterSec: 20}
	sp, ok := Resolve(nil, def, " Canal 1 ")
	if !ok || sp.Name != "Canal 1" || sp.Text != "Volvemos pronto" || sp.AfterSec != 20 {
		t.Fatalf("inherit: %+v %v", sp, ok)
	}
	sp, ok = Resolve(&Channel{Mode: On}, Settings{}, "C")
	if !ok || sp.Text != DefaultText || sp.AfterSec != DefaultAfter {
		t.Fatalf("on with defaults: %+v %v", sp, ok)
	}
	sp, _ = Resolve(&Channel{Mode: On, Text: "Mantenimiento", AfterSec: 5}, def, "C")
	if sp.Text != "Mantenimiento" || sp.AfterSec != 5 {
		t.Fatalf("own settings: %+v", sp)
	}
}

func TestValidate(t *testing.T) {
	bad := []Channel{
		{Mode: "maybe"}, {Text: strings.Repeat("a", MaxText+1)}, {Text: "a\nb"}, {Image: "../etc/passwd"},
		{AfterSec: 1}, {AfterSec: MaxAfter + 1}, {Image: "ABCDEF0123456789.png"},
	}
	for i, c := range bad {
		if c.Validate() == nil {
			t.Errorf("case %d (%+v) should be rejected", i, c)
		}
	}
	good := &Channel{Mode: On, Text: "Sin señal", Image: "0123456789abcdef.png", AfterSec: 3}
	if err := good.Validate(); err != nil {
		t.Fatal(err)
	}
	var nilCh *Channel
	if err := nilCh.Validate(); err != nil {
		t.Fatal(err)
	}
}

func TestCheckImage(t *testing.T) {
	if ext, err := CheckImage(pngBytes(t, 64, 48)); err != nil || ext != "png" {
		t.Fatalf("png: %v %v", ext, err)
	}
	if ext, err := CheckImage(jpgBytes(t, 64, 48)); err != nil || ext != "jpg" {
		t.Fatalf("jpg: %v %v", ext, err)
	}
	cases := map[string][]byte{
		"empty":     nil,
		"text":      []byte("<svg xmlns='http://www.w3.org/2000/svg'/>"),
		"gif":       []byte("GIF89a\x01\x00\x01\x00"),
		"truncated": pngBytes(t, 64, 48)[:20],
		"too wide":  pngBytes(t, 1921, 20),
		"too tall":  pngBytes(t, 20, 1081),
		"tiny":      pngBytes(t, 4, 4),
		"too big":   append(pngBytes(t, 64, 48), make([]byte, MaxImageBytes)...),
	}
	for name, data := range cases {
		if _, err := CheckImage(data); err == nil {
			t.Errorf("%s should be rejected", name)
		}
	}
}

func TestImageStore(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir, "ffmpeg")
	if err != nil {
		t.Fatal(err)
	}
	id, err := s.SaveImage(pngBytes(t, 64, 48))
	if err != nil || !IsImageID(id) {
		t.Fatalf("%q %v", id, err)
	}
	again, _ := s.SaveImage(pngBytes(t, 64, 48))
	if again != id {
		t.Fatal("the same picture must keep the same id")
	}
	if got := s.Images(); len(got) != 1 || got[0] != id {
		t.Fatalf("images: %v", got)
	}
	b, ct, err := s.ReadImage(id)
	if err != nil || ct != "image/png" || len(b) == 0 {
		t.Fatalf("read: %v %v", ct, err)
	}
	info, _ := os.Stat(filepath.Join(dir, "slates", id))
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("mode %v", info.Mode())
	}
	if _, err := s.ImagePath("../x.png"); err == nil {
		t.Fatal("a path must never be accepted as an id")
	}
	if err := s.SetDefault(Settings{Enabled: true, Image: id}); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteImage(id); err == nil {
		t.Fatal("the default's picture must not be deletable")
	}
	if err := s.SetDefault(Settings{Enabled: true, Image: "0123456789abcdef.png"}); err == nil {
		t.Fatal("a default must name an existing picture")
	}
	if err := s.SetDefault(Settings{}); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteImage(id); err != nil {
		t.Fatal(err)
	}
	if got := s.Images(); len(got) != 0 {
		t.Fatalf("images after delete: %v", got)
	}
}

func TestDefaultPersists(t *testing.T) {
	dir := t.TempDir()
	s, _ := Open(dir, "ffmpeg")
	if s.Default().Enabled {
		t.Fatal("off by default")
	}
	want := Settings{Enabled: true, Text: "Pronto", AfterSec: 30}
	if err := s.SetDefault(want); err != nil {
		t.Fatal(err)
	}
	again, err := Open(dir, "ffmpeg")
	if err != nil || again.Default() != want {
		t.Fatalf("%+v %v", again.Default(), err)
	}
	if err := s.SetDefault(Settings{Text: strings.Repeat("x", 99)}); err == nil {
		t.Fatal("an invalid default must be refused")
	}
	if again.Default() != want {
		t.Fatal("a refused change must not alter the default")
	}
}

func TestKeyChangesWithContent(t *testing.T) {
	a := Spec{Name: "A", Text: "t"}
	if a.Key() != (Spec{Name: "A", Text: "t", AfterSec: 99}).Key() {
		t.Fatal("the delay is not part of the clip")
	}
	for _, b := range []Spec{{Name: "B", Text: "t"}, {Name: "A", Text: "u"}, {Name: "A", Text: "t", Image: "0123456789abcdef.png"}} {
		if a.Key() == b.Key() {
			t.Fatalf("%+v must not share a clip with %+v", a, b)
		}
	}
}

func TestEnsureWithoutFFmpeg(t *testing.T) {
	s, _ := Open(t.TempDir(), filepath.Join(t.TempDir(), "no-such-ffmpeg"))
	if err := s.Available(); err == nil {
		t.Fatal("a missing FFmpeg must be reported")
	}
	if _, err := s.Ensure(context.Background(), Spec{Name: "A", Text: "t", AfterSec: 10}); err == nil || !strings.Contains(err.Error(), "FFmpeg") {
		t.Fatalf("got %v", err)
	}
}

func TestEnsureBuildsAndCaches(t *testing.T) {
	bin := ffmpegOrSkip(t)
	dir := t.TempDir()
	s, _ := Open(dir, bin)
	if err := s.Available(); err != nil {
		t.Skip(err)
	}
	sp := Spec{Name: "Canal Uno", Text: "Sin señal", AfterSec: 10}
	start := time.Now()
	res, err := s.Ensure(context.Background(), sp)
	if err != nil {
		t.Fatal(err)
	}
	built := time.Since(start)
	data, err := os.ReadFile(res.Path)
	if err != nil || len(data) < minClip || len(data)%188 != 0 || data[0] != 0x47 {
		t.Fatalf("clip: %d bytes, %v", len(data), err)
	}
	// Several callers at once share one clip; the second call is served from the cache.
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if r, err := s.Ensure(context.Background(), sp); err != nil || r.Path != res.Path {
				t.Errorf("%v %v", r, err)
			}
		}()
	}
	wg.Wait()
	if again := time.Since(start) - built; again > built {
		t.Logf("cached calls took %v (build %v)", again, built)
	}
	entries, _ := os.ReadDir(filepath.Join(dir, "slates"))
	n := 0
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".ts") {
			n++
		}
		if strings.HasPrefix(e.Name(), ".tmp-") {
			t.Errorf("a temporary file was left behind: %s", e.Name())
		}
	}
	if n != 1 {
		t.Fatalf("%d clips", n)
	}
	// A different text is a different clip.
	other, err := s.Ensure(context.Background(), Spec{Name: "Canal Uno", Text: "Mantenimiento", AfterSec: 10})
	if err != nil || other.Path == res.Path {
		t.Fatalf("%v %v", other, err)
	}
}

func TestEnsureWithPictureAndMissingPicture(t *testing.T) {
	bin := ffmpegOrSkip(t)
	s, _ := Open(t.TempDir(), bin)
	if err := s.Available(); err != nil {
		t.Skip(err)
	}
	id, err := s.SaveImage(pngBytes(t, 320, 200))
	if err != nil {
		t.Fatal(err)
	}
	res, err := s.Ensure(context.Background(), Spec{Name: "C", Text: "t", Image: id, AfterSec: 10})
	if err != nil || res.Note != "" {
		t.Fatalf("%+v %v", res, err)
	}
	// A deleted picture degrades to the card instead of failing.
	miss, err := s.Ensure(context.Background(), Spec{Name: "C", Text: "t", Image: "0123456789abcdef.jpg", AfterSec: 10})
	if err != nil || !strings.Contains(miss.Note, "missing") {
		t.Fatalf("%+v %v", miss, err)
	}
}

func TestFailureIsRemembered(t *testing.T) {
	dir := t.TempDir()
	fake := filepath.Join(dir, "ffmpeg")
	// Answers the capability probes, fails every encode.
	script := "#!/bin/sh\ncase \"$1 $2\" in\n*-encoders*) printf ' V..... libx264 x\\n A..... mp2 y\\n';;\n*-filters*) ;;\n*) echo boom >&2; exit 1;;\nesac\n"
	if err := os.WriteFile(fake, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	s, _ := Open(dir, fake)
	sp := Spec{Name: "A", Text: "t", AfterSec: 10}
	if _, err := s.Ensure(context.Background(), sp); err == nil || !strings.Contains(err.Error(), "boom") {
		t.Fatalf("got %v", err)
	}
	s.jobsMu.Lock()
	_, remembered := s.failed[sp.Key()]
	s.jobsMu.Unlock()
	if !remembered {
		t.Fatal("a failed build must be remembered")
	}
}
