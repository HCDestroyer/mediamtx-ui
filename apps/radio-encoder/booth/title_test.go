package booth

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

// engineBooth is a booth whose engine runs, which takes FFmpeg.
func engineBooth(t *testing.T) (*Booth, string) {
	t.Helper()
	ff, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("no ffmpeg")
	}
	path := filepath.Join(t.TempDir(), "cabina.json")
	b, err := Open(path, ff, "test")
	if err != nil {
		t.Fatal(err)
	}
	b.Start(t.Context())
	t.Cleanup(b.Close)
	return b, path
}

// «Now playing» follows the music, or stays as it was typed, until told otherwise.
func TestTitleAutomaticOrFixed(t *testing.T) {
	b, path := engineBooth(t)
	set := b.Settings()
	set.Input = AutoInput
	if err := b.Apply(set); err != nil {
		t.Fatal(err)
	}
	want := func(what, title string) {
		t.Helper()
		if got := b.State().Status.Title; got != title {
			t.Fatalf("%s: %q, want %q", what, got, title)
		}
	}
	b.autoTitle("Uno - A")
	want("the automation's song", "Uno - A")
	if err := b.SetTitle("En vivo"); err != nil {
		t.Fatal(err)
	}
	want("typed", "En vivo")
	b.autoTitle("Dos - B")
	want("automatic: the next song takes its place", "Dos - B")
	b.autoTitle("")
	want("with no song, the typed one", "En vivo")

	if err := b.FixTitle("Aniversario", true); err != nil {
		t.Fatal(err)
	}
	b.autoTitle("Tres - C")
	want("fixed", "Aniversario")
	// The page's settings do not carry the switch away, and the choice outlives a restart.
	set.TitleFixed = false
	if err := b.Apply(set); err != nil || !b.Settings().TitleFixed {
		t.Fatalf("the settings changed it: %v", err)
	}
	if err := b.FixTitle("Aniversario", true); err != nil {
		t.Fatal(err)
	}
	if again, err := Open(path, "ffmpeg-that-is-not-there", "test"); err != nil || !again.Settings().TitleFixed || again.Settings().Title != "Aniversario" {
		t.Fatalf("after a restart: %v", err)
	}
	if err := b.FixTitle("Aniversario", false); err != nil {
		t.Fatal(err)
	}
	want("automatic again: the song that sounds, at once", "Tres - C")
}

func TestFixedTitleIgnoresTheFile(t *testing.T) {
	b, _ := engineBooth(t)
	file := filepath.Join(t.TempDir(), "tema.txt")
	if err := os.WriteFile(file, []byte("Del archivo"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := b.FixTitle("A mano", true); err != nil {
		t.Fatal(err)
	}
	set := b.Settings()
	set.TitleFile = file
	if err := b.Apply(set); err != nil {
		t.Fatal(err)
	}
	time.Sleep(1300 * time.Millisecond)
	if got := b.State().Status.Title; got != "A mano" {
		t.Fatalf("fixed: %q", got)
	}
	if err := b.FixTitle("A mano", false); err != nil {
		t.Fatal(err)
	}
	for end := time.Now().Add(5 * time.Second); b.State().Status.Title != "Del archivo"; time.Sleep(50 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("automatic: %q", b.State().Status.Title)
		}
	}
}
