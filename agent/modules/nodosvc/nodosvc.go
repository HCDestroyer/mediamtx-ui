// Package nodosvc is the Nodo service: the catalog of other servers that Nodo TV's «Otro servidor» may open, the
// licenses of the Nodo that use it, and the signed answers those Nodo trust (contract in
// .claude/plan/servicio-nodo.md). It is the only module of the «Servicio» edition (cmd/nodo-service): the same
// agent, panel, users and history, without IPTV, signals or MediaMTX.
//
// The service holds the only copy of its Ed25519 private key (<data>/service-key, made on first start). Every Nodo
// build carries the public one (NODO_SERVICE_KEY) and refuses answers it did not sign.
package nodosvc

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"nodo/agent/internal/module"
)

func init() { module.Register(&Module{}) }

const (
	stateFile = "service.json"
	keyFile   = "service-key"
	logoDir   = "service-logos"
	logoMax   = 128 << 10
	skew      = 10 * time.Minute
	// usageDays is how long the daily use is kept.
	usageDays = 400
	// maxSeen is the most Nodo of a license without a cap of its own: far more than any client has, and an end to what
	// one that makes up Nodo can leave here.
	maxSeen = 1000
	// maxUsage is the most rows of use kept per license (20 Nodo with 6 servers fill it in 400 days); the oldest days go
	// first.
	maxUsage = 50000
	// maxDayBytes and maxDaySessions are the most one Nodo may add to a server's day: 1 PiB is 100 Gbit/s all day long.
	maxDayBytes    = 1 << 50
	maxDaySessions = 100_000_000
)

var (
	idRe    = regexp.MustCompile(`^[A-Za-z0-9_-]{1,40}$`)
	nodoRe  = regexp.MustCompile(`^[0-9a-f]{16,64}$`)
	nonceRe = regexp.MustCompile(`^[0-9a-f]{16,64}$`)
	// ErrInvalid is a request the operator can fix.
	ErrInvalid = errors.New("invalid")
	// ErrNotFound is an id that does not exist.
	ErrNotFound = errors.New("not found")
)

// Entry is a server of the catalog.
type Entry struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Server string `json:"server"` // http(s)://host[:port], never shown to the TVs
	// Logo is the MIME type of the uploaded logo (service-logos/<id>); empty when there is none.
	Logo    string `json:"logo,omitempty"`
	Blocked bool   `json:"blocked,omitempty"` // vetoed: no license gets it, and the daily check turns it off
	// Apps offers it to the packaged LG and Samsung apps, which open it without a Nodo.
	Apps    bool  `json:"apps,omitempty"`
	Created int64 `json:"created"`
}

// License is what a client's Nodo send as Bearer. Only its SHA-256 is kept: the key is shown once, when made.
type License struct {
	ID     string `json:"id"`
	Client string `json:"client"`
	Hash   string `json:"hash"`
	// Hint is the key's last 4 characters, to tell licenses apart in the panel.
	Hint string `json:"hint"`
	// Servers are the catalog ids it may see; empty is the whole catalog.
	Servers []string `json:"servers,omitempty"`
	// MaxServers caps the servers one Nodo may have authorized at once; 0 is no cap.
	MaxServers int `json:"maxServers,omitempty"`
	// MaxNodos caps the distinct Nodo that may use it; 0 is no cap.
	MaxNodos  int    `json:"maxNodos,omitempty"`
	Until     int64  `json:"until,omitempty"` // 0 never expires
	Suspended bool   `json:"suspended,omitempty"`
	Note      string `json:"note,omitempty"`
	Created   int64  `json:"created"`
	// Radio is the Nodo Radio plan; nil when the license does not include the radio.
	Radio *RadioPlan `json:"radio,omitempty"`
	// Bonding lets a Nodo receive streams by several network links at once; nil when the license does not include it.
	Bonding *BondingPlan `json:"bonding,omitempty"`
}

// BondingPlan is how many streams a Nodo may receive by several links at the same time; 0 is no limit.
type BondingPlan struct {
	Streams int `json:"streams"`
}

// RadioPlan is what a license allows a Nodo Radio; 0 is no limit.
type RadioPlan struct {
	Stations  int `json:"stations"`
	Listeners int `json:"listeners"`
	Outputs   int `json:"outputs"`
}

func (l License) active(now time.Time) bool {
	return !l.Suspended && (l.Until == 0 || l.Until > now.Unix())
}

// Seen is a Nodo that used a license.
type Seen struct {
	License string           `json:"license"`
	Nodo    string           `json:"nodo"`
	Version string           `json:"version,omitempty"`
	First   int64            `json:"first"`
	Last    int64            `json:"last"`
	Servers map[string]int64 `json:"servers,omitempty"` // authorized server id → until
	// Radio is what a Nodo Radio reported in its last check.
	Radio *RadioSeen `json:"radio,omitempty"`
	// Bonding is what a Nodo that receives by several links reported in its last check.
	Bonding *BondingSeen `json:"bonding,omitempty"`
}

// BondingSeen is how many streams came in by several links at the last check, and how long the plan holds (0 when refused).
type BondingSeen struct {
	Streams int   `json:"streams"`
	Until   int64 `json:"until,omitempty"`
}

// RadioSeen is a Nodo Radio's use: its stations and the listeners' peak since the check before.
type RadioSeen struct {
	Stations  int   `json:"stations"`
	Listeners int64 `json:"listeners"`
	Until     int64 `json:"until,omitempty"` // how long its plan holds; 0 when refused
}

// Usage is what one Nodo reported for one server on one day, in the service's time zone.
type Usage struct {
	Day      string `json:"day"` // 2026-12-18
	License  string `json:"license"`
	Nodo     string `json:"nodo"`
	Server   string `json:"server"`
	Bytes    int64  `json:"bytes"`
	Sessions int64  `json:"sessions"`
}

// Settings are the service's own settings.
type Settings struct {
	// PublicURL is the service's address as the Nodo reach it (https://<domain>), for the logo links; empty takes it
	// from each request.
	PublicURL string `json:"publicUrl,omitempty"`
	// AuthDays is how long an authorization lasts without a new check: what a Nodo keeps working while the service
	// does not answer. Default 7.
	AuthDays int `json:"authDays,omitempty"`
}

type state struct {
	Settings Settings  `json:"settings"`
	Catalog  []Entry   `json:"catalog"`
	Licenses []License `json:"licenses"`
	Seen     []Seen    `json:"seen"`
	Usage    []Usage   `json:"usage"`
}

// Module is the Nodo service.
type Module struct {
	log *slog.Logger
	dir string
	key ed25519.PrivateKey

	mu sync.Mutex
	st state
	// nonces seen lately, so a replayed request gets nothing new.
	nonces map[string]time.Time
	// rate counts requests per license and failed licenses per address, a minute at a time.
	rate  map[string]*window
	swept time.Time // when a full rate was last looked through (rate.go)
	now   func() time.Time
	// dirty is use counted but not written yet (the apps' and the Nodo's); saveTimer writes it within saveDelay.
	dirty     bool
	saveTimer *time.Timer
}

func (m *Module) Name() string { return "service" }

func (m *Module) Setup(h *module.Host) error {
	m.log, m.dir = h.Log.With("module", "service"), h.DataDir
	m.nonces = map[string]time.Time{}
	m.rate = map[string]*window{}
	if m.now == nil {
		m.now = time.Now
	}
	key, err := loadKey(filepath.Join(m.dir, keyFile))
	if err != nil {
		return err
	}
	m.key = key
	data, err := os.ReadFile(filepath.Join(m.dir, stateFile))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if len(data) > 0 {
		if err := json.Unmarshal(data, &m.st); err != nil {
			return fmt.Errorf("%s: %w", stateFile, err)
		}
	}
	m.log.Info("Nodo service ready", "publicKey", m.PublicKey(), "servers", len(m.st.Catalog), "licenses", len(m.st.Licenses))
	return nil
}

// loadKey reads the service's private key, making it the first time.
func loadKey(path string) (ed25519.PrivateKey, error) {
	if b, err := os.ReadFile(path); err == nil {
		seed, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(b)))
		if err != nil || len(seed) != ed25519.SeedSize {
			return nil, fmt.Errorf("%s is not an Ed25519 seed in base64", path)
		}
		return ed25519.NewKeyFromSeed(seed), nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	if err := os.WriteFile(path, []byte(base64.StdEncoding.EncodeToString(priv.Seed())+"\n"), 0o600); err != nil {
		return nil, err
	}
	return priv, nil
}

// PublicKey is the key every Nodo build carries (NODO_SERVICE_KEY): 32 bytes in base64.
func (m *Module) PublicKey() string {
	return base64.StdEncoding.EncodeToString(m.key.Public().(ed25519.PublicKey))
}

// save writes the state; the caller holds mu.
func (m *Module) save() error {
	m.dirty = false
	data, err := json.MarshalIndent(m.st, "", "  ")
	if err != nil {
		return err
	}
	p := filepath.Join(m.dir, stateFile)
	if err := os.WriteFile(p+".tmp", data, 0o600); err != nil {
		return err
	}
	return os.Rename(p+".tmp", p)
}

func (m *Module) authDays() int {
	if m.st.Settings.AuthDays > 0 {
		return m.st.Settings.AuthDays
	}
	return 7
}

func hashKey(key string) string {
	s := sha256.Sum256([]byte(key))
	return hex.EncodeToString(s[:])
}

func randomID(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// newLicenseKey is a license as the operator writes it in a Nodo's panel: NODO-XXXX-XXXX-XXXX-XXXX-XXXX-XXXX.
func newLicenseKey() string {
	const abc = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"
	b := make([]byte, 24)
	_, _ = rand.Read(b)
	var sb strings.Builder
	sb.WriteString("NODO")
	for i, c := range b {
		if i%4 == 0 {
			sb.WriteByte('-')
		}
		sb.WriteByte(abc[int(c)%len(abc)])
	}
	return sb.String()
}

func (m *Module) licenseByKey(key string) (int, bool) {
	h := hashKey(strings.TrimSpace(key))
	for i, l := range m.st.Licenses {
		if l.Hash == h {
			return i, true
		}
	}
	return -1, false
}

func (m *Module) entry(id string) (Entry, bool) {
	for _, e := range m.st.Catalog {
		if e.ID == id {
			return e, true
		}
	}
	return Entry{}, false
}

// visible tells whether a license may see a catalog entry.
func visible(l License, e Entry) bool {
	return !e.Blocked && (len(l.Servers) == 0 || slices.Contains(l.Servers, e.ID))
}

func (m *Module) seen(license, nodo string) (int, bool) {
	for i, s := range m.st.Seen {
		if s.License == license && s.Nodo == nodo {
			return i, true
		}
	}
	return -1, false
}

func cleanText(s string, max int) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > max {
		s = string(r[:max])
	}
	return s
}

// cleanServer keeps an http(s) origin: scheme, host and port, lower case, without a path.
func cleanServer(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if !strings.HasPrefix(strings.ToLower(raw), "http://") && !strings.HasPrefix(strings.ToLower(raw), "https://") {
		raw = "http://" + raw
	}
	scheme, rest, _ := strings.Cut(raw, "://")
	host := rest
	if i := strings.IndexAny(rest, "/?#"); i >= 0 {
		host = rest[:i]
	}
	if host == "" || strings.ContainsAny(host, "@ \t") {
		return "", fmt.Errorf("%w: %q is not a server address", ErrInvalid, raw)
	}
	return strings.ToLower(scheme) + "://" + strings.ToLower(host), nil
}
