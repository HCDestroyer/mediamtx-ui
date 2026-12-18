// Package auth holds the panel accounts of the agent: passwords hashed with PBKDF2-HMAC-SHA256, signed
// session tokens that survive restarts, and a login rate limiter. Only the standard library is used.
package auth

import (
	"crypto/hmac"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

// Iterations is the PBKDF2 cost for new passwords (OWASP 2023 guidance for HMAC-SHA256). Tests lower it.
var Iterations = 600_000

const (
	usersFile   = "users.json"
	secretFile  = "secret"
	revokedFile = "revoked.json"
	// MinPassword is the shortest accepted password, in characters.
	MinPassword = 8
	maxPassword = 256
	// SessionTTL is how long a login lasts.
	SessionTTL = 12 * time.Hour
)

var (
	ErrExists      = errors.New("an account already exists")
	ErrNoAccount   = errors.New("account not found")
	ErrBadLogin    = errors.New("wrong username or password")
	ErrWeak        = fmt.Errorf("the password must have at least %d characters", MinPassword)
	ErrBadUsername = errors.New("the username must be 1 to 64 characters with no spaces")
)

type account struct {
	Name       string `json:"name"`
	Salt       []byte `json:"salt"`
	Iterations int    `json:"iterations"`
	Hash       []byte `json:"hash"`
	// Epoch changes with every password change and invalidates the sessions issued before it.
	Epoch int `json:"epoch"`
	// Role is admin, operator or viewer; accounts created before roles existed are admins.
	Role      string `json:"role,omitempty"`
	Disabled  bool   `json:"disabled,omitempty"`
	Created   int64  `json:"created,omitempty"`
	LastLogin int64  `json:"lastLogin,omitempty"`
	// Two-factor authentication (TOTP, RFC 6238). The secret is pending until the first code proves the
	// authenticator app has it.
	TOTPSecret   []byte         `json:"totpSecret,omitempty"`
	TOTPEnabled  bool           `json:"totpEnabled,omitempty"`
	TOTPLastStep int64          `json:"totpLastStep,omitempty"` // a code is valid once
	Recovery     []recoveryCode `json:"recovery,omitempty"`
}

type recoveryCode struct {
	Hash []byte `json:"hash"`
	Used bool   `json:"used,omitempty"`
}

type usersDoc struct {
	Version  int       `json:"version"`
	Accounts []account `json:"accounts"`
}

// Store reads and writes the accounts and signs sessions.
type Store struct {
	dir string
	now func() time.Time

	mu       sync.Mutex
	accounts []account
	roles    []CustomRole
	db       *sql.DB
	dataVer  int64 // PRAGMA data_version as last read, so `passwd` run while the agent is up takes effect
	secret   []byte
	revoked  map[string]int64 // ended sessions (logout) until their natural expiry
	dummy    account          // verified against when the user does not exist, so timing does not reveal it
}

// Open opens <dir>/nodo.db (creating it, and importing users.json once if present) and loads the signing secret,
// creating it.
func Open(dir string) (*Store, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	s := &Store{dir: dir, now: time.Now}
	// A corrupt users.json must fail before the database is touched.
	if data, err := os.ReadFile(filepath.Join(dir, usersFile)); err == nil {
		var doc usersDoc
		if err := json.Unmarshal(data, &doc); err != nil {
			return nil, fmt.Errorf("%s is not valid JSON: %w", usersFile, err)
		}
	}
	db, err := openDB(dir)
	if err != nil {
		return nil, err
	}
	s.db = db
	if err := s.migrateJSON(); err != nil {
		_ = db.Close()
		return nil, err
	}
	if err := s.reload(); err != nil {
		_ = db.Close()
		return nil, err
	}
	if s.secret, err = loadSecret(filepath.Join(dir, secretFile)); err != nil {
		_ = db.Close()
		return nil, err
	}
	s.dummy, err = hashPassword("dummy", "dummy-password")
	return s, err
}

func loadSecret(path string) ([]byte, error) {
	if b, err := os.ReadFile(path); err == nil && len(b) >= 32 {
		return b, nil
	}
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return nil, err
	}
	return b, writeFile(path, b)
}

func writeFile(path string, data []byte) error {
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func validUsername(name string) bool {
	n := utf8.RuneCountInString(name)
	return n >= 1 && n <= 64 && name == strings.TrimSpace(name) && !strings.ContainsAny(name, " \t\r\n\x00")
}

func validPassword(pw string) error {
	if utf8.RuneCountInString(pw) < MinPassword || len(pw) > maxPassword {
		return ErrWeak
	}
	return nil
}

func hashPassword(name, pw string) (account, error) {
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return account{}, err
	}
	hash, err := pbkdf2.Key(sha256.New, pw, salt, Iterations, 32)
	return account{Name: name, Salt: salt, Iterations: Iterations, Hash: hash}, err
}

func (a account) matches(pw string) bool {
	hash, err := pbkdf2.Key(sha256.New, pw, a.Salt, a.Iterations, len(a.Hash))
	return err == nil && subtle.ConstantTimeCompare(hash, a.Hash) == 1
}

// HasAccounts reports whether the first-run setup is done.
func (s *Store) HasAccounts() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.refresh()
	return len(s.accounts) > 0
}

func (s *Store) find(name string) int {
	for i, a := range s.accounts {
		if a.Name == name {
			return i
		}
	}
	return -1
}

// Create adds the first account; it fails when one exists (first-run setup cannot take over a panel).
func (s *Store) Create(name, pw string) error {
	if !validUsername(name) {
		return ErrBadUsername
	}
	if err := validPassword(pw); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.refresh()
	if len(s.accounts) > 0 {
		return ErrExists
	}
	a, err := hashPassword(name, pw)
	if err != nil {
		return err
	}
	s.accounts = append(s.accounts, a)
	return s.save()
}

// Set creates the account or resets its password (the `passwd` command); older sessions stop working.
func (s *Store) Set(name, pw string) error {
	if !validUsername(name) {
		return ErrBadUsername
	}
	if err := validPassword(pw); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.refresh()
	a, err := hashPassword(name, pw)
	if err != nil {
		return err
	}
	if i := s.find(name); i >= 0 {
		// Only the password changes: role, two-factor and the rest stay.
		keep := s.accounts[i]
		keep.Salt, keep.Iterations, keep.Hash, keep.Epoch = a.Salt, a.Iterations, a.Hash, keep.Epoch+1
		s.accounts[i] = keep
	} else {
		s.accounts = append(s.accounts, a)
	}
	return s.save()
}

// Epoch returns the current session epoch of an account without hashing anything, so callers that cache
// a successful login can tell cheaply whether the password changed since.
func (s *Store) Epoch(name string) (int, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.refresh()
	i := s.find(name)
	if i < 0 {
		return 0, false
	}
	return s.accounts[i].Epoch, true
}

// Verify checks a login and returns the account's session epoch.
func (s *Store) Verify(name, pw string) (epoch int, err error) {
	s.mu.Lock()
	s.refresh()
	i := s.find(name)
	acc := s.dummy
	if i >= 0 {
		acc = s.accounts[i]
	}
	s.mu.Unlock()
	ok := acc.matches(pw)
	if i < 0 || !ok {
		return 0, ErrBadLogin
	}
	return acc.Epoch, nil
}

// ChangePassword replaces the password after checking the current one; every session of the account ends.
func (s *Store) ChangePassword(name, current, next string) error {
	if _, err := s.Verify(name, current); err != nil {
		return err
	}
	return s.Set(name, next)
}

// ---- sessions: "v1.<payload>.<mac>", payload = {"u":name,"e":epoch,"x":expiry unix} ----

type claims struct {
	User   string `json:"u"`
	Epoch  int    `json:"e"`
	Expiry int64  `json:"x"`
	// ID names one session so it can be ended alone (log out) without touching the account's other devices.
	ID string `json:"i,omitempty"`
}

func (s *Store) mac(payload string) string {
	m := hmac.New(sha256.New, s.secret)
	m.Write([]byte(payload))
	return base64.RawURLEncoding.EncodeToString(m.Sum(nil))
}

// Issue creates a session token for an account that just logged in.
func (s *Store) Issue(name string, epoch int) (token string, expires time.Time) {
	expires = s.now().Add(SessionTTL)
	id := make([]byte, 12)
	_, _ = rand.Read(id)
	raw, _ := json.Marshal(claims{User: name, Epoch: epoch, Expiry: expires.Unix(), ID: encode(id)})
	payload := base64.RawURLEncoding.EncodeToString(raw)
	return "v1." + payload + "." + s.mac(payload), expires
}

// Check validates a token: signature, expiry, that it was not logged out, that the password has not changed
// since it was issued and that the account is still active.
func (s *Store) Check(token string) (user string, ok bool) {
	u, _, ok := s.CheckSession(token)
	return u, ok
}

// CheckSession is Check plus the id of the session.
func (s *Store) CheckSession(token string) (user, id string, ok bool) {
	parts := strings.Split(token, ".")
	if len(parts) != 3 || parts[0] != "v1" {
		return "", "", false
	}
	if !hmac.Equal([]byte(parts[2]), []byte(s.mac(parts[1]))) {
		return "", "", false
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return "", "", false
	}
	var c claims
	if json.Unmarshal(raw, &c) != nil || s.now().Unix() >= c.Expiry {
		return "", "", false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.refresh()
	if c.ID != "" && s.revoked[c.ID] > 0 {
		return "", "", false
	}
	i := s.find(c.User)
	if i < 0 || s.accounts[i].Epoch != c.Epoch || s.accounts[i].Disabled {
		return "", "", false
	}
	return c.User, c.ID, true
}

// Revoke ends one session (logout). Unknown or invalid tokens are ignored. The list is kept until the token
// would have expired anyway and survives restarts.
func (s *Store) Revoke(token string) {
	parts := strings.Split(token, ".")
	if len(parts) != 3 || parts[0] != "v1" || !hmac.Equal([]byte(parts[2]), []byte(s.mac(parts[1]))) {
		return
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return
	}
	var c claims
	if json.Unmarshal(raw, &c) != nil || c.ID == "" {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.refresh()
	if s.revoked == nil {
		s.revoked = map[string]int64{}
	}
	now := s.now().Unix()
	for id, exp := range s.revoked {
		if exp <= now {
			delete(s.revoked, id)
		}
	}
	s.revoked[c.ID] = c.Expiry
	if _, err := s.db.Exec(`DELETE FROM revoked WHERE expires <= ?`, now); err == nil {
		_, _ = s.db.Exec(`INSERT OR REPLACE INTO revoked (id, expires) VALUES (?, ?)`, c.ID, c.Expiry)
	}
}

// ---- rate limiter ----

// Limiter slows down password guessing per key (for example the client address): the first failures are
// free, then the wait doubles up to a maximum.
type Limiter struct {
	mu       sync.Mutex
	now      func() time.Time
	free     int
	base     time.Duration
	max      time.Duration
	attempts map[string]*attempt
}

type attempt struct {
	failures int
	until    time.Time
	guesses  []string // fingerprints of the last wrong credentials, so a repeat is not charged again
}

// guessMemory is how many wrong credentials per key are remembered.
const guessMemory = 8

// NewLimiter allows `free` failures, then waits base, 2*base, 4*base… up to max.
func NewLimiter(free int, base, max time.Duration) *Limiter {
	return &Limiter{now: time.Now, free: free, base: base, max: max, attempts: map[string]*attempt{}}
}

// Wait returns how long the key must wait before trying again; zero means go ahead.
func (l *Limiter) Wait(key string) time.Duration {
	l.mu.Lock()
	defer l.mu.Unlock()
	if a := l.attempts[key]; a != nil {
		if d := a.until.Sub(l.now()); d > 0 {
			return d
		}
	}
	return 0
}

// Fail records a wrong password.
func (l *Limiter) Fail(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.attempts) > 10_000 { // bounded memory under a scan from many addresses
		l.attempts = map[string]*attempt{}
	}
	a := l.attempts[key]
	if a == nil {
		a = &attempt{}
		l.attempts[key] = a
	}
	a.failures++
	if over := a.failures - l.free; over > 0 {
		wait := l.base << min(over-1, 20)
		if wait > l.max || wait <= 0 {
			wait = l.max
		}
		a.until = l.now().Add(wait)
	}
}

// FailGuess records wrong credentials, charging them only the first time: a client that keeps sending the same
// stale password (another tab or device after a password change, retrying on every refresh) learns nothing new
// with each repeat and must not lock everyone behind the same address out. A new guess is charged as Fail does.
func (l *Limiter) FailGuess(key, user, password string) {
	sum := sha256.Sum256([]byte(user + "\x00" + password))
	fp := encode(sum[:12])
	l.mu.Lock()
	if a := l.attempts[key]; a != nil {
		for _, g := range a.guesses {
			if g == fp {
				l.mu.Unlock()
				return
			}
		}
	}
	l.mu.Unlock()
	l.Fail(key)
	l.mu.Lock()
	defer l.mu.Unlock()
	if a := l.attempts[key]; a != nil {
		if len(a.guesses) >= guessMemory {
			a.guesses = a.guesses[1:]
		}
		a.guesses = append(a.guesses, fp)
	}
}

// Succeed forgets the key's failures.
func (l *Limiter) Succeed(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.attempts, key)
}

func encode(b []byte) string          { return base64.RawURLEncoding.EncodeToString(b) }
func decode(s string) ([]byte, error) { return base64.RawURLEncoding.DecodeString(s) }
