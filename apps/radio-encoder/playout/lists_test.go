package playout

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestSavedLists(t *testing.T) {
	p, read, files := adPlayer(t)
	read(200 * time.Millisecond)
	if _, err := p.SaveList(List{Name: "  "}); err == nil {
		t.Fatal("a list without a name")
	}
	if _, err := p.SaveList(List{ID: "l0", Name: "x"}); err != ErrNoList {
		t.Fatalf("a list that is not there: %v", err)
	}
	gone := filepath.Join(filepath.Dir(files[0]), "borrado.mp3")
	id, err := p.SaveList(List{Name: "Mañana", Paths: []string{files[1], gone, files[0]}})
	if err != nil {
		t.Fatal(err)
	}
	if err := p.QueueList(id, false); err != nil {
		t.Fatal(err)
	}
	v := p.Lists()
	if len(v) != 1 || len(v[0].Tracks) != 3 || !v[0].Tracks[1].Missing || v[0].Tracks[0].Missing || v[0].Length < 2.5 || v[0].Length > 3.5 {
		t.Fatalf("lists %+v", v)
	}
	q := p.Status().Queue
	if len(q) != 2 || q[0].Track.Path != files[1] || q[1].Track.Path != files[0] || q[0].ID == q[1].ID {
		t.Fatalf("queued %+v", q)
	}
	if err := p.QueueList(id, true); err != nil || len(p.QueuePaths()) != 4 {
		t.Fatalf("queued next: %v %v", err, p.QueuePaths())
	}
	// As a file for another program, and back.
	name, m3u, err := p.ExportList(id)
	if err != nil || name != "Mañana" || !strings.Contains(string(m3u), files[0]+"\r\n") {
		t.Fatalf("export %s %s %v", name, m3u, err)
	}
	file := filepath.Join(filepath.Dir(files[0]), "Tarde.m3u8")
	_ = os.WriteFile(file, m3u, 0o644)
	if _, err := p.ImportList(file); err != nil {
		t.Fatal(err)
	}
	if v = p.Lists(); len(v) != 2 || v[1].Name != "Tarde" || len(v[1].Tracks) != 3 || v[1].Tracks[2].Path != files[0] {
		t.Fatalf("imported %+v", v)
	}
	// An event plays it, and it cannot be deleted from under the event.
	if err := p.SetEvents([]Event{{Time: "10:00", Action: ActPlaylist, List: "l0"}}); err != ErrNoList {
		t.Fatalf("an event with no list: %v", err)
	}
	if err := p.SetEvents([]Event{{Name: "Programa", Time: "10:00", Action: ActPlaylist, List: id}}); err != nil {
		t.Fatal(err)
	}
	if err := p.DeleteList(id); err == nil {
		t.Fatal("deleted a list an event plays")
	}
	p.ClearQueue()
	p.tickEvents(time.Date(2026, 12, 23, 10, 0, 1, 0, time.Local))
	if q := p.Status().Queue; len(q) != 2 || q[0].Event != "Programa" || q[0].Quiet {
		t.Fatalf("the event's list %+v", q)
	}
	p.Close()
	again := NewPlayer(context.Background(), p.lib, p.ffmpeg, p.statePath, nil)
	defer again.Close()
	if len(again.Lists()) != 2 {
		t.Fatal("the lists were not kept")
	}
}
