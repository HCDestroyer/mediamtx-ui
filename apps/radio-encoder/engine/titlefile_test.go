package engine

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReadTitleFile(t *testing.T) {
	file := filepath.Join(t.TempDir(), "tema.txt")
	if err := os.WriteFile(file, []byte("Uno - A\r\n"+strings.Repeat("x", 1<<20)), 0o600); err != nil {
		t.Fatal(err)
	}
	b, err := readTitleFile(file)
	if err != nil || len(b) != titleFileMax || readTitle(b) != "Uno - A" {
		t.Fatalf("%d bytes, %q, %v", len(b), readTitle(b), err)
	}
	for _, path := range []string{filepath.Dir(file), os.DevNull, "/dev/zero"} {
		if b, err := readTitleFile(path); err == nil {
			t.Errorf("%s: read %d bytes", path, len(b))
		}
	}
}
