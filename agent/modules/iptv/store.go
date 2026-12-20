package iptv

import (
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	_ "modernc.org/sqlite" // pure Go driver: the agent stays a single static binary (CGO_ENABLED=0)
)

// dbFile holds everything of the module: categories, channel data, bouquets, packages and subscribers.
const dbFile = "iptv.db"

// Errors the API turns into status codes.
var (
	ErrNotFound    = errors.New("not found")
	ErrExists      = errors.New("already exists")
	ErrInUse       = errors.New("in use")
	ErrInvalid     = errors.New("invalid")
	ErrBadLogin    = errors.New("wrong user or password")
	ErrStaleUpdate = errors.New("older version")
)

// Subscriber states. They follow the contract with Argos (§6): pendiente has no channels and shows the installation
// message, activo watches (with Overdue a payment reminder), corte shows the payment screen, baja has no access.
const (
	StatePending = "pendiente"
	StateActive  = "activo"
	StateCut     = "corte"
	StateGone    = "baja"
)

// Kinds of subscriber: a home (FTTH) or a site such as a hotel, whose rooms are devices and whose TVs never ask the
// guest to pay.
const (
	KindHome = "hogar"
	KindSite = "sitio"
)

// How a subscriber reaches the network. Multicast suffers over a radio link (no retransmission, the lowest rate of
// the link), so a wireless subscriber's devices get unicast by default. Empty means "by the network the device
// calls from" (Config.WirelessNetworks).
const (
	AccessAuto     = ""
	AccessFiber    = "fibra"
	AccessWireless = "inalambrico"
)

// Category groups channels in the players' lists ("Deportes", "Noticias"). The id is what players save, so it never
// changes once given; a migration keeps the ids of the old panel.
type Category struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
	Sort int    `json:"sort"`
	// Kids marks a category whose channels a TV in kids mode offers by default; the subscriber can still add or
	// take out channels on their own TV.
	Kids bool `json:"kids,omitempty"`
}

// ChannelMeta is what the module adds to a service: the stable stream id players save their favourites by, the
// category, the guide id and the logo.
type ChannelMeta struct {
	ServiceID  string `json:"serviceId"`
	StreamID   int64  `json:"streamId"`
	CategoryID int64  `json:"categoryId,omitempty"`
	EPGID      string `json:"epgId,omitempty"`
	Logo       string `json:"logo,omitempty"`
}

// Bouquet is a set of channels in order ("Básico", "Deportes"). Packages and subscribers are made of bouquets. In
// the contract with Argos a bouquet is a "grupo de canales".
type Bouquet struct {
	ID       int64    `json:"id"`
	Name     string   `json:"name"`
	Sort     int      `json:"sort"`
	Channels []string `json:"channels"` // service ids, in order
}

// Package is what a subscriber buys: bouquets and limits. A package that comes from Argos carries its plan id and
// version.
type Package struct {
	ID         int64   `json:"id"`
	Name       string  `json:"name"`
	Screens    int     `json:"screens"`    // streams at the same time
	MaxDevices int     `json:"maxDevices"` // devices enabled at once; 0 means Screens+2
	Bouquets   []int64 `json:"bouquets"`
	Active     bool    `json:"active"`
	ArgosPlan  string  `json:"argosPlanId,omitempty"`
	CompanyID  string  `json:"companyId,omitempty"`
	Version    int64   `json:"version,omitempty"`
	// StartChannel is the service a TV of this package opens when it is switched on, unless the TV has its own.
	// It belongs to Nodo, not to Argos: it is set with SetPackageStart and PutPackage never changes it.
	StartChannel string `json:"startChannel,omitempty"`
	// StartAlways opens StartChannel every time, over the viewer's "last channel watched".
	StartAlways bool `json:"startAlways,omitempty"`
	// Price is what a cycle costs, in cents, for the subscribers Nodo bills (see billing.go). Nodo's own, set with
	// SetPackagePrice: Argos bills its subscribers and never sends it.
	Price int64 `json:"price"`
}

// Subscriber is a line: someone who watches with a user and a password. Password is only ever written (create, or a
// new password); it is stored hashed and never read back.
type Subscriber struct {
	ID        int64   `json:"id"`
	Username  string  `json:"username"`
	Password  string  `json:"password,omitempty"`
	Name      string  `json:"name,omitempty"`
	Contact   string  `json:"contact,omitempty"`
	Zone      string  `json:"zone,omitempty"`
	Note      string  `json:"note,omitempty"`
	Kind      string  `json:"kind"`
	Access    string  `json:"access,omitempty"` // fibra, inalambrico, or empty: by the device's network
	State     string  `json:"state"`
	Overdue   bool    `json:"overdue"`
	PackageID int64   `json:"packageId,omitempty"`
	Bouquets  []int64 `json:"bouquets"`          // on top of the package's (lines migrated from another panel have only these)
	Screens   int     `json:"screens,omitempty"` // 0: the package's
	ExpiresAt int64   `json:"expiresAt,omitempty"`
	// Argos: a linked subscriber is keyed by the Argos service; Argos owns its data, state and password.
	ArgosService string `json:"argosServiceId,omitempty"`
	ArgosClient  string `json:"argosClientId,omitempty"`
	ArgosCompany string `json:"argosCompanyId,omitempty"`
	Version      int64  `json:"version,omitempty"`
	Created      int64  `json:"created"`
	Updated      int64  `json:"updated"`
	FirstLogin   int64  `json:"firstLogin,omitempty"`
	LastSeen     int64  `json:"lastSeen,omitempty"`
	LastIP       string `json:"lastIp,omitempty"`
	// Defaults is how a device of this subscriber is set up when nobody chooses: the technician's shortcut with the
	// subscriber's password, pairing by code, or the panel left on automatic. Nodo's own, kept apart from Argos's data.
	Defaults DeviceDefaults `json:"deviceDefaults"`
	// Owner is the reseller (a panel account) that sold the line; empty for the operator's own.
	Owner string `json:"owner,omitempty"`
	// Trial is a reseller's free 24-hour line not renewed yet; Nodo removes it a few days after it ends.
	Trial bool `json:"trial,omitempty"`
}

// DeviceDefaults are the mode and deliveries a device of the subscriber starts with; empty means automatic (by the
// kind of device, what it tested and how the subscriber reaches the network).
type DeviceDefaults struct {
	Mode     string `json:"mode,omitempty"`
	Delivery string `json:"delivery,omitempty"`
	Fallback string `json:"fallback,omitempty"`
}

// Linked reports whether Argos owns the subscriber.
func (s Subscriber) Linked() bool { return s.ArgosService != "" }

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
}

// passwordIterations is lower than the panel accounts': players send the password with every request. The cache of
// verified logins keeps the cost to one hash per user and password every few minutes.
const passwordIterations = 60_000

// usernameRE is the format agreed with Argos (contract §7): 4 to 32 of [a-z0-9._-]. Lines migrated from another
// panel may break it, so the importer checks with validImported instead.
var usernameRE = regexp.MustCompile(`^[a-z0-9._-]{4,32}$`)

// validPassword is the contract's format: 8 to 64 printable ASCII characters without spaces.
func validPassword(pw string) bool {
	if len(pw) < 8 || len(pw) > 64 {
		return false
	}
	for i := 0; i < len(pw); i++ {
		if pw[i] <= ' ' || pw[i] > '~' {
			return false
		}
	}
	return true
}

// Store is the module's database plus a cache of recent good logins.
type Store struct {
	db  *sql.DB
	now func() time.Time

	mu     sync.Mutex
	logins map[[32]byte]cachedLogin

	// wireless tells whether an address is in the wireless subscribers' networks; set by the module.
	wireless func(ip string) bool
	// deviceEvent is told when a device is enabled, changed or revoked (the module reports it to Argos).
	deviceEvent func(d Device, action string)

	// gen counts the writes that can change what a TV shows (subscribers, devices, packages, messages…); the live
	// events (events.go) look again only when it moved.
	gen atomic.Uint64
}

// exec runs a write and counts it in gen.
func (s *Store) exec(query string, args ...any) (sql.Result, error) {
	res, err := s.db.Exec(query, args...)
	if err == nil {
		s.gen.Add(1)
	}
	return res, err
}

// commit commits a transaction and counts it in gen.
func (s *Store) commit(tx *sql.Tx) error {
	err := tx.Commit()
	if err == nil {
		s.gen.Add(1)
	}
	return err
}

type cachedLogin struct {
	id      int64
	expires time.Time
}

const loginCacheFor = 5 * time.Minute

// Open opens (creating it with mode 0600) the database in dir and brings its schema up to date.
func Open(dir string) (*Store, error) {
	path := filepath.Join(dir, dbFile)
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	_ = f.Close()
	_ = os.Chmod(path, 0o600)
	q := url.Values{}
	q.Add("_pragma", "busy_timeout(5000)")
	q.Add("_pragma", "journal_mode(WAL)")
	q.Add("_pragma", "foreign_keys(1)")
	db, err := sql.Open("sqlite", (&url.URL{Scheme: "file", Opaque: filepath.ToSlash(path), RawQuery: q.Encode()}).String())
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if err := db.Ping(); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("%s: %w", dbFile, err)
	}
	for _, suffix := range []string{"-wal", "-shm"} {
		_ = os.Chmod(path+suffix, 0o600)
	}
	var version int
	if err := db.QueryRow(`PRAGMA user_version`).Scan(&version); err != nil {
		_ = db.Close()
		return nil, err
	}
	if version > 0 && version < len(migrations) {
		// A database with data is about to change shape: keep a copy of what it is now, to go back to.
		if err := backupBeforeMigrating(db, path, version); err != nil {
			_ = db.Close()
			return nil, fmt.Errorf("%s: backup before migrating: %w", dbFile, err)
		}
	}
	for i := version; i < len(migrations); i++ {
		// One transaction per migration, version bump included: a failure half way rolls everything back, so the
		// next start retries the same migration instead of tripping over what the first try left behind.
		if err := migrate(db, i); err != nil {
			_ = db.Close()
			return nil, fmt.Errorf("%s: migration %d: %w", dbFile, i+1, err)
		}
	}
	return &Store{db: db, now: time.Now, logins: map[[32]byte]cachedLogin{}}, nil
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

// Close closes the database.
func (s *Store) Close() error { return s.db.Close() }

func (s *Store) forgetLogins() {
	s.mu.Lock()
	clear(s.logins)
	s.mu.Unlock()
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}

func clean(v string, max int) string {
	v = strings.TrimSpace(strings.NewReplacer("\r", " ", "\n", " ", "\x00", "").Replace(v))
	if len(v) > max {
		v = v[:max]
	}
	return v
}

// ---- categories ----

// Categories lists the categories by sort, then name.
func (s *Store) Categories() ([]Category, error) {
	rows, err := s.db.Query(`SELECT id, name, sort, kids FROM categories ORDER BY sort, name, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Category{}
	for rows.Next() {
		var c Category
		var kids int
		if err := rows.Scan(&c.ID, &c.Name, &c.Sort, &kids); err != nil {
			return nil, err
		}
		c.Kids = kids == 1
		out = append(out, c)
	}
	return out, rows.Err()
}

// PutCategory creates (ID 0, or an ID not used yet) or renames a category.
func (s *Store) PutCategory(c Category) (Category, error) {
	c.Name = clean(c.Name, 80)
	if c.Name == "" {
		return c, fmt.Errorf("%w: the category needs a name", ErrInvalid)
	}
	if c.ID == 0 {
		res, err := s.exec(`INSERT INTO categories(name, sort, kids) VALUES(?, ?, ?)`, c.Name, c.Sort, b2i(c.Kids))
		if err != nil {
			return c, err
		}
		c.ID, _ = res.LastInsertId()
		return c, nil
	}
	_, err := s.exec(`INSERT INTO categories(id, name, sort, kids) VALUES(?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET name = excluded.name, sort = excluded.sort, kids = excluded.kids`, c.ID, c.Name, c.Sort, b2i(c.Kids))
	return c, err
}

// DeleteCategory removes a category; its channels go uncategorized.
func (s *Store) DeleteCategory(id int64) error {
	res, err := s.exec(`DELETE FROM categories WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	_, err = s.exec(`UPDATE channels SET category_id = 0 WHERE category_id = ?`, id)
	return err
}

// ---- channels ----

// ChannelMetas returns the module's data of the given services, giving a stream id to those that have none yet.
func (s *Store) ChannelMetas(serviceIDs []string) (map[string]ChannelMeta, error) {
	out := make(map[string]ChannelMeta, len(serviceIDs))
	rows, err := s.db.Query(`SELECT service_id, stream_id, category_id, epg_id, logo FROM channels`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var m ChannelMeta
		if err := rows.Scan(&m.ServiceID, &m.StreamID, &m.CategoryID, &m.EPGID, &m.Logo); err != nil {
			rows.Close()
			return nil, err
		}
		out[m.ServiceID] = m
	}
	rows.Close()
	for _, id := range serviceIDs {
		if _, ok := out[id]; ok {
			continue
		}
		var next int64
		if err := s.db.QueryRow(`SELECT COALESCE(MAX(stream_id), 0) + 1 FROM channels`).Scan(&next); err != nil {
			return nil, err
		}
		if _, err := s.exec(`INSERT INTO channels(service_id, stream_id) VALUES(?, ?)`, id, next); err != nil {
			return nil, err
		}
		out[id] = ChannelMeta{ServiceID: id, StreamID: next}
	}
	return out, nil
}

// SetChannelMeta changes the category, guide id and logo of a service, and its stream id when given (a migration
// keeps the ids of the old panel). Two services cannot share a stream id.
func (s *Store) SetChannelMeta(m ChannelMeta) (ChannelMeta, error) {
	m.EPGID = clean(m.EPGID, 120)
	m.Logo = clean(m.Logo, 500)
	if m.ServiceID == "" {
		return m, fmt.Errorf("%w: no service", ErrInvalid)
	}
	if m.Logo != "" && !strings.HasPrefix(m.Logo, "http://") && !strings.HasPrefix(m.Logo, "https://") {
		if !isGalleryLogo(m.Logo) {
			return m, fmt.Errorf("%w: the logo must be an http(s) address or a logo of the gallery", ErrInvalid)
		}
		if _, _, err := s.logoData(strings.TrimPrefix(m.Logo, logoPrefix)); err != nil {
			return m, fmt.Errorf("%w: that logo is not in the gallery", ErrInvalid)
		}
	}
	cur, err := s.ChannelMetas([]string{m.ServiceID})
	if err != nil {
		return m, err
	}
	if m.StreamID == 0 {
		m.StreamID = cur[m.ServiceID].StreamID
	}
	_, err = s.exec(`UPDATE channels SET stream_id = ?, category_id = ?, epg_id = ?, logo = ? WHERE service_id = ?`,
		m.StreamID, m.CategoryID, m.EPGID, m.Logo, m.ServiceID)
	if err != nil && strings.Contains(err.Error(), "UNIQUE") {
		return m, fmt.Errorf("%w: stream id %d belongs to another channel", ErrExists, m.StreamID)
	}
	return m, err
}

// ---- bouquets ----

// Bouquets lists the bouquets with their channels.
func (s *Store) Bouquets() ([]Bouquet, error) {
	rows, err := s.db.Query(`SELECT id, name, sort FROM bouquets ORDER BY sort, name, id`)
	if err != nil {
		return nil, err
	}
	out := []Bouquet{}
	for rows.Next() {
		b := Bouquet{Channels: []string{}}
		if err := rows.Scan(&b.ID, &b.Name, &b.Sort); err != nil {
			rows.Close()
			return nil, err
		}
		out = append(out, b)
	}
	rows.Close()
	ch, err := s.db.Query(`SELECT bouquet_id, service_id FROM bouquet_channels ORDER BY bouquet_id, pos`)
	if err != nil {
		return nil, err
	}
	defer ch.Close()
	idx := map[int64]int{}
	for i, b := range out {
		idx[b.ID] = i
	}
	for ch.Next() {
		var id int64
		var svc string
		if err := ch.Scan(&id, &svc); err != nil {
			return nil, err
		}
		if i, ok := idx[id]; ok {
			out[i].Channels = append(out[i].Channels, svc)
		}
	}
	return out, ch.Err()
}

// PutBouquet creates (ID 0, or an ID not used yet) or replaces a bouquet with its channels.
func (s *Store) PutBouquet(b Bouquet) (Bouquet, error) {
	b.Name = clean(b.Name, 80)
	if b.Name == "" {
		return b, fmt.Errorf("%w: the bouquet needs a name", ErrInvalid)
	}
	if b.Channels == nil {
		b.Channels = []string{}
	}
	tx, err := s.db.Begin()
	if err != nil {
		return b, err
	}
	defer tx.Rollback()
	if b.ID == 0 {
		res, err := tx.Exec(`INSERT INTO bouquets(name, sort) VALUES(?, ?)`, b.Name, b.Sort)
		if err != nil {
			return b, err
		}
		b.ID, _ = res.LastInsertId()
	} else if _, err := tx.Exec(`INSERT INTO bouquets(id, name, sort) VALUES(?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET name = excluded.name, sort = excluded.sort`, b.ID, b.Name, b.Sort); err != nil {
		return b, err
	}
	if _, err := tx.Exec(`DELETE FROM bouquet_channels WHERE bouquet_id = ?`, b.ID); err != nil {
		return b, err
	}
	seen := map[string]bool{}
	pos := 0
	for _, svc := range b.Channels {
		if svc == "" || seen[svc] {
			continue
		}
		seen[svc] = true
		if _, err := tx.Exec(`INSERT INTO bouquet_channels(bouquet_id, service_id, pos) VALUES(?, ?, ?)`, b.ID, svc, pos); err != nil {
			return b, err
		}
		pos++
	}
	return b, s.commit(tx)
}

// DeleteBouquet removes a bouquet that no package or subscriber uses (contract §5: 409 grupo_en_uso otherwise).
func (s *Store) DeleteBouquet(id int64) error {
	var used int
	if err := s.db.QueryRow(`SELECT (SELECT COUNT(*) FROM package_bouquets WHERE bouquet_id = ?) +
		(SELECT COUNT(*) FROM subscriber_bouquets WHERE bouquet_id = ?)`, id, id).Scan(&used); err != nil {
		return err
	}
	if used > 0 {
		return fmt.Errorf("%w: the bouquet is in %d packages or subscribers", ErrInUse, used)
	}
	res, err := s.exec(`DELETE FROM bouquets WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// ---- packages ----

func (s *Store) bouquetIDs(query string, id int64) ([]int64, error) {
	rows, err := s.db.Query(query, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []int64{}
	for rows.Next() {
		var b int64
		if err := rows.Scan(&b); err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

const packageCols = `id, name, screens, max_devices, active, COALESCE(argos_plan, ''), company_id, version, start_channel, start_always, price`

func scanPackage(sc interface{ Scan(...any) error }) (Package, error) {
	var p Package
	var active, always int
	err := sc.Scan(&p.ID, &p.Name, &p.Screens, &p.MaxDevices, &active, &p.ArgosPlan, &p.CompanyID, &p.Version, &p.StartChannel, &always, &p.Price)
	p.Active = active == 1
	p.StartAlways = always == 1
	return p, err
}

// Packages lists the packages with their bouquets.
func (s *Store) Packages() ([]Package, error) {
	rows, err := s.db.Query(`SELECT ` + packageCols + ` FROM packages ORDER BY name, id`)
	if err != nil {
		return nil, err
	}
	var out []Package
	for rows.Next() {
		p, err := scanPackage(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		out = append(out, p)
	}
	rows.Close()
	for i := range out {
		if out[i].Bouquets, err = s.bouquetIDs(`SELECT bouquet_id FROM package_bouquets WHERE package_id = ? ORDER BY pos`, out[i].ID); err != nil {
			return nil, err
		}
	}
	if out == nil {
		out = []Package{}
	}
	return out, nil
}

// Package returns one package.
func (s *Store) Package(id int64) (Package, error) {
	p, err := scanPackage(s.db.QueryRow(`SELECT `+packageCols+` FROM packages WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return p, ErrNotFound
	}
	if err != nil {
		return p, err
	}
	p.Bouquets, err = s.bouquetIDs(`SELECT bouquet_id FROM package_bouquets WHERE package_id = ? ORDER BY pos`, id)
	return p, err
}

// PackageByArgosPlan finds the package of an Argos plan.
func (s *Store) PackageByArgosPlan(plan string) (Package, error) {
	var id int64
	err := s.db.QueryRow(`SELECT id FROM packages WHERE argos_plan = ?`, plan).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return Package{}, ErrNotFound
	}
	if err != nil {
		return Package{}, err
	}
	return s.Package(id)
}

func (s *Store) checkBouquets(tx *sql.Tx, ids []int64) error {
	for _, b := range ids {
		var n int
		if err := tx.QueryRow(`SELECT COUNT(*) FROM bouquets WHERE id = ?`, b).Scan(&n); err != nil {
			return err
		}
		if n == 0 {
			return fmt.Errorf("%w: bouquet %d does not exist", ErrInvalid, b)
		}
	}
	return nil
}

// PutPackage creates (ID 0) or replaces a package with its bouquets.
func (s *Store) PutPackage(p Package) (Package, error) {
	p.Name = clean(p.Name, 80)
	p.ArgosPlan = clean(p.ArgosPlan, 64)
	p.CompanyID = clean(p.CompanyID, 64)
	if p.Name == "" {
		return p, fmt.Errorf("%w: the package needs a name", ErrInvalid)
	}
	if p.Screens < 1 || p.Screens > 500 {
		return p, fmt.Errorf("%w: screens must be 1 to 500", ErrInvalid)
	}
	if p.MaxDevices < 0 || p.MaxDevices > 1000 {
		return p, fmt.Errorf("%w: devices must be 0 to 1000", ErrInvalid)
	}
	if p.Bouquets == nil {
		p.Bouquets = []int64{}
	}
	tx, err := s.db.Begin()
	if err != nil {
		return p, err
	}
	defer tx.Rollback()
	if err := s.checkBouquets(tx, p.Bouquets); err != nil {
		return p, err
	}
	var plan any
	if p.ArgosPlan != "" {
		plan = p.ArgosPlan
	}
	if p.ID == 0 {
		res, err := tx.Exec(`INSERT INTO packages(name, screens, max_devices, active, argos_plan, company_id, version) VALUES(?, ?, ?, ?, ?, ?, ?)`,
			p.Name, p.Screens, p.MaxDevices, b2i(p.Active), plan, p.CompanyID, p.Version)
		if err != nil {
			if strings.Contains(err.Error(), "UNIQUE") {
				return p, fmt.Errorf("%w: another package has that Argos plan", ErrExists)
			}
			return p, err
		}
		p.ID, _ = res.LastInsertId()
	} else {
		res, err := tx.Exec(`UPDATE packages SET name = ?, screens = ?, max_devices = ?, active = ?, argos_plan = ?, company_id = ?, version = ? WHERE id = ?`,
			p.Name, p.Screens, p.MaxDevices, b2i(p.Active), plan, p.CompanyID, p.Version, p.ID)
		if err != nil {
			return p, err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return p, ErrNotFound
		}
	}
	if _, err := tx.Exec(`DELETE FROM package_bouquets WHERE package_id = ?`, p.ID); err != nil {
		return p, err
	}
	for i, b := range dedup(p.Bouquets) {
		if _, err := tx.Exec(`INSERT INTO package_bouquets(package_id, bouquet_id, pos) VALUES(?, ?, ?)`, p.ID, b, i); err != nil {
			return p, err
		}
	}
	return p, s.commit(tx)
}

// SetPackageStart sets the channel the package's TVs open when switched on ("" for none) and whether it wins over
// the viewer's last channel. It works on Argos packages too: Argos never sends nor overwrites it.
func (s *Store) SetPackageStart(id int64, channel string, always bool) (Package, error) {
	channel = clean(channel, 64)
	if channel == "" {
		always = false
	}
	res, err := s.exec(`UPDATE packages SET start_channel = ?, start_always = ? WHERE id = ?`, channel, b2i(always), id)
	if err != nil {
		return Package{}, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return Package{}, ErrNotFound
	}
	return s.Package(id)
}

// DeletePackage removes a package no subscriber has.
func (s *Store) DeletePackage(id int64) error {
	var used int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM subscribers WHERE package_id = ?`, id).Scan(&used); err != nil {
		return err
	}
	if used > 0 {
		return fmt.Errorf("%w: %d subscribers have the package", ErrInUse, used)
	}
	res, err := s.exec(`DELETE FROM packages WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func dedup(in []int64) []int64 {
	seen := map[int64]bool{}
	out := make([]int64, 0, len(in))
	for _, v := range in {
		if v != 0 && !seen[v] {
			seen[v] = true
			out = append(out, v)
		}
	}
	return out
}

// ---- subscribers ----

const subscriberCols = `id, username, name, contact, zone, note, kind, state, overdue, COALESCE(package_id, 0), screens, expires_at,
	COALESCE(argos_service, ''), argos_client, argos_company, version, created, updated, first_login, last_seen, last_ip, access,
	device_mode, device_delivery, device_fallback, owner, trial`

func scanSubscriber(sc interface{ Scan(...any) error }) (Subscriber, error) {
	var v Subscriber
	var overdue, trial int
	err := sc.Scan(&v.ID, &v.Username, &v.Name, &v.Contact, &v.Zone, &v.Note, &v.Kind, &v.State, &overdue, &v.PackageID, &v.Screens,
		&v.ExpiresAt, &v.ArgosService, &v.ArgosClient, &v.ArgosCompany, &v.Version, &v.Created, &v.Updated, &v.FirstLogin, &v.LastSeen, &v.LastIP, &v.Access,
		&v.Defaults.Mode, &v.Defaults.Delivery, &v.Defaults.Fallback, &v.Owner, &trial)
	v.Overdue, v.Trial = overdue == 1, trial == 1
	return v, err
}

// SubscriberFilter narrows the list of subscribers.
type SubscriberFilter struct {
	Query string // in the user, name, contact or Argos service
	State string
	Owner string // only the lines of this reseller
	// Holder is the operator's filter: a reseller's user, HolderOperator (the operator's own lines) or
	// HolderResellers (any reseller's); empty for all.
	Holder string
	Limit  int
}

// The special values of SubscriberFilter.Holder; '@' is never in a panel user.
const (
	HolderOperator  = "@operador"
	HolderResellers = "@revendedores"
)

// Subscribers lists subscribers, newest first.
func (s *Store) Subscribers(f SubscriberFilter) ([]Subscriber, error) {
	q := `SELECT ` + subscriberCols + ` FROM subscribers WHERE 1 = 1`
	var args []any
	if f.Query != "" {
		like := "%" + strings.ReplaceAll(strings.ReplaceAll(f.Query, "%", ""), "_", "") + "%"
		q += ` AND (username LIKE ? OR name LIKE ? OR contact LIKE ? OR argos_service LIKE ?)`
		args = append(args, like, like, like, like)
	}
	if f.State != "" {
		q += ` AND state = ?`
		args = append(args, f.State)
	}
	if f.Owner != "" {
		q += ` AND owner = ?`
		args = append(args, f.Owner)
	}
	switch f.Holder {
	case "":
	case HolderOperator:
		q += ` AND owner = ''`
	case HolderResellers:
		q += ` AND owner != ''`
	default:
		q += ` AND owner = ?`
		args = append(args, f.Holder)
	}
	if f.Limit <= 0 || f.Limit > 5000 {
		f.Limit = 500
	}
	q += fmt.Sprintf(` ORDER BY id DESC LIMIT %d`, f.Limit)
	rows, err := s.db.Query(q, args...)
	if err != nil {
		return nil, err
	}
	out := []Subscriber{}
	for rows.Next() {
		v, err := scanSubscriber(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		out = append(out, v)
	}
	rows.Close()
	for i := range out {
		if out[i].Bouquets, err = s.bouquetIDs(`SELECT bouquet_id FROM subscriber_bouquets WHERE subscriber_id = ? ORDER BY bouquet_id`, out[i].ID); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (s *Store) subscriberWhere(where string, arg any) (Subscriber, error) {
	v, err := scanSubscriber(s.db.QueryRow(`SELECT `+subscriberCols+` FROM subscribers WHERE `+where, arg))
	if errors.Is(err, sql.ErrNoRows) {
		return v, ErrNotFound
	}
	if err != nil {
		return v, err
	}
	v.Bouquets, err = s.bouquetIDs(`SELECT bouquet_id FROM subscriber_bouquets WHERE subscriber_id = ? ORDER BY bouquet_id`, v.ID)
	return v, err
}

// Subscriber returns one subscriber.
func (s *Store) Subscriber(id int64) (Subscriber, error) { return s.subscriberWhere(`id = ?`, id) }

// SubscriberByArgos returns the subscriber linked to an Argos service.
func (s *Store) SubscriberByArgos(service string) (Subscriber, error) {
	return s.subscriberWhere(`argos_service = ?`, service)
}

func validState(st string) bool {
	return st == StatePending || st == StateActive || st == StateCut || st == StateGone
}

func normalizeSubscriber(v *Subscriber) error {
	v.Username = strings.ToLower(strings.TrimSpace(v.Username))
	v.Name, v.Contact, v.Zone, v.Note = clean(v.Name, 120), clean(v.Contact, 120), clean(v.Zone, 80), clean(v.Note, 500)
	v.ArgosService, v.ArgosClient, v.ArgosCompany = clean(v.ArgosService, 64), clean(v.ArgosClient, 64), clean(v.ArgosCompany, 64)
	if v.Kind == "" {
		v.Kind = KindHome
	}
	if v.Kind != KindHome && v.Kind != KindSite {
		return fmt.Errorf("%w: kind must be hogar or sitio", ErrInvalid)
	}
	if v.Access != AccessAuto && v.Access != AccessFiber && v.Access != AccessWireless {
		return fmt.Errorf("%w: access must be fibra, inalambrico or empty", ErrInvalid)
	}
	if v.State == "" {
		v.State = StateActive
	}
	if !validState(v.State) {
		return fmt.Errorf("%w: state must be pendiente, activo, corte or baja", ErrInvalid)
	}
	if v.Screens < 0 || v.Screens > 500 {
		return fmt.Errorf("%w: screens must be 0 to 500", ErrInvalid)
	}
	if v.Bouquets == nil {
		v.Bouquets = []int64{}
	}
	v.Bouquets = dedup(v.Bouquets)
	return nil
}

func hash(pw string) (salt, sum []byte, err error) {
	salt = make([]byte, 16)
	if _, err = rand.Read(salt); err != nil {
		return nil, nil, err
	}
	sum, err = pbkdf2.Key(sha256.New, pw, salt, passwordIterations, 32)
	return salt, sum, err
}

func nullable(v string) any {
	if v == "" {
		return nil
	}
	return v
}

// CreateSubscriber adds a subscriber; v.Password is required. strict checks the user and password against the format
// agreed with Argos; the importer of lines from another panel passes false and only rejects what cannot work.
func (s *Store) CreateSubscriber(v Subscriber, strict bool) (Subscriber, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return v, err
	}
	defer tx.Rollback()
	if v, err = s.createSubscriberTx(tx, v, strict); err != nil {
		return v, err
	}
	return v, s.commit(tx)
}

// createSubscriberTx is CreateSubscriber inside a transaction the caller commits (a reseller's sale pays with it).
func (s *Store) createSubscriberTx(tx *sql.Tx, v Subscriber, strict bool) (Subscriber, error) {
	if err := normalizeSubscriber(&v); err != nil {
		return v, err
	}
	if strict {
		if !usernameRE.MatchString(v.Username) {
			return v, fmt.Errorf("%w: the user must be 4 to 32 of a-z 0-9 . _ -", ErrInvalid)
		}
		if !validPassword(v.Password) {
			return v, fmt.Errorf("%w: the password must be 8 to 64 printable characters without spaces", ErrInvalid)
		}
	} else if !validImported(v.Username) || v.Password == "" || len(v.Password) > 128 {
		return v, fmt.Errorf("%w: user %q or its password cannot be used", ErrInvalid, v.Username)
	}
	salt, sum, err := hash(v.Password)
	if err != nil {
		return v, err
	}
	v.Password = ""
	now := s.now().Unix()
	v.Created, v.Updated = now, now
	if err := s.checkBouquets(tx, v.Bouquets); err != nil {
		return v, err
	}
	var pkg any
	if v.PackageID != 0 {
		pkg = v.PackageID
	}
	res, err := tx.Exec(`INSERT INTO subscribers(username, salt, iterations, hash, name, contact, zone, note, kind, state, overdue, package_id,
		screens, expires_at, argos_service, argos_client, argos_company, version, created, updated, access, owner) VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		v.Username, salt, passwordIterations, sum, v.Name, v.Contact, v.Zone, v.Note, v.Kind, v.State, b2i(v.Overdue), pkg,
		v.Screens, v.ExpiresAt, nullable(v.ArgosService), v.ArgosClient, v.ArgosCompany, v.Version, v.Created, v.Updated, v.Access, v.Owner)
	if err != nil {
		msg := err.Error()
		switch {
		case strings.Contains(msg, "subscribers.username"):
			return v, fmt.Errorf("%w: user %s is taken", ErrExists, v.Username)
		case strings.Contains(msg, "subscribers.argos_service"):
			return v, fmt.Errorf("%w: Argos service %s is linked already", ErrExists, v.ArgosService)
		case strings.Contains(msg, "FOREIGN KEY"):
			return v, fmt.Errorf("%w: the package does not exist", ErrInvalid)
		}
		return v, err
	}
	v.ID, _ = res.LastInsertId()
	for _, b := range v.Bouquets {
		if _, err := tx.Exec(`INSERT INTO subscriber_bouquets(subscriber_id, bouquet_id) VALUES(?, ?)`, v.ID, b); err != nil {
			return v, err
		}
	}
	return v, nil
}

// validImported accepts the users of other panels: no spaces, slashes or control characters (they go in URL paths).
func validImported(u string) bool {
	if u == "" || len(u) > 64 {
		return false
	}
	for _, r := range u {
		if r <= ' ' || r == '/' || r == '\\' || r == '?' || r == '#' || r == '%' || r == 0x7f {
			return false
		}
	}
	return true
}

// UpdateSubscriber replaces the data of a subscriber (not its user, password or login history). With a version
// (Argos), a version not newer than the stored one changes nothing and reports ErrStaleUpdate.
func (s *Store) UpdateSubscriber(v Subscriber) (Subscriber, error) {
	cur, err := s.Subscriber(v.ID)
	if err != nil {
		return v, err
	}
	if err := normalizeSubscriber(&v); err != nil {
		return v, err
	}
	if v.Version != 0 && v.Version <= cur.Version {
		return cur, ErrStaleUpdate
	}
	if v.Version == 0 {
		v.Version = cur.Version
	}
	v.Username, v.Created, v.FirstLogin, v.LastSeen, v.LastIP = cur.Username, cur.Created, cur.FirstLogin, cur.LastSeen, cur.LastIP
	v.Password = ""
	v.Updated = s.now().Unix()
	tx, err := s.db.Begin()
	if err != nil {
		return v, err
	}
	defer tx.Rollback()
	if err := s.checkBouquets(tx, v.Bouquets); err != nil {
		return v, err
	}
	var pkg any
	if v.PackageID != 0 {
		pkg = v.PackageID
	}
	if _, err := tx.Exec(`UPDATE subscribers SET name = ?, contact = ?, zone = ?, note = ?, kind = ?, state = ?, overdue = ?, package_id = ?,
		screens = ?, expires_at = ?, argos_service = ?, argos_client = ?, argos_company = ?, version = ?, updated = ?, access = ? WHERE id = ?`,
		v.Name, v.Contact, v.Zone, v.Note, v.Kind, v.State, b2i(v.Overdue), pkg, v.Screens, v.ExpiresAt,
		nullable(v.ArgosService), v.ArgosClient, v.ArgosCompany, v.Version, v.Updated, v.Access, v.ID); err != nil {
		if strings.Contains(err.Error(), "FOREIGN KEY") {
			return v, fmt.Errorf("%w: the package does not exist", ErrInvalid)
		}
		if strings.Contains(err.Error(), "UNIQUE") {
			return v, fmt.Errorf("%w: Argos service %s is linked already", ErrExists, v.ArgosService)
		}
		return v, err
	}
	if _, err := tx.Exec(`DELETE FROM subscriber_bouquets WHERE subscriber_id = ?`, v.ID); err != nil {
		return v, err
	}
	for _, b := range v.Bouquets {
		if _, err := tx.Exec(`INSERT INTO subscriber_bouquets(subscriber_id, bouquet_id) VALUES(?, ?)`, v.ID, b); err != nil {
			return v, err
		}
	}
	if err := s.commit(tx); err != nil {
		return v, err
	}
	s.forgetLogins()
	return v, nil
}

// SetPassword gives a subscriber a new password (and, when the user changes, a new user too: Argos may restore
// credentials with another user). strict applies the contract's format.
func (s *Store) SetPassword(id int64, username, pw string, strict bool) error {
	cur, err := s.Subscriber(id)
	if err != nil {
		return err
	}
	username = strings.ToLower(strings.TrimSpace(username))
	if username == "" {
		username = cur.Username
	}
	if strict && (!usernameRE.MatchString(username) || !validPassword(pw)) {
		return fmt.Errorf("%w: user or password out of format", ErrInvalid)
	}
	if !strict && (!validImported(username) || pw == "") {
		return fmt.Errorf("%w: user or password cannot be used", ErrInvalid)
	}
	salt, sum, err := hash(pw)
	if err != nil {
		return err
	}
	_, err = s.exec(`UPDATE subscribers SET username = ?, salt = ?, iterations = ?, hash = ?, updated = ? WHERE id = ?`,
		username, salt, passwordIterations, sum, s.now().Unix(), id)
	if err != nil && strings.Contains(err.Error(), "UNIQUE") {
		return fmt.Errorf("%w: user %s is taken", ErrExists, username)
	}
	s.forgetLogins()
	return err
}

// DeleteSubscriber removes a subscriber.
func (s *Store) DeleteSubscriber(id int64) error {
	res, err := s.exec(`DELETE FROM subscribers WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	s.forgetLogins()
	return nil
}

// Login checks a user and password. A good pair is remembered for a few minutes, since players repeat it with every
// request. It does not look at the state: the caller decides what each state may do.
func (s *Store) Login(username, pw string) (Subscriber, error) {
	key := sha256.Sum256([]byte(strings.ToLower(username) + "\x00" + pw))
	now := s.now()
	s.mu.Lock()
	c, ok := s.logins[key]
	s.mu.Unlock()
	if ok && now.Before(c.expires) {
		return s.Subscriber(c.id)
	}
	var id int64
	var salt, sum []byte
	var iter int
	var listKey string
	err := s.db.QueryRow(`SELECT id, salt, iterations, hash, list_key FROM subscribers WHERE username = ?`, strings.ToLower(username)).Scan(&id, &salt, &iter, &sum, &listKey)
	if errors.Is(err, sql.ErrNoRows) {
		_, _ = pbkdf2.Key(sha256.New, pw, make([]byte, 16), passwordIterations, 32) // same time as a wrong password
		return Subscriber{}, ErrBadLogin
	}
	if err != nil {
		return Subscriber{}, err
	}
	// The list key stands in for the password in a downloaded playlist (lists.go); it never opens anything else.
	if !(listKey != "" && strings.HasPrefix(pw, listKeyPrefix) && subtle.ConstantTimeCompare([]byte(pw), []byte(listKey)) == 1) {
		got, err := pbkdf2.Key(sha256.New, pw, salt, iter, len(sum))
		if err != nil || subtle.ConstantTimeCompare(got, sum) != 1 {
			return Subscriber{}, ErrBadLogin
		}
	}
	s.mu.Lock()
	if len(s.logins) > 20000 {
		clear(s.logins)
	}
	s.logins[key] = cachedLogin{id: id, expires: now.Add(loginCacheFor)}
	s.mu.Unlock()
	return s.Subscriber(id)
}

// Seen records that a subscriber used the service from ip; it reports true on the first login ever.
func (s *Store) Seen(id int64, ip string) (first bool, err error) {
	now := s.now().Unix()
	res, err := s.exec(`UPDATE subscribers SET first_login = ? WHERE id = ? AND first_login = 0`, now, id)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	_, err = s.exec(`UPDATE subscribers SET last_seen = ?, last_ip = ? WHERE id = ?`, now, ip, id)
	return n == 1, err
}

// Access is what a subscriber may watch: the channels of its package's bouquets and its own, in bouquet order.
type Access struct {
	Channels []string // service ids, in order, without repeats
	Screens  int      // streams at the same time
}

// AccessOf computes what a subscriber may watch.
func (s *Store) AccessOf(v Subscriber) (Access, error) {
	bouquets := append([]int64(nil), v.Bouquets...)
	screens := v.Screens
	if v.PackageID != 0 {
		p, err := s.Package(v.PackageID)
		if err != nil && !errors.Is(err, ErrNotFound) {
			return Access{}, err
		}
		if err == nil && p.Active {
			bouquets = append(p.Bouquets, bouquets...)
			if screens == 0 {
				screens = p.Screens
			}
		}
	}
	if screens == 0 {
		screens = 1
	}
	if v.Kind == KindSite {
		// A hotel's streams are counted per room: one per TV, however many screens the package says.
		screens = max(screens, s.siteRooms(v.ID))
	}
	all, err := s.Bouquets()
	if err != nil {
		return Access{}, err
	}
	byID := map[int64]Bouquet{}
	for _, b := range all {
		byID[b.ID] = b
	}
	seen := map[string]bool{}
	var out []string
	for _, id := range dedup(bouquets) {
		for _, svc := range byID[id].Channels {
			if !seen[svc] {
				seen[svc] = true
				out = append(out, svc)
			}
		}
	}
	return Access{Channels: out, Screens: screens}, nil
}

// CanWatch reports whether the state lets the subscriber watch now.
func (s *Store) CanWatch(v Subscriber) bool {
	if v.State != StateActive {
		return false
	}
	return v.ExpiresAt == 0 || s.now().Unix() < v.ExpiresAt
}

// sortCategories orders ids by the categories' order, unknown ones last.
func sortCategories(ids []int64, cats []Category) {
	pos := map[int64]int{}
	for i, c := range cats {
		pos[c.ID] = i
	}
	sort.SliceStable(ids, func(i, j int) bool {
		pi, oki := pos[ids[i]]
		pj, okj := pos[ids[j]]
		if oki != okj {
			return oki
		}
		return pi < pj
	})
}

// SetDeviceDefaults stores how the subscriber's devices start (panel only: Argos does not send it, and its updates
// leave it alone).
func (s *Store) SetDeviceDefaults(id int64, d DeviceDefaults) (Subscriber, error) {
	if d.Mode != "" && d.Mode != ModeSTB && d.Mode != ModeApp {
		return Subscriber{}, fmt.Errorf("%w: the mode is stb, app or empty", ErrInvalid)
	}
	probe := Device{Kind: "otro"}
	for _, x := range []string{d.Delivery, d.Fallback} {
		if x != "" && !canDeliver(probe, x) {
			return Subscriber{}, fmt.Errorf("%w: unknown delivery %q", ErrInvalid, x)
		}
	}
	if d.Delivery == "" || d.Fallback == d.Delivery {
		d.Fallback = ""
	}
	res, err := s.exec(`UPDATE subscribers SET device_mode = ?, device_delivery = ?, device_fallback = ? WHERE id = ?`, d.Mode, d.Delivery, d.Fallback, id)
	if err != nil {
		return Subscriber{}, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return Subscriber{}, ErrNotFound
	}
	return s.Subscriber(id)
}
