package playout

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"nodo/radioenc/capture"
)

// newPlaying makes a player in assisted mode with one long track queued and playing.
func newPlaying(t *testing.T, ff, dir string) (*Player, capture.Source) {
	t.Helper()
	_ = os.MkdirAll(filepath.Join(dir, "music"), 0o755)
	tone(t, ff, filepath.Join(dir, "music", "largo.mp3"), 300, 20, 0, 0, 0.3, "Artista", "Largo")
	lib, _ := OpenLibrary(filepath.Join(dir, "library.json"), ff)
	_ = lib.SetFolders([]string{filepath.Join(dir, "music")})
	lib.Scan(context.Background(), true)
	p := NewPlayer(context.Background(), lib, ff, filepath.Join(dir, "auto.json"), nil)
	t.Cleanup(p.Close)
	_ = p.SetMode(ModeAssisted)
	if _, err := p.Add(filepath.Join(dir, "music", "largo.mp3"), -1); err != nil {
		t.Fatal(err)
	}
	p.Play()
	src := p.Source()
	t.Cleanup(func() { src.Close() })
	return p, src
}

func readFor(t *testing.T, src capture.Source, d time.Duration, each func([]float32)) {
	t.Helper()
	for start := time.Now(); time.Since(start) < d; {
		b, err := src.Read()
		if err != nil {
			t.Fatal(err)
		}
		if each != nil {
			each(b)
		}
	}
}

func TestCartsDuckTheMusic(t *testing.T) {
	ff := ffmpegOr(t)
	dir := t.TempDir()
	_ = os.MkdirAll(filepath.Join(dir, "music"), 0o755)
	jingle := filepath.Join(dir, "cortina.mp3")
	tone(t, ff, jingle, 1000, 1.2, 0, 0, 0.3, "", "")
	p, src := newPlaying(t, ff, dir)
	if err := p.SetCarts([]CartPage{{Name: "Cortinas", Keys: []CartKey{{Label: "Cortina", Path: jingle, Duck: true}}}}); err != nil {
		t.Fatal(err)
	}
	if err := p.SetCarts([]CartPage{{Keys: []CartKey{{Path: filepath.Join(dir, "nada.mp3")}}}}); err == nil {
		t.Fatal("a missing file was taken")
	}
	if v := p.Carts(); len(v.Pages) != 1 || len(v.Pages[0].Keys) != CartKeys || v.Pages[0].Keys[0].Label != "Cortina" {
		t.Fatalf("wall %+v", v)
	}
	if err := p.PlayCart(0, 5); err != ErrNoKey {
		t.Fatalf("an empty key: %v", err)
	}
	readFor(t, src, 500*time.Millisecond, nil)
	if err := p.PlayCart(0, 0); err != nil {
		t.Fatal(err)
	}
	minDuck := float32(1)
	readFor(t, src, 800*time.Millisecond, func([]float32) {
		p.mu.Lock()
		minDuck = min(minDuck, p.duck)
		p.mu.Unlock()
	})
	if v := p.Carts(); len(v.Sounding) != 1 || v.Sounding[0].Key != 0 {
		t.Fatalf("sounding %+v", v.Sounding)
	}
	if minDuck > duckGain+0.01 {
		t.Fatalf("the music did not go down under the cart: %.2f", minDuck)
	}
	readFor(t, src, 1800*time.Millisecond, nil)
	p.mu.Lock()
	duck := p.duck
	p.mu.Unlock()
	if len(p.Carts().Sounding) != 0 || duck < 0.99 {
		t.Fatalf("after the cart: %d sounding, music at %.2f", len(p.Carts().Sounding), duck)
	}
	// Pressing a key that sounds fades it out.
	_ = p.PlayCart(0, 0)
	readFor(t, src, 300*time.Millisecond, nil)
	_ = p.PlayCart(0, 0)
	readFor(t, src, 400*time.Millisecond, nil)
	if len(p.Carts().Sounding) != 0 {
		t.Fatal("a second press did not stop the key")
	}
	kinds := ""
	for _, l := range p.Status().Log {
		kinds += l.Kind + ","
	}
	if !strings.Contains(kinds, KindCart) {
		t.Fatalf("log %s", kinds)
	}
	// The broadcast log is in the day's file.
	time.Sleep(200 * time.Millisecond)
	days := p.LogDays()
	if len(days) != 1 {
		t.Fatalf("days %v", days)
	}
	b, err := p.LogFile(days[0])
	if err != nil || !strings.HasPrefix(string(b), "\ufeffHora;Tipo;Nombre;Archivo") || !strings.Contains(string(b), ";Tema;Artista - Largo;") ||
		!strings.Contains(string(b), ";Cartucho;Cortina;") {
		t.Fatalf("log file %q %v", b, err)
	}
	if _, err := p.LogFile("../auto"); err == nil {
		t.Fatal("a path was taken as a day")
	}
}

func TestMicrophoneOverTheMusic(t *testing.T) {
	ff := ffmpegOr(t)
	dir := t.TempDir()
	_ = os.MkdirAll(filepath.Join(dir, "music"), 0o755)
	p, src := newPlaying(t, ff, dir)
	// A microphone at another rate, in mono: the player brings it to 48 kHz stereo.
	p.openMic = func(string) (capture.Source, error) { return capture.NewTone(1000, 44100, 1), nil }
	if err := p.SetMic(true, ""); err != ErrMicOff {
		t.Fatalf("no device: %v", err)
	}
	if err := p.SetMic(true, "consola"); err != nil {
		t.Fatal(err)
	}
	minDuck := float32(1)
	readFor(t, src, time.Second, func([]float32) {
		p.mu.Lock()
		minDuck = min(minDuck, p.duck)
		p.mu.Unlock()
	})
	st := p.Mic()
	if !st.On || st.Device != "consola" || st.Peak < -14 || st.Peak > -10 || minDuck > duckGain+0.01 {
		t.Fatalf("mic %+v, music down to %.2f", st, minDuck)
	}
	p.mu.Lock()
	queued := len(p.mic.buf) / Channels
	p.mu.Unlock()
	if queued > micKeep {
		t.Fatalf("the microphone is %d frames behind", queued)
	}
	_ = p.SetMic(false, "")
	readFor(t, src, time.Second, nil)
	p.mu.Lock()
	duck := p.duck
	p.mu.Unlock()
	if p.Mic().On || duck < 0.99 {
		t.Fatalf("after the mic: %+v, music at %.2f", p.Mic(), duck)
	}
	p.Close()
	again := NewPlayer(context.Background(), p.lib, ff, filepath.Join(dir, "auto.json"), nil)
	defer again.Close()
	if m := again.Mic(); m.On || m.Device != "consola" {
		t.Fatalf("after a restart the microphone is kept closed on its device: %+v", m)
	}
}

func TestEvents(t *testing.T) {
	ff := ffmpegOr(t)
	dir := t.TempDir()
	music, hours := filepath.Join(dir, "music"), filepath.Join(dir, "horas")
	_ = os.MkdirAll(music, 0o755)
	_ = os.MkdirAll(hours, 0o755)
	ad := filepath.Join(dir, "cuña.mp3")
	tone(t, ff, ad, 700, 1, 0, 0, 0.3, "", "Cuña")
	tone(t, ff, filepath.Join(hours, "10.mp3"), 800, 1, 0, 0, 0.3, "", "Las diez")
	tone(t, ff, filepath.Join(hours, "1030.mp3"), 800, 1, 0, 0, 0.3, "", "Diez y media")
	_ = os.WriteFile(filepath.Join(dir, "tanda.m3u"), []byte("#EXTM3U\n#EXTINF:1,Cuña\ncuña.mp3\nhttp://radio.example/x\nhoras/10.mp3\n"), 0o644)
	p, src := newPlaying(t, ff, dir)
	readFor(t, src, 300*time.Millisecond, nil) // the long track is on the air
	bad := []Event{
		{Time: "25:00", Action: ActStop},
		{Time: "10:00", Action: ActPlay, Path: filepath.Join(dir, "nada.mp3")},
		{Time: "10:00", Action: ActTime, Path: ad},
		{Time: "10:00", Action: "explode"},
		{Time: "10:00", Action: ActStop, Days: []int{7}},
	}
	for _, e := range bad {
		if err := p.SetEvents([]Event{e}); err == nil {
			t.Fatalf("taken: %+v", e)
		}
	}
	events := []Event{
		{Name: "Tanda", Time: "10:00", Action: ActPlaylist, Path: filepath.Join(dir, "tanda.m3u")},
		{Name: "Hora", Time: "10:30", Action: ActTime, Path: hours, Cut: true, Days: []int{3, 3, 1}},
		{Name: "Cuña", Time: "11:00", Action: ActPlay, Path: ad, Disabled: true},
	}
	if err := p.SetEvents(events); err != nil {
		t.Fatal(err)
	}
	v := p.Events()
	if len(v.Events) != 3 || v.Events[0].ID == "" || len(v.Events[1].Days) != 2 {
		t.Fatalf("events %+v", v.Events)
	}
	wed := time.Date(2026, 12, 23, 10, 0, 5, 0, time.Local) // a Wednesday
	p.tickEvents(wed)
	p.tickEvents(wed.Add(20 * time.Second)) // the same minute: once
	q := p.Status().Queue
	if len(q) != 2 || q[0].Event != "Tanda" || q[0].Track.Path != filepath.Join(dir, "cuña.mp3") || q[1].Track.Path != filepath.Join(hours, "10.mp3") {
		t.Fatalf("after the 10:00 list: %+v", q)
	}
	p.tickEvents(wed.Add(30 * time.Minute))
	q = p.Status().Queue
	if q[0].Event != "Hora" || q[0].Track.Path != filepath.Join(hours, "1030.mp3") || !p.Status().Now.Fading {
		t.Fatalf("after the 10:30 time, which cuts: %+v fading %v", q[0], p.Status().Now.Fading)
	}
	if l := p.Events().Last; l == nil || l.Name != "Hora" || l.Error != "" {
		t.Fatalf("last %+v", l)
	}
	// Not on a Thursday, and a disabled one never.
	if n := nextEvent(events, time.Date(2026, 12, 24, 10, 5, 0, 0, time.Local)); n == nil || n.Name != "Tanda" ||
		!n.At.Equal(time.Date(2026, 12, 25, 10, 0, 0, 0, time.Local)) {
		t.Fatalf("next %+v", n)
	}
	if f := timeFile(hours, time.Date(2026, 1, 1, 10, 45, 0, 0, time.Local)); filepath.Base(f) != "10.mp3" {
		t.Fatalf("time file %s", f)
	}
}

func TestEventFilesAreMeasuredWhenSaved(t *testing.T) {
	ff := ffmpegOr(t)
	dir := t.TempDir()
	ad := filepath.Join(dir, "cuña.mp3")
	tone(t, ff, ad, 700, 2, 0, 0, 0.3, "", "Cuña")
	lib, _ := OpenLibrary(filepath.Join(dir, "library.json"), ff)
	p := NewPlayer(context.Background(), lib, ff, filepath.Join(dir, "auto.json"), nil)
	defer p.Close()
	if err := p.SetEvents([]Event{{Time: "10:00", Action: ActPlay, Path: ad}}); err != nil {
		t.Fatal(err)
	}
	for start := time.Now(); time.Since(start) < 10*time.Second; time.Sleep(50 * time.Millisecond) {
		if tr, err := p.resolve(ad); err == nil && tr.Analyzed {
			return
		}
	}
	t.Fatal("the event's file, outside the library, was never measured")
}
