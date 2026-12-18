package auth

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strconv"

	_ "modernc.org/sqlite" // pure Go driver: the agent stays a single static binary (CGO_ENABLED=0)
)

// dbFile holds the accounts, the roles, the two-factor data and the ended sessions. The signing secret stays
// in its own file. users.json and revoked.json are only read once, to migrate older installations; they are
// left in place afterwards as a stale backup so that a rollback to an older binary still finds its accounts.
const dbFile = "nodo.db"

const (
	metaSchema   = "schema_version"
	metaMigrated = "users_json_migrated"
)

// migrations are applied in order; the index+1 is the schema version they bring the database to.
var migrations = []string{
	`CREATE TABLE accounts (
		name TEXT PRIMARY KEY,
		pos INTEGER NOT NULL,
		salt BLOB NOT NULL,
		iterations INTEGER NOT NULL,
		hash BLOB NOT NULL,
		epoch INTEGER NOT NULL DEFAULT 0,
		role TEXT NOT NULL DEFAULT '',
		disabled INTEGER NOT NULL DEFAULT 0,
		created INTEGER NOT NULL DEFAULT 0,
		last_login INTEGER NOT NULL DEFAULT 0,
		totp_secret BLOB,
		totp_enabled INTEGER NOT NULL DEFAULT 0,
		totp_last_step INTEGER NOT NULL DEFAULT 0,
		recovery TEXT NOT NULL DEFAULT ''
	);
	CREATE TABLE revoked (id TEXT PRIMARY KEY, expires INTEGER NOT NULL);`,
	`CREATE TABLE roles (id TEXT PRIMARY KEY, pos INTEGER NOT NULL, name TEXT NOT NULL, areas TEXT NOT NULL DEFAULT '{}');`,
}

// openDB opens (creating it with mode 0600) the database in dir and brings its schema up to date.
func openDB(dir string) (*sql.DB, error) {
	path := filepath.Join(dir, dbFile)
	// Create the file first so the database, and with it the -wal and -shm files, never exist more open.
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	_ = f.Close()
	_ = os.Chmod(path, 0o600)
	q := url.Values{}
	q.Add("_pragma", "busy_timeout(5000)")
	q.Add("_pragma", "journal_mode(WAL)")
	q.Add("_pragma", "synchronous(FULL)")
	db, err := sql.Open("sqlite", (&url.URL{Scheme: "file", Opaque: filepath.ToSlash(path), RawQuery: q.Encode()}).String())
	if err != nil {
		return nil, err
	}
	// One connection: PRAGMA data_version then reports only the writes of other connections and processes.
	db.SetMaxOpenConns(1)
	if err := db.Ping(); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("%s: %w", dbFile, err)
	}
	for _, suffix := range []string{"-wal", "-shm"} {
		_ = os.Chmod(path+suffix, 0o600)
	}
	if err := migrate(db); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("%s: %w", dbFile, err)
	}
	return db, nil
}

func migrate(db *sql.DB) error {
	if _, err := db.Exec(`CREATE TABLE IF NOT EXISTS meta (key TEXT PRIMARY KEY, value TEXT NOT NULL)`); err != nil {
		return err
	}
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	version := 0
	if v, ok, err := getMeta(tx, metaSchema); err != nil {
		return err
	} else if ok {
		version, _ = strconv.Atoi(v)
	}
	if version > len(migrations) {
		return fmt.Errorf("the database has schema %d, newer than this agent understands (%d)", version, len(migrations))
	}
	for ; version < len(migrations); version++ {
		if _, err := tx.Exec(migrations[version]); err != nil {
			return err
		}
		if err := setMeta(tx, metaSchema, strconv.Itoa(version+1)); err != nil {
			return err
		}
	}
	return tx.Commit()
}

type queryer interface {
	QueryRow(query string, args ...any) *sql.Row
	Exec(query string, args ...any) (sql.Result, error)
}

func getMeta(q queryer, key string) (string, bool, error) {
	var v string
	err := q.QueryRow(`SELECT value FROM meta WHERE key = ?`, key).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	return v, err == nil, err
}

func setMeta(q queryer, key, value string) error {
	_, err := q.Exec(`INSERT INTO meta (key, value) VALUES (?, ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value`, key, value)
	return err
}

// migrateJSON imports users.json and revoked.json once, in a single transaction. A missing users.json is a
// fresh installation. A corrupt one fails and changes nothing.
func (s *Store) migrateJSON() error {
	done, _, err := getMeta(s.db, metaMigrated)
	if err != nil {
		return err
	}
	if done != "" {
		return nil
	}
	var accounts []account
	var revoked map[string]int64
	data, err := os.ReadFile(filepath.Join(s.dir, usersFile))
	switch {
	case errors.Is(err, os.ErrNotExist):
	case err != nil:
		return err
	default:
		var doc usersDoc
		if err := json.Unmarshal(data, &doc); err != nil {
			return fmt.Errorf("%s is not valid JSON: %w", usersFile, err)
		}
		accounts = doc.Accounts
		if raw, err := os.ReadFile(filepath.Join(s.dir, revokedFile)); err == nil {
			_ = json.Unmarshal(raw, &revoked)
		}
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := writeAccounts(tx, accounts); err != nil {
		return err
	}
	for id, exp := range revoked {
		if _, err := tx.Exec(`INSERT OR REPLACE INTO revoked (id, expires) VALUES (?, ?)`, id, exp); err != nil {
			return err
		}
	}
	if err := setMeta(tx, metaMigrated, strconv.FormatInt(s.now().Unix(), 10)); err != nil {
		return err
	}
	return tx.Commit()
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}

// writeAccounts makes the accounts table equal to the given set: upsert what is present, delete the rest.
func writeAccounts(tx *sql.Tx, accounts []account) error {
	keep := make(map[string]bool, len(accounts))
	for pos, a := range accounts {
		rec, err := json.Marshal(a.Recovery)
		if err != nil {
			return err
		}
		keep[a.Name] = true
		if a.Salt == nil {
			a.Salt = []byte{}
		}
		if a.Hash == nil {
			a.Hash = []byte{}
		}
		_, err = tx.Exec(`INSERT INTO accounts (name, pos, salt, iterations, hash, epoch, role, disabled, created, last_login,
				totp_secret, totp_enabled, totp_last_step, recovery)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT(name) DO UPDATE SET pos = excluded.pos, salt = excluded.salt, iterations = excluded.iterations,
				hash = excluded.hash, epoch = excluded.epoch, role = excluded.role, disabled = excluded.disabled,
				created = excluded.created, last_login = excluded.last_login, totp_secret = excluded.totp_secret,
				totp_enabled = excluded.totp_enabled, totp_last_step = excluded.totp_last_step, recovery = excluded.recovery`,
			a.Name, pos, a.Salt, a.Iterations, a.Hash, a.Epoch, a.Role, b2i(a.Disabled), a.Created, a.LastLogin,
			a.TOTPSecret, b2i(a.TOTPEnabled), a.TOTPLastStep, string(rec))
		if err != nil {
			return err
		}
	}
	rows, err := tx.Query(`SELECT name FROM accounts`)
	if err != nil {
		return err
	}
	var stale []string
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			rows.Close()
			return err
		}
		if !keep[n] {
			stale = append(stale, n)
		}
	}
	if err := rows.Close(); err != nil {
		return err
	}
	for _, n := range stale {
		if _, err := tx.Exec(`DELETE FROM accounts WHERE name = ?`, n); err != nil {
			return err
		}
	}
	return nil
}

// loadAccounts reads the accounts in their stored order.
func (s *Store) loadAccounts() ([]account, error) {
	rows, err := s.db.Query(`SELECT name, salt, iterations, hash, epoch, role, disabled, created, last_login,
		totp_secret, totp_enabled, totp_last_step, recovery FROM accounts ORDER BY pos`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []account
	for rows.Next() {
		var a account
		var disabled, totp int
		var rec string
		if err := rows.Scan(&a.Name, &a.Salt, &a.Iterations, &a.Hash, &a.Epoch, &a.Role, &disabled, &a.Created, &a.LastLogin,
			&a.TOTPSecret, &totp, &a.TOTPLastStep, &rec); err != nil {
			return nil, err
		}
		a.Disabled, a.TOTPEnabled = disabled != 0, totp != 0
		if rec != "" {
			if err := json.Unmarshal([]byte(rec), &a.Recovery); err != nil {
				return nil, err
			}
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

func (s *Store) loadRevoked() (map[string]int64, error) {
	rows, err := s.db.Query(`SELECT id, expires FROM revoked WHERE expires > ?`, s.now().Unix())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int64{}
	for rows.Next() {
		var id string
		var exp int64
		if err := rows.Scan(&id, &exp); err != nil {
			return nil, err
		}
		out[id] = exp
	}
	return out, rows.Err()
}

func (s *Store) dataVersion() int64 {
	var v int64
	if s.db.QueryRow(`PRAGMA data_version`).Scan(&v) != nil {
		return -1
	}
	return v
}

// reload reads accounts and ended sessions from the database.
func (s *Store) reload() error {
	v := s.dataVersion()
	accounts, err := s.loadAccounts()
	if err != nil {
		return err
	}
	revoked, err := s.loadRevoked()
	if err != nil {
		return err
	}
	roles, err := s.loadRoles()
	if err != nil {
		return err
	}
	s.accounts, s.revoked, s.roles, s.dataVer = accounts, revoked, roles, v
	return nil
}

// refresh rereads the database when another process (the passwd command) wrote to it. Caller holds s.mu.
func (s *Store) refresh() {
	if v := s.dataVersion(); v >= 0 && v != s.dataVer {
		_ = s.reload()
	}
}

// save writes the whole account set in one transaction: a crash leaves the old set or the new one.
func (s *Store) save() error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := writeAccounts(tx, s.accounts); err != nil {
		return err
	}
	if err := writeRoles(tx, s.roles); err != nil {
		return err
	}
	return tx.Commit()
}

// Close releases the database.
func (s *Store) Close() error { return s.db.Close() }
