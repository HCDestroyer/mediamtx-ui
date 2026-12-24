package playout

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestStopAfter(t *testing.T) {
	ff := ffmpegOr(t)
	dir := t.TempDir()
	short := filepath.Join(dir, "corto.mp3")
	tone(t, ff, short, 500, 3, 0, 0, 0.3, "Uno", "Corto")
	p, src := newPlaying(t, ff, dir)
	readFor(t, src, 300*time.Millisecond, nil)
	if _, err := p.Add(short, 0); err != nil {
		t.Fatal(err)
	}
	p.Next()
	readFor(t, src, 1500*time.Millisecond, nil)
	if _, err := p.Add(filepath.Join(dir, "music", "largo.mp3"), -1); err != nil {
		t.Fatal(err)
	}
	p.StopAfter(true)
	if !p.Status().StopAfter {
		t.Fatal("it does not say it will stop")
	}
	readFor(t, src, 3*time.Second, nil)
	st := p.Status()
	if st.Playing || st.StopAfter || st.Now != nil || len(st.Queue) != 1 || st.Queue[0].Track.Title != "Largo" {
		t.Fatalf("after the song: %+v", st)
	}
	p.Play()
	readFor(t, src, 800*time.Millisecond, nil)
	if st = p.Status(); st.Now == nil || st.Now.Track.Title != "Largo" {
		t.Fatalf("it does not go on: %+v", st)
	}
	// Skipping the song means going on.
	p.StopAfter(true)
	p.Next()
	if p.Status().StopAfter {
		t.Fatal("skipping still stops")
	}
	p.Stop()
	p.StopAfter(true)
	if p.Status().StopAfter {
		t.Fatal("a stopped player has nothing to stop after")
	}
}

func TestLoopingCart(t *testing.T) {
	ff := ffmpegOr(t)
	dir := t.TempDir()
	bed := filepath.Join(dir, "fondo.wav.mp3")
	tone(t, ff, bed, 1000, 2, 0, 0, 0.4, "", "")
	p, src := newPlaying(t, ff, dir)
	p.Stop()
	readFor(t, src, 800*time.Millisecond, nil)
	if err := p.SetCarts([]CartPage{{Keys: []CartKey{{Path: bed, Loop: true}}}}); err != nil {
		t.Fatal(err)
	}
	for end := time.Now().Add(10 * time.Second); p.Carts().Pages[0].Keys[0].Measure == nil && time.Now().Before(end); {
		time.Sleep(50 * time.Millisecond)
	}
	if err := p.PlayCart(0, 0); err != nil {
		t.Fatal(err)
	}
	readFor(t, src, time.Second, nil)
	quiet, all := 0, 0
	readFor(t, src, 5*time.Second, func(b []float32) {
		for i := 0; i < len(b); i += 480 {
			all++
			top := float32(0)
			for _, v := range b[i:min(i+480, len(b))] {
				top = max(top, v, -v)
			}
			if top < 0.05 {
				quiet++
			}
		}
	})
	if v := p.Carts(); len(v.Sounding) != 1 || quiet > all/20 {
		t.Fatalf("%+v, %d of %d silent", v.Sounding, quiet, all)
	}
	if n := len(p.Status().Log); p.Status().Log[n-1].Kind != KindCart || n > 1 && p.Status().Log[n-2].Kind == KindCart {
		t.Fatalf("each round is in the log: %+v", p.Status().Log)
	}
	if err := p.PlayCart(0, 0); err != nil { // again: it goes out
		t.Fatal(err)
	}
	readFor(t, src, time.Second, nil)
	if v := p.Carts(); len(v.Sounding) != 0 {
		t.Fatalf("still sounding %+v", v.Sounding)
	}
}

func TestIdent(t *testing.T) {
	ff := ffmpegOr(t)
	dir := t.TempDir()
	music, ids := filepath.Join(dir, "music", "Temas"), filepath.Join(dir, "music", "Identificaciones")
	_ = os.MkdirAll(music, 0o755)
	_ = os.MkdirAll(ids, 0o755)
	for i, n := range []string{"a", "b", "c", "d"} {
		tone(t, ff, filepath.Join(music, n+".mp3"), 300+float64(i)*50, 40, 0, 0, 0.3, "Artista "+n, "Tema "+n)
	}
	tone(t, ff, filepath.Join(ids, "id.mp3"), 1500, 1.5, 0, 0, 0.3, "", "La radio")
	lib, _ := OpenLibrary(filepath.Join(dir, "library.json"), ff)
	_ = lib.SetFolders([]string{filepath.Join(dir, "music")})
	lib.Scan(context.Background(), true)
	p := NewPlayer(context.Background(), lib, ff, filepath.Join(dir, "auto.json"), nil)
	defer p.Close()
	for _, bad := range []Ident{{Every: -1}, {Every: 3}, {Every: 1, Category: "x", After: 90}} {
		if err := p.SetIdent(bad); err == nil {
			t.Errorf("%+v was taken", bad)
		}
	}
	if err := p.SetIdent(Ident{Every: 2, Category: "identificaciones", After: 1}); err != nil {
		t.Fatal(err)
	}
	p.ClearQueue() // chosen before the identifications left the songs
	p.Play()
	src := p.Source()
	defer src.Close()
	idents := func() (n int) {
		for _, x := range p.Status().Log {
			if x.Kind == KindIdent {
				n++
			} else if strings.HasSuffix(x.Path, "id.mp3") {
				t.Fatal("the identification was picked as a song")
			}
		}
		return n
	}
	readFor(t, src, 2500*time.Millisecond, nil)
	if n := idents(); n != 0 {
		t.Fatalf("%d after the first song began", n)
	}
	p.Next()
	readFor(t, src, 3500*time.Millisecond, nil)
	if n := idents(); n != 1 {
		t.Fatalf("%d after the second song began: %+v", n, p.Status().Log)
	}
	p.Next()
	readFor(t, src, 3*time.Second, nil)
	if n := idents(); n != 1 {
		t.Fatalf("%d after the third song began", n)
	}
	var kept Ident
	loadJSON(filepath.Join(dir, "ident.json"), &kept)
	if kept.Every != 2 {
		t.Fatalf("kept %+v", kept)
	}
}
