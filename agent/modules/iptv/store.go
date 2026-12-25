package iptv

import (
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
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
	// Paused is a cut the reseller made on its own line, which it may undo; the operator's cuts it may not.
	Paused bool `json:"paused,omitempty"`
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
