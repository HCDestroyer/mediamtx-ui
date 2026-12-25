// The schema of iptv.db as an ordered list of migrations, and the copy and transaction each one runs with.
package iptv

import (
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

var migrations = []string{
	`CREATE TABLE categories (id INTEGER PRIMARY KEY, name TEXT NOT NULL, sort INTEGER NOT NULL DEFAULT 0);
	CREATE TABLE channels (
		service_id TEXT PRIMARY KEY,
		stream_id INTEGER NOT NULL UNIQUE,
		category_id INTEGER NOT NULL DEFAULT 0,
		epg_id TEXT NOT NULL DEFAULT '',
		logo TEXT NOT NULL DEFAULT ''
	);
	CREATE TABLE bouquets (id INTEGER PRIMARY KEY, name TEXT NOT NULL, sort INTEGER NOT NULL DEFAULT 0);
	CREATE TABLE bouquet_channels (
		bouquet_id INTEGER NOT NULL REFERENCES bouquets(id) ON DELETE CASCADE,
		service_id TEXT NOT NULL,
		pos INTEGER NOT NULL,
		PRIMARY KEY (bouquet_id, service_id)
	);
	CREATE TABLE packages (
		id INTEGER PRIMARY KEY,
		name TEXT NOT NULL,
		screens INTEGER NOT NULL DEFAULT 1,
		max_devices INTEGER NOT NULL DEFAULT 0,
		active INTEGER NOT NULL DEFAULT 1,
		argos_plan TEXT UNIQUE,
		company_id TEXT NOT NULL DEFAULT '',
		version INTEGER NOT NULL DEFAULT 0
	);
	CREATE TABLE package_bouquets (
		package_id INTEGER NOT NULL REFERENCES packages(id) ON DELETE CASCADE,
		bouquet_id INTEGER NOT NULL REFERENCES bouquets(id),
		pos INTEGER NOT NULL,
		PRIMARY KEY (package_id, bouquet_id)
	);
	CREATE TABLE subscribers (
		id INTEGER PRIMARY KEY,
		username TEXT NOT NULL UNIQUE,
		salt BLOB NOT NULL,
		iterations INTEGER NOT NULL,
		hash BLOB NOT NULL,
		name TEXT NOT NULL DEFAULT '',
		contact TEXT NOT NULL DEFAULT '',
		zone TEXT NOT NULL DEFAULT '',
		note TEXT NOT NULL DEFAULT '',
		kind TEXT NOT NULL DEFAULT 'hogar',
		state TEXT NOT NULL DEFAULT 'activo',
		overdue INTEGER NOT NULL DEFAULT 0,
		package_id INTEGER REFERENCES packages(id),
		screens INTEGER NOT NULL DEFAULT 0,
		expires_at INTEGER NOT NULL DEFAULT 0,
		argos_service TEXT UNIQUE,
		argos_client TEXT NOT NULL DEFAULT '',
		argos_company TEXT NOT NULL DEFAULT '',
		version INTEGER NOT NULL DEFAULT 0,
		created INTEGER NOT NULL,
		updated INTEGER NOT NULL,
		first_login INTEGER NOT NULL DEFAULT 0,
		last_seen INTEGER NOT NULL DEFAULT 0,
		last_ip TEXT NOT NULL DEFAULT ''
	);
	CREATE TABLE subscriber_bouquets (
		subscriber_id INTEGER NOT NULL REFERENCES subscribers(id) ON DELETE CASCADE,
		bouquet_id INTEGER NOT NULL REFERENCES bouquets(id),
		PRIMARY KEY (subscriber_id, bouquet_id)
	);`,
	// Idempotency-Key of the integration API (contract §3): the answer of each key for 48 hours.
	`CREATE TABLE idempotency (key TEXT PRIMARY KEY, digest TEXT NOT NULL, status INTEGER NOT NULL, response TEXT NOT NULL, created INTEGER NOT NULL);`,
	// Devices of the Nodo app (devices.go).
	deviceMigration,
	siteMigration,
	`ALTER TABLE subscribers ADD COLUMN access TEXT NOT NULL DEFAULT '';`,
	outboxMigration,
	syncMigration,
	`ALTER TABLE subscribers ADD COLUMN device_mode TEXT NOT NULL DEFAULT '';
	ALTER TABLE subscribers ADD COLUMN device_delivery TEXT NOT NULL DEFAULT '';
	ALTER TABLE subscribers ADD COLUMN device_fallback TEXT NOT NULL DEFAULT '';`,
	`ALTER TABLE packages ADD COLUMN start_channel TEXT NOT NULL DEFAULT '';
	ALTER TABLE packages ADD COLUMN start_always INTEGER NOT NULL DEFAULT 0;`,
	`ALTER TABLE devices ADD COLUMN net TEXT NOT NULL DEFAULT '';
	ALTER TABLE devices ADD COLUMN net_at INTEGER NOT NULL DEFAULT 0;`,
	`ALTER TABLE packages ADD COLUMN price INTEGER NOT NULL DEFAULT 0;
	CREATE TABLE billing (
		subscriber_id INTEGER PRIMARY KEY REFERENCES subscribers(id) ON DELETE CASCADE,
		day INTEGER NOT NULL,
		grace INTEGER NOT NULL,
		since INTEGER NOT NULL,
		auto_cut INTEGER NOT NULL DEFAULT 0
	);
	CREATE TABLE ledger (
		id INTEGER PRIMARY KEY,
		subscriber_id INTEGER NOT NULL REFERENCES subscribers(id) ON DELETE CASCADE,
		kind TEXT NOT NULL,
		amount INTEGER NOT NULL,
		period TEXT NOT NULL DEFAULT '',
		method TEXT NOT NULL DEFAULT '',
		note TEXT NOT NULL DEFAULT '',
		at INTEGER NOT NULL,
		actor TEXT NOT NULL DEFAULT ''
	);
	CREATE UNIQUE INDEX ledger_cycle ON ledger(subscriber_id, period) WHERE kind = 'cargo';
	CREATE INDEX ledger_subscriber ON ledger(subscriber_id, at);`,
	`ALTER TABLE categories ADD COLUMN kids INTEGER NOT NULL DEFAULT 0;`,
	messagesTable,
	netDaysTable,
	messageImagesTable,
	epgTable,
	audienceTable,
	channelDaysTable,
	logosTable,
	`ALTER TABLE subscribers ADD COLUMN list_key TEXT NOT NULL DEFAULT '';`,
	messagesPlaceColumns,
	messageSeqTable,
	messageOnceTables,
	resellerTables,
	resellerTrialsColumn,
	subscriberTrialColumn,
	radioStationsTable,
	subscriberPausedColumn,
}

// backupsKept is how many pre-migration copies stay on disk (the newest ones).
const backupsKept = 3

// backupBeforeMigrating writes <db>.bak-v<version> next to the database: a consistent snapshot (VACUUM INTO reads the
// write-ahead log too, unlike copying the file) with mode 0600. Older copies beyond backupsKept are deleted.
func backupBeforeMigrating(db *sql.DB, path string, version int) error {
	dst := fmt.Sprintf("%s.bak-v%d", path, version)
	if err := os.Remove(dst); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if _, err := db.Exec(`VACUUM INTO '` + strings.ReplaceAll(dst, "'", "''") + `'`); err != nil {
		return err
	}
	if err := os.Chmod(dst, 0o600); err != nil {
		return err
	}
	old, _ := filepath.Glob(path + ".bak-v*")
	type copyOf struct {
		v    int
		name string
	}
	var all []copyOf
	for _, name := range old {
		if v, err := strconv.Atoi(strings.TrimPrefix(name, path+".bak-v")); err == nil {
			all = append(all, copyOf{v, name})
		}
	}
	sort.Slice(all, func(i, j int) bool { return all[i].v > all[j].v })
	for i := backupsKept; i < len(all); i++ {
		_ = os.Remove(all[i].name)
	}
	return nil
}

// migrate applies migrations[i] and records it as the schema version, or leaves the database untouched.
func migrate(db *sql.DB, i int) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.Exec(migrations[i]); err != nil {
		return err
	}
	if _, err := tx.Exec(fmt.Sprintf(`PRAGMA user_version = %d`, i+1)); err != nil {
		return err
	}
	return tx.Commit()
}
