package app

import (
	"database/sql"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// openWAL opens a database the way the agent does, in write-ahead mode, and keeps the connection open.
func openWAL(t *testing.T, path string) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+filepath.ToSlash(path)+"?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func rows(t *testing.T, path string) int {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+filepath.ToSlash(path))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var n int
	if err := db.QueryRow(`SELECT COUNT(*) FROM t`).Scan(&n); err != nil {
		t.Fatalf("%s: %v", path, err)
	}
	return n
}

// A database over 8 MiB used to be left out of the backup, and one in use was copied file by file.
func TestBackupKeepsALargeDatabaseInUseAsAConsistentSnapshot(t *testing.T) {
	d := t.TempDir()
	path := filepath.Join(d, "iptv.db")
	db := openWAL(t, path)
	if _, err := db.Exec(`CREATE TABLE t (id INTEGER PRIMARY KEY, pad TEXT)`); err != nil {
		t.Fatal(err)
	}
	pad := strings.Repeat("x", 4096)
	for i := 0; i < 3000; i++ { // about 12 MiB, with the newest rows still in the write-ahead log
		if _, err := db.Exec(`INSERT INTO t (pad) VALUES (?)`, pad); err != nil {
			t.Fatal(err)
		}
	}
	if fi, _ := os.Stat(path); fi.Size() <= maxPlainCopy {
		t.Fatalf("the test database is %d bytes: it must be over the plain-copy limit", fi.Size())
	}
	_ = os.WriteFile(filepath.Join(d, "iptv.db.bak-v20"), []byte("left by a migration"), 0o600)
	_ = os.WriteFile(filepath.Join(d, "iptv.db.before-restore"), []byte("left by a restore"), 0o600)
	_ = os.WriteFile(filepath.Join(d, "services.json"), []byte("one"), 0o600)

	dir, err := backupData(d, "v0.1.0")
	if err != nil {
		t.Fatal(err)
	}
	if n := rows(t, filepath.Join(dir, "iptv.db")); n != 3000 {
		t.Fatalf("the backup holds %d rows, want 3000", n)
	}
	for _, name := range []string{"iptv.db-wal", "iptv.db-shm", "iptv.db.bak-v20", "iptv.db.before-restore"} {
		if _, err := os.Stat(filepath.Join(dir, name)); err == nil {
			t.Errorf("%s must not be in the backup", name)
		}
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "services.json")); string(b) != "one" {
		t.Errorf("services.json: %q", b)
	}
	if fi, _ := os.Stat(filepath.Join(dir, "iptv.db")); runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600 {
		t.Errorf("mode %v, want 0600", fi.Mode().Perm())
	}
}

// Putting a backup back removes the log of the database it replaces, or SQLite would replay it onto the old rows.
func TestRestoreRemovesTheLogOfTheDatabaseItReplaces(t *testing.T) {
	d := t.TempDir()
	path := filepath.Join(d, "nodo.db")
	db := openWAL(t, path)
	if _, err := db.Exec(`CREATE TABLE t (id INTEGER PRIMARY KEY)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO t DEFAULT VALUES`); err != nil {
		t.Fatal(err)
	}
	dir, err := backupData(d, "v0.1.0")
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 10; i++ {
		if _, err := db.Exec(`INSERT INTO t DEFAULT VALUES`); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := os.Stat(path + "-wal"); err != nil {
		t.Skipf("no write-ahead log to remove: %v", err)
	}
	_ = db.Close()
	if err := restoreData(dir, d); err != nil {
		t.Fatal(err)
	}
	for _, suffix := range []string{"-wal", "-shm"} {
		if _, err := os.Stat(path + suffix); err == nil {
			t.Errorf("nodo.db%s was left behind", suffix)
		}
	}
	if n := rows(t, path); n != 1 {
		t.Fatalf("restored database has %d rows, want the 1 it had when it was saved", n)
	}
}

// A file that is not a database but ends in .db is still kept, as bytes.
func TestBackupOfAFileThatIsNotADatabaseKeepsItsBytes(t *testing.T) {
	d := t.TempDir()
	_ = os.WriteFile(filepath.Join(d, "broken.db"), []byte("not sqlite"), 0o600)
	dir, err := backupData(d, "v0.1.0")
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "broken.db")); string(b) != "not sqlite" {
		t.Fatalf("broken.db: %q", b)
	}
}

// A plain file over the limit is still left out.
func TestBackupStillSkipsALargePlainFile(t *testing.T) {
	d := t.TempDir()
	_ = os.WriteFile(filepath.Join(d, "big.bin"), make([]byte, maxPlainCopy+1), 0o600)
	dir, err := backupData(d, "v0.1.0")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "big.bin")); err == nil {
		t.Fatal("a file over the limit was copied")
	}
}
