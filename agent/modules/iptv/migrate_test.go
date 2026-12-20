package iptv

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"reflect"
	"testing"
)

// rawDB opens the database file the way Open does, without migrating it.
func rawDB(t *testing.T, dir string) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+filepath.ToSlash(filepath.Join(dir, dbFile))+"?_pragma=foreign_keys(1)")
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	return db
}

// buildAt creates the database a node would have if it last ran when only the first n migrations existed.
func buildAt(t *testing.T, dir string, n int) {
	t.Helper()
	db := rawDB(t, dir)
	for i := 0; i < n; i++ {
		if _, err := db.Exec(migrations[i]); err != nil {
			t.Fatalf("migration %d: %v", i+1, err)
		}
	}
	if _, err := db.Exec(fmt.Sprintf(`PRAGMA user_version = %d`, n)); err != nil {
		t.Fatal(err)
	}
	if n < 1 {
		return
	}
	// Rows written with the very first schema: what every older node already holds.
	for _, q := range []string{
		`INSERT INTO categories (id, name, sort) VALUES (1, 'Noticias', 1)`,
		`INSERT INTO channels (service_id, stream_id, category_id) VALUES ('svc-1', 101, 1)`,
		`INSERT INTO bouquets (id, name, sort) VALUES (1, 'Basico', 1)`,
		`INSERT INTO bouquet_channels (bouquet_id, service_id, pos) VALUES (1, 'svc-1', 1)`,
		`INSERT INTO packages (id, name, screens) VALUES (1, 'Familiar', 2)`,
		`INSERT INTO package_bouquets (package_id, bouquet_id, pos) VALUES (1, 1, 1)`,
		`INSERT INTO subscribers (id, username, salt, iterations, hash, name, package_id, created, updated)
			VALUES (1, 'maria.lopez', x'0102', 60000, x'0304', 'Maria', 1, 1000, 1000)`,
		`INSERT INTO subscriber_bouquets (subscriber_id, bouquet_id) VALUES (1, 1)`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatalf("seed at version %d: %v (%s)", n, err, q)
		}
	}
}

// schemaOf lists every table with its columns and every index, so two databases can be compared.
func schemaOf(t *testing.T, db *sql.DB) map[string]any {
	t.Helper()
	out := map[string]any{}
	rows, err := db.Query(`SELECT type, name FROM sqlite_master WHERE name NOT LIKE 'sqlite_%' ORDER BY name`)
	if err != nil {
		t.Fatal(err)
	}
	var objs [][2]string
	for rows.Next() {
		var kind, name string
		if err := rows.Scan(&kind, &name); err != nil {
			t.Fatal(err)
		}
		objs = append(objs, [2]string{kind, name})
	}
	_ = rows.Close()
	for _, o := range objs {
		if o[0] != "table" {
			out[o[0]+" "+o[1]] = true
			continue
		}
		cols := []string{}
		c, err := db.Query(fmt.Sprintf(`PRAGMA table_info(%q)`, o[1]))
		if err != nil {
			t.Fatal(err)
		}
		for c.Next() {
			var cid, notnull, pk int
			var name, typ string
			var dflt sql.NullString
			if err := c.Scan(&cid, &name, &typ, &notnull, &dflt, &pk); err != nil {
				t.Fatal(err)
			}
			cols = append(cols, fmt.Sprintf("%s %s nn=%d dflt=%s pk=%d", name, typ, notnull, dflt.String, pk))
		}
		_ = c.Close()
		// Column order differs between ALTER TABLE ADD COLUMN and a fresh CREATE, so compare as a set.
		set := map[string]bool{}
		for _, c := range cols {
			set[c] = true
		}
		out["table "+o[1]] = set
	}
	return out
}

func count(t *testing.T, db *sql.DB, q string) int {
	t.Helper()
	var n int
	if err := db.QueryRow(q).Scan(&n); err != nil {
		t.Fatalf("%s: %v", q, err)
	}
	return n
}

// Every database a node can hold, from the first schema to the one before the latest, must open on the current
// code with its rows intact and end on the same schema as a new install.
func TestEveryOlderDatabaseUpgradesKeepingItsData(t *testing.T) {
	fresh := t.TempDir()
	s, err := Open(fresh)
	if err != nil {
		t.Fatal(err)
	}
	_ = s.Close()
	want := schemaOf(t, rawDB(t, fresh))

	for from := 1; from < len(migrations); from++ {
		t.Run(fmt.Sprintf("from_v%d", from), func(t *testing.T) {
			dir := t.TempDir()
			buildAt(t, dir, from)
			s, err := Open(dir)
			if err != nil {
				t.Fatalf("upgrade from version %d: %v", from, err)
			}
			if err := s.Close(); err != nil {
				t.Fatal(err)
			}
			db := rawDB(t, dir)
			if v := count(t, db, `PRAGMA user_version`); v != len(migrations) {
				t.Fatalf("user_version %d, want %d", v, len(migrations))
			}
			for q, n := range map[string]int{
				`SELECT COUNT(*) FROM categories WHERE name = 'Noticias'`:                            1,
				`SELECT COUNT(*) FROM channels WHERE service_id = 'svc-1' AND stream_id = 101`:       1,
				`SELECT COUNT(*) FROM bouquet_channels`:                                              1,
				`SELECT COUNT(*) FROM package_bouquets`:                                              1,
				`SELECT COUNT(*) FROM packages WHERE name = 'Familiar' AND screens = 2`:              1,
				`SELECT COUNT(*) FROM subscribers WHERE username = 'maria.lopez' AND package_id = 1`: 1,
				`SELECT COUNT(*) FROM subscriber_bouquets`:                                           1,
			} {
				if got := count(t, db, q); got != n {
					t.Errorf("%s: %d, want %d", q, got, n)
				}
			}
			var check string
			if err := db.QueryRow(`PRAGMA integrity_check`).Scan(&check); err != nil || check != "ok" {
				t.Errorf("integrity_check: %q %v", check, err)
			}
			if n := count(t, db, `SELECT COUNT(*) FROM pragma_foreign_key_check`); n != 0 {
				t.Errorf("%d foreign key violations after the upgrade", n)
			}
			if got := schemaOf(t, db); !reflect.DeepEqual(got, want) {
				for k := range want {
					if !reflect.DeepEqual(got[k], want[k]) {
						t.Errorf("%s differs from a new install:\n upgraded: %v\n new:      %v", k, got[k], want[k])
					}
				}
				for k := range got {
					if _, ok := want[k]; !ok {
						t.Errorf("%s exists only in the upgraded database", k)
					}
				}
			}
		})
	}
}

// Opening an up-to-date database again changes nothing and loses nothing.
func TestOpeningAnUpToDateDatabaseAgainIsHarmless(t *testing.T) {
	dir := t.TempDir()
	buildAt(t, dir, 1)
	for i := 0; i < 3; i++ {
		s, err := Open(dir)
		if err != nil {
			t.Fatalf("open %d: %v", i+1, err)
		}
		_ = s.Close()
	}
	db := rawDB(t, dir)
	if n := count(t, db, `SELECT COUNT(*) FROM subscribers`); n != 1 {
		t.Fatalf("%d subscribers, want 1", n)
	}
}

// A migration that fails half way must leave the database as it was, so that fixing the migration and starting
// again works. Without that the agent would never start again on that node ("duplicate column").
func TestAFailedMigrationLeavesNoTraceAndCanBeRetried(t *testing.T) {
	saved := migrations
	t.Cleanup(func() { migrations = saved })

	dir := t.TempDir()
	buildAt(t, dir, len(saved))

	migrations = append(append([]string{}, saved...),
		`ALTER TABLE categories ADD COLUMN probe TEXT NOT NULL DEFAULT '';
		SELECT * FROM table_that_does_not_exist;`)
	if s, err := Open(dir); err == nil {
		_ = s.Close()
		t.Fatal("a failing migration was accepted")
	}
	db := rawDB(t, dir)
	if v := count(t, db, `PRAGMA user_version`); v != len(saved) {
		t.Fatalf("user_version moved to %d after a failed migration", v)
	}
	if n := count(t, db, `SELECT COUNT(*) FROM pragma_table_info('categories') WHERE name = 'probe'`); n != 0 {
		t.Fatal("the failed migration left its first statement applied")
	}
	_ = db.Close()

	migrations = append(append([]string{}, saved...), `ALTER TABLE categories ADD COLUMN probe TEXT NOT NULL DEFAULT '';`)
	s, err := Open(dir)
	if err != nil {
		t.Fatalf("the corrected migration does not apply: %v", err)
	}
	_ = s.Close()
}

// Upgrading a database that holds data leaves a copy of it as it was, readable and complete.
func TestUpgradeKeepsACopyOfTheDatabaseAsItWas(t *testing.T) {
	dir := t.TempDir()
	buildAt(t, dir, 10)
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	_ = s.Close()

	bak := filepath.Join(dir, dbFile+".bak-v10")
	if fi, err := os.Stat(bak); err != nil {
		t.Fatalf("no backup: %v", err)
	} else if runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600 {
		t.Errorf("backup mode %v, want 0600", fi.Mode().Perm())
	}
	cp, err := sql.Open("sqlite", "file:"+filepath.ToSlash(bak))
	if err != nil {
		t.Fatal(err)
	}
	defer cp.Close()
	if v := count(t, cp, `PRAGMA user_version`); v != 10 {
		t.Errorf("backup is at version %d, want 10 (the one it was taken at)", v)
	}
	if n := count(t, cp, `SELECT COUNT(*) FROM subscribers WHERE username = 'maria.lopez'`); n != 1 {
		t.Errorf("backup lacks the subscriber")
	}
	if n := count(t, cp, `SELECT COUNT(*) FROM pragma_table_info('categories') WHERE name = 'kids'`); n != 0 {
		t.Errorf("backup already has the new schema")
	}
}

// A new install and an up-to-date database need no copy.
func TestNoBackupWhenThereIsNothingToMigrate(t *testing.T) {
	dir := t.TempDir()
	for i := 0; i < 2; i++ {
		s, err := Open(dir)
		if err != nil {
			t.Fatal(err)
		}
		_ = s.Close()
	}
	if m, _ := filepath.Glob(filepath.Join(dir, dbFile+".bak-v*")); len(m) != 0 {
		t.Fatalf("unexpected backups: %v", m)
	}
}

// Only the newest copies stay, so a node that upgrades often does not fill its disk.
func TestOldBackupsArePruned(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, dbFile)
	for _, v := range []int{2, 5, 7, 9} {
		if err := os.WriteFile(fmt.Sprintf("%s.bak-v%d", path, v), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	buildAt(t, dir, 20)
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	_ = s.Close()
	m, _ := filepath.Glob(path + ".bak-v*")
	if len(m) != backupsKept {
		t.Fatalf("%d backups kept, want %d: %v", len(m), backupsKept, m)
	}
	for _, v := range []int{2, 5} {
		if _, err := os.Stat(fmt.Sprintf("%s.bak-v%d", path, v)); err == nil {
			t.Errorf("backup v%d should have been pruned", v)
		}
	}
}

// A failed migration still leaves the copy, and the database is the one it was.
func TestFailedMigrationLeavesTheBackupToGoBackTo(t *testing.T) {
	saved := migrations
	t.Cleanup(func() { migrations = saved })
	dir := t.TempDir()
	buildAt(t, dir, len(saved))
	migrations = append(append([]string{}, saved...), `SELECT * FROM table_that_does_not_exist;`)
	if s, err := Open(dir); err == nil {
		_ = s.Close()
		t.Fatal("a failing migration was accepted")
	}
	if _, err := os.Stat(filepath.Join(dir, fmt.Sprintf("%s.bak-v%d", dbFile, len(saved)))); err != nil {
		t.Fatalf("no backup to go back to: %v", err)
	}
}
