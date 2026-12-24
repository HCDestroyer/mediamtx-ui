package playout

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestCategoriesAndClocks(t *testing.T) {
	ff := ffmpegOr(t)
	dir := t.TempDir()
	music := filepath.Join(dir, "Música")
	for _, f := range []string{"Rock/r1.mp3", "Rock/r2.mp3", "Rock/viejos/r3.mp3", "Baladas/b1.mp3", "Baladas/b2.mp3", "suelto.mp3"} {
		p := filepath.Join(music, filepath.FromSlash(f))
		_ = os.MkdirAll(filepath.Dir(p), 0o755)
		name := strings.TrimSuffix(filepath.Base(f), ".mp3")
		tone(t, ff, p, 500, 1, 0, 0, 0.3, "Artista "+name, name)
	}
	ids := filepath.Join(dir, "Identificaciones")
	_ = os.MkdirAll(ids, 0o755)
	tone(t, ff, filepath.Join(ids, "id1.mp3"), 900, 1, 0, 0, 0.3, "", "id1")
	lib, _ := OpenLibrary(filepath.Join(dir, "library.json"), ff)
	if err := lib.SetFolders([]string{music, ids}); err != nil {
		t.Fatal(err)
	}
	lib.Scan(context.Background(), true)
	st := lib.Status("", "", 0, 100)
	cats := map[string]int{}
	for _, c := range st.Categories {
		cats[c.Name] = c.Count
	}
	if cats["Rock"] != 3 || cats["Baladas"] != 2 || cats["Música"] != 1 || cats["Identificaciones"] != 1 || len(cats) != 4 {
		t.Fatalf("categories %+v", st.Categories)
	}
	if st := lib.Status("", "rock", 0, 100); st.Matches != 3 || st.Tracks[0].Category != "Rock" {
		t.Fatalf("rock: %+v", st)
	}

	p := NewPlayer(context.Background(), lib, ff, filepath.Join(dir, "auto.json"), nil)
	defer p.Close()
	_ = p.SetMode(ModeAssisted)
	bad := [][]Clock{
		{{Name: "", Slots: []string{"Rock"}}},
		{{Name: "Vacío"}},
		{{Name: "A", Hours: []int{24}, Slots: []string{"Rock"}}},
		{{Name: "A", Hours: []int{7}, Slots: []string{"Rock"}}, {Name: "B", Hours: []int{7}, Slots: []string{"Rock"}}},
	}
	for _, c := range bad {
		if err := p.SetClocks(c); err == nil {
			t.Fatalf("taken: %+v", c)
		}
	}
	now := time.Now().Hour()
	other := (now + 12) % 24
	clocks := []Clock{
		{Name: "Todo el día", Slots: []string{"Rock", "Baladas", "Nada", "Identificaciones"}},
		{Name: "Otra hora", Hours: []int{other}, Slots: []string{"Baladas"}},
	}
	if err := p.SetClocks(clocks); err != nil {
		t.Fatal(err)
	}
	v := p.Clocks()
	if len(v.Clocks) != 2 || v.Now != v.Clocks[0].ID || v.Clocks[0].ID == "" {
		t.Fatalf("clocks %+v", v)
	}
	// The auto mode follows the clock: Rock, Baladas, (Nada has nothing) Identificaciones, Rock, Baladas, …
	all := lib.All()
	at := time.Now()
	var got []string
	p.mu.Lock()
	for range 7 {
		pool := p.rotationLocked(all, at)
		got = append(got, pool[0].Category)
	}
	other12 := p.rotationLocked(all, at.Add(12*time.Hour))
	p.mu.Unlock()
	if strings.Join(got, ",") != "Rock,Baladas,Identificaciones,Rock,Baladas,Identificaciones,Rock" {
		t.Fatalf("rotation %v", got)
	}
	for _, tr := range other12 {
		if tr.Category != "Baladas" {
			t.Fatalf("the clock of another hour gave %s", tr.Category)
		}
	}
	// Saving it unchanged keeps its place; changing its categories starts it again.
	_ = p.SetClocks(p.Clocks().Clocks)
	p.mu.Lock()
	kept := p.rotationLocked(all, at)[0].Category
	p.mu.Unlock()
	if kept != "Baladas" {
		t.Fatalf("after saving unchanged: %s", kept)
	}
	// And the queue it fills does too (from the start: a clock that leaves and comes back starts again).
	_ = p.SetClocks(nil)
	_ = p.SetClocks(clocks)
	_ = p.SetMode(ModeAuto)
	q := p.Status().Queue
	if len(q) != keepAhead || q[0].Track.Category != "Rock" || q[1].Track.Category != "Baladas" || q[2].Track.Category != "Identificaciones" {
		var c []string
		for _, it := range q {
			c = append(c, it.Track.Category)
		}
		t.Fatalf("queue %v", c)
	}
	// Without clocks, the whole library.
	_ = p.SetClocks(nil)
	p.mu.Lock()
	n := len(p.rotationLocked(all, at))
	p.mu.Unlock()
	if n != len(all) {
		t.Fatalf("no clock: %d of %d", n, len(all))
	}
}
