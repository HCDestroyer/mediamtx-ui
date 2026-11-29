package initcmd

import (
	"os"
	"path/filepath"
	"testing"
)

func TestUninstallKeepsDataUnlessPurged(t *testing.T) {
	root := t.TempDir()
	o := Options{Name: "nodo", Port: 9980, Exe: "/usr/bin/nodo-agent"}
	unit, data, err := Install(o, root)
	if err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(data, "users.json"), []byte("{}"), 0o600)

	removed, err := Uninstall(o, root, false)
	if err != nil || len(removed) != 1 || removed[0] != unit {
		t.Fatalf("%v %v", removed, err)
	}
	if _, err := os.Stat(unit); err == nil {
		t.Fatal("unit still there")
	}
	if _, err := os.Stat(filepath.Join(data, "users.json")); err != nil {
		t.Fatal("accounts must survive an uninstall without purge")
	}
	// Running it again is harmless.
	if removed, err := Uninstall(o, root, false); err != nil || len(removed) != 0 {
		t.Fatalf("second run: %v %v", removed, err)
	}
	removed, err = Uninstall(o, root, true)
	if err != nil || len(removed) != 1 || removed[0] != data {
		t.Fatalf("purge: %v %v", removed, err)
	}
	if _, err := os.Stat(data); err == nil {
		t.Fatal("data directory still there after purge")
	}
}

func TestUninstallRefusesNamesThatCouldEscapeThePath(t *testing.T) {
	root := t.TempDir()
	victim := filepath.Join(root, "etc", "important")
	_ = os.MkdirAll(victim, 0o755)
	if _, err := Uninstall(Options{Name: "../../important", Port: 1, Exe: "/a"}, root, true); err == nil {
		t.Fatal("path traversal accepted")
	}
	if _, err := os.Stat(victim); err != nil {
		t.Fatal("something outside the data directory was touched")
	}
}
