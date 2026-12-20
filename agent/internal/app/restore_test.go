package app

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func writeDB(t *testing.T, path, marker string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(sqliteHeader+marker), 0o600); err != nil {
		t.Fatal(err)
	}
}

func stopped(t *testing.T) {
	t.Helper()
	saved := serviceActive
	serviceActive = func(string) bool { return false }
	t.Cleanup(func() { serviceActive = saved })
}

func TestRestoreDBListsTheCopies(t *testing.T) {
	dir := t.TempDir()
	writeDB(t, filepath.Join(dir, "iptv.db"), "now")
	writeDB(t, filepath.Join(dir, "iptv.db.bak-v18"), "old")
	writeDB(t, filepath.Join(dir, "iptv.db.bak-v25"), "newer")
	_ = os.WriteFile(filepath.Join(dir, "iptv.db.bak-vx"), []byte("not a copy"), 0o600)
	var out bytes.Buffer
	if err := runRestoreDB([]string{"-data", dir}, &out); err != nil {
		t.Fatal(err)
	}
	s := out.String()
	if !strings.Contains(s, "iptv.db.bak-v25") || !strings.Contains(s, "iptv.db.bak-v18") || strings.Contains(s, "bak-vx") {
		t.Fatalf("listing: %s", s)
	}
	if strings.Index(s, "bak-v25") > strings.Index(s, "bak-v18") {
		t.Fatalf("the newest schema version must come first: %s", s)
	}
}

func TestRestoreDBPutsACopyBackAndKeepsTheCurrentDatabase(t *testing.T) {
	stopped(t)
	dir := t.TempDir()
	db := filepath.Join(dir, "iptv.db")
	writeDB(t, db, "current")
	writeDB(t, db+".bak-v20", "before")
	for _, suffix := range []string{"-wal", "-shm"} {
		_ = os.WriteFile(db+suffix, []byte("leftover"), 0o600)
	}
	var out bytes.Buffer
	if err := runRestoreDB([]string{"-data", dir, "iptv.db.bak-v20"}, &out); err != nil {
		t.Fatalf("%v\n%s", err, out.String())
	}
	if b, _ := os.ReadFile(db); !strings.HasSuffix(string(b), "before") {
		t.Fatalf("database was not replaced: %q", b)
	}
	if b, _ := os.ReadFile(db + ".before-restore"); !strings.HasSuffix(string(b), "current") {
		t.Fatalf("the replaced database was not kept: %q", b)
	}
	for _, suffix := range []string{"-wal", "-shm"} {
		if _, err := os.Stat(db + suffix); err == nil {
			t.Errorf("%s was left behind and would corrupt the restored copy", suffix)
		}
	}
	if fi, _ := os.Stat(db); runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600 {
		t.Errorf("mode %v, want 0600", fi.Mode().Perm())
	}
	if _, err := os.Stat(db + ".bak-v20"); err != nil {
		t.Errorf("the copy itself must stay: %v", err)
	}
}

func TestRestoreDBRefusesWhileTheServiceRuns(t *testing.T) {
	saved := serviceActive
	serviceActive = func(string) bool { return true }
	t.Cleanup(func() { serviceActive = saved })
	dir := t.TempDir()
	db := filepath.Join(dir, "iptv.db")
	writeDB(t, db, "current")
	writeDB(t, db+".bak-v20", "before")
	var out bytes.Buffer
	if err := runRestoreDB([]string{"-data", dir, "iptv.db.bak-v20"}, &out); err == nil || !strings.Contains(err.Error(), "running") {
		t.Fatalf("expected a refusal, got %v", err)
	}
	if b, _ := os.ReadFile(db); !strings.HasSuffix(string(b), "current") {
		t.Fatal("the database changed although the restore was refused")
	}
	if err := runRestoreDB([]string{"-data", dir, "-force", "iptv.db.bak-v20"}, &out); err != nil {
		t.Fatalf("-force: %v", err)
	}
}

func TestRestoreDBRefusesWhatIsNotACopy(t *testing.T) {
	stopped(t)
	dir := t.TempDir()
	db := filepath.Join(dir, "iptv.db")
	writeDB(t, db, "current")
	_ = os.WriteFile(db+".bak-v20", []byte("garbage, not sqlite"), 0o600)
	var out bytes.Buffer
	for _, arg := range []string{"iptv.db.bak-v20", "iptv.db", "../iptv.db.bak-v20", "missing.db.bak-v1"} {
		if err := runRestoreDB([]string{"-data", dir, arg}, &out); err == nil {
			t.Errorf("%q was accepted", arg)
		}
	}
	if b, _ := os.ReadFile(db); !strings.HasSuffix(string(b), "current") {
		t.Fatal("a refused restore changed the database")
	}
	if _, err := os.Stat(db + ".before-restore"); err == nil {
		t.Fatal("a refused restore touched the files")
	}
}
