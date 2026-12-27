package playout

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

// everyFile is what is on the disk under dir: names, sizes and times.
func everyFile(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			t.Fatal(err)
		}
		if info, err := d.Info(); err == nil && !d.IsDir() {
			out[p] = info.ModTime().String() + " " + d.Name()
		} else {
			out[p] = "dir"
		}
		return nil
	})
	return out
}

// Songs loose in one folder, as most people have them: categories are made and filled in the program, and the files
// stay as they were.
func TestCategoriesByHand(t *testing.T) {
	ff := ffmpegOr(t)
	dir := t.TempDir()
	music := filepath.Join(dir, "Música")
	if err := os.MkdirAll(filepath.Join(music, "Rock"), 0o755); err != nil {
		t.Fatal(err)
	}
	song := func(name string) string { return filepath.Join(music, filepath.FromSlash(name)+".mp3") }
	for _, n := range []string{"uno", "dos", "tres", "Rock/r1"} {
		tone(t, ff, song(n), 500, 1, 0, 0, 0.3, "Artista", filepath.Base(n))
	}
	file := filepath.Join(dir, "library.json")
	lib, _ := OpenLibrary(file, ff)
	if err := lib.SetFolders([]string{music}); err != nil {
		t.Fatal(err)
	}
	lib.Scan(context.Background(), true)
	before := everyFile(t, music)
	cats := func(l *Library) map[string]Category {
		out := map[string]Category{}
		for _, c := range l.Status("", "", 0, 1).Categories {
			out[c.Name] = c
		}
		return out
	}

	if err := lib.AddCategory("  Éxitos   de hoy "); err != nil {
		t.Fatal(err)
	}
	if c := cats(lib)["Éxitos de hoy"]; !c.Made || c.Count != 0 {
		t.Fatalf("an empty category is not listed: %+v", cats(lib))
	}
	for name, want := range map[string]error{"": ErrCategoryName, " \t ": ErrCategoryName, strings.Repeat("a", 61): ErrCategoryName,
		"éxitos DE hoy": ErrCategoryTaken, "rock": ErrCategoryTaken} {
		if err := lib.AddCategory(name); !errors.Is(err, want) {
			t.Fatalf("%q: %v, want %v", name, err, want)
		}
	}
	if err := lib.PutInCategory("Nada", []string{song("uno")}, nil); !errors.Is(err, ErrNoCategory) {
		t.Fatalf("a category that is not there: %v", err)
	}
	// Two loose songs, one from the Rock folder, and a path that is not of the library.
	if err := lib.PutInCategory("éxitos de hoy", []string{song("uno"), song("dos"), song("Rock/r1"), "C:/otro.mp3"}, nil); err != nil {
		t.Fatal(err)
	}
	check := func(l *Library, when string) {
		t.Helper()
		got := cats(l)
		if c := got["Éxitos de hoy"]; c.Count != 3 || c.Folder != 0 {
			t.Fatalf("%s: %+v", when, got)
		}
		if _, still := got["Rock"]; still || got["Música"].Count != 1 {
			t.Fatalf("%s: %+v", when, got)
		}
		if st := l.Status("", "Éxitos de hoy", 0, 10); st.Matches != 3 || st.Tracks[0].Own != "Éxitos de hoy" {
			t.Fatalf("%s: %+v", when, st)
		}
	}
	check(lib, "after filling it")
	if !reflect.DeepEqual(everyFile(t, music), before) {
		t.Fatal("the files of the person changed")
	}

	// It stays after closing the program, after reading the folders again, and when a file changes.
	lib.Close()
	lib, _ = OpenLibrary(file, ff)
	check(lib, "opened again")
	later := time.Now().Add(time.Hour)
	_ = os.Chtimes(song("uno"), later, later)
	lib.Scan(context.Background(), true)
	check(lib, "after a file changed")

	// The rotation plays it.
	p := NewPlayer(context.Background(), lib, ff, filepath.Join(dir, "auto.json"), nil)
	defer p.Close()
	if err := p.SetClocks([]Clock{{Name: "Todo", Slots: []string{"Éxitos de hoy"}}}); err != nil {
		t.Fatal(err)
	}
	p.mu.Lock()
	pool := p.rotationLocked(lib.All(), time.Now())
	p.mu.Unlock()
	if len(pool) != 3 {
		t.Fatalf("the clock takes %d tracks, want 3", len(pool))
	}

	// Taken out, a song goes back to its folder's; put where its folder already has it, it needs no note.
	if err := lib.PutInCategory("Éxitos de hoy", nil, []string{song("Rock/r1"), song("tres")}); err != nil {
		t.Fatal(err)
	}
	if got := cats(lib); got["Rock"].Count != 1 || got["Rock"].Folder != 1 || got["Éxitos de hoy"].Count != 2 {
		t.Fatalf("after taking one out: %+v", got)
	}
	if err := lib.PutInCategory("ROCK", []string{song("Rock/r1"), song("tres")}, nil); err != nil {
		t.Fatal(err)
	}
	if tr, _ := lib.Track(song("Rock/r1")); tr.Own != "" || tr.Category != "Rock" {
		t.Fatalf("%+v", tr)
	}
	if got := cats(lib)["Rock"]; got.Count != 2 || got.Folder != 1 || got.Made {
		t.Fatalf("a folder's category with one more: %+v", got)
	}

	// Removing it: its songs stay in the library and on the disk. A folder's category is not removed here.
	if err := lib.RemoveCategory("Rock"); !errors.Is(err, ErrNoCategory) {
		t.Fatalf("a folder's category: %v", err)
	}
	if err := lib.RemoveCategory("Éxitos de hoy"); err != nil {
		t.Fatal(err)
	}
	if got := cats(lib); len(got) != 2 || got["Música"].Count != 2 {
		t.Fatalf("after removing it: %+v", got)
	}
	if st := lib.Status("", "", 0, 10); st.Total != 4 {
		t.Fatalf("songs left: %d", st.Total)
	}
	after := everyFile(t, music)
	delete(before, song("uno")) // its time was changed above
	delete(after, song("uno"))
	if !reflect.DeepEqual(after, before) {
		t.Fatal("the files of the person changed")
	}
}

// A backup carries the categories.
func TestCategoriesInABackup(t *testing.T) {
	in := `{"folders":["C:/M"],"categories":["Éxitos"],"tracks":[{"path":"C:/M/a.mp3","duration":1,"size":1,"mod":1,"own":"Éxitos"}]}`
	out, err := CheckSettingsFile("library.json", []byte(in))
	if err != nil || !strings.Contains(string(out), `"categories":["Éxitos"]`) || !strings.Contains(string(out), `"own":"Éxitos"`) {
		t.Fatalf("%s %v", out, err)
	}
}
