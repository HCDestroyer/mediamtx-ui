package tunnel

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"

	_ "modernc.org/sqlite" // same pure Go driver as the accounts
)

// DBStore keeps the state as one JSON row in nodo.db (the accounts' database, mode 0600), in its own table: the
// accounts' schema and migrations are not involved.
type DBStore struct {
	db *sql.DB
}

// OpenDB opens <dir>/nodo.db and creates the table if needed.
func OpenDB(dir string) (*DBStore, error) {
	path := filepath.Join(dir, "nodo.db")
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	_ = f.Close()
	q := url.Values{}
	q.Add("_pragma", "busy_timeout(5000)")
	q.Add("_pragma", "journal_mode(WAL)")
	q.Add("_pragma", "synchronous(FULL)")
	db, err := sql.Open("sqlite", (&url.URL{Scheme: "file", Opaque: filepath.ToSlash(path), RawQuery: q.Encode()}).String())
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(`CREATE TABLE IF NOT EXISTS tunnel_state (id INTEGER PRIMARY KEY CHECK (id = 1), data TEXT NOT NULL)`); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("nodo.db: %w", err)
	}
	return &DBStore{db: db}, nil
}

// Load returns the saved state; none saved yet is the "off" state.
func (s *DBStore) Load() (State, error) {
	var data string
	err := s.db.QueryRow(`SELECT data FROM tunnel_state WHERE id = 1`).Scan(&data)
	if errors.Is(err, sql.ErrNoRows) {
		return State{}, nil
	}
	if err != nil {
		return State{}, err
	}
	var st State
	if err := json.Unmarshal([]byte(data), &st); err != nil {
		return State{}, fmt.Errorf("tunnel state in nodo.db is damaged: %w", err)
	}
	return st, nil
}

// Save replaces the state.
func (s *DBStore) Save(st State) error {
	data, err := json.Marshal(st)
	if err != nil {
		return err
	}
	_, err = s.db.Exec(`INSERT INTO tunnel_state (id, data) VALUES (1, ?) ON CONFLICT(id) DO UPDATE SET data = excluded.data`, string(data))
	return err
}

// Close closes the database.
func (s *DBStore) Close() error { return s.db.Close() }
