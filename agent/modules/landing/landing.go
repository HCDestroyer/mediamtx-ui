// Package landing is the public website of the Nodo service (contract in .claude/plan/landing.md): the landing page
// at the root of the «Servicio» edition, the plans it sells, the requests and orders it receives with their payment
// receipts, and the panel's API to edit all of it. The page itself (apps/landing) is built into dist/ and embedded.
package landing

import (
	"crypto/rand"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"time"

	"nodo/agent/internal/module"
)

func init() { module.Register(&Module{}) }

const (
	stateFile   = "landing.json"
	mediaDir    = "landing-media"
	receiptDir  = "landing-receipts"
	maxLeads    = 5000
	maxOrders   = 5000
	receiptMax  = 5 << 20
	mediaMax    = 2 << 20
	mediaFiles  = 300
	publicBody  = 16 << 10
	contentBody = 512 << 10
)

var (
	// ErrInvalid is a request the caller can fix.
	ErrInvalid = errors.New("invalid")
	// ErrNotFound is an id that does not exist.
	ErrNotFound = errors.New("not found")
)

//go:embed defaults.json
var defaultsJSON []byte

type state struct {
	Content  Content  `json:"content"`
	Plans    []Plan   `json:"plans"`
	Settings Settings `json:"settings"`
	// Downloads is nil in the state of a version that did not have them yet.
	Downloads []Download    `json:"downloads"`
	Leads     []Lead        `json:"leads"`
	Orders    []storedOrder `json:"orders"`
}

type defaults struct {
	Content   Content         `json:"content"`
	Plans     []Plan          `json:"plans"`
	Payments  PaymentSettings `json:"payments"`
	Downloads []Download      `json:"downloads"`
}

// Module is the public website of the Nodo service.
type Module struct {
	log *slog.Logger
	dir string

	mu   sync.Mutex
	st   state
	rate map[string]*window
	now  func() time.Time

	// index is the landing's index.html with the SEO of the content, rendered again when it changes.
	index indexCache
}

func (m *Module) Name() string { return "landing" }

func (m *Module) Setup(h *module.Host) error {
	m.log, m.dir = h.Log.With("module", "landing"), h.DataDir
	m.rate = map[string]*window{}
	if m.now == nil {
		m.now = time.Now
	}
	for _, d := range []string{mediaDir, receiptDir, downloadDir} {
		if err := os.MkdirAll(filepath.Join(m.dir, d), 0o755); err != nil {
			return err
		}
	}
	data, err := os.ReadFile(filepath.Join(m.dir, stateFile))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if len(data) > 0 {
		if err := json.Unmarshal(data, &m.st); err != nil {
			return fmt.Errorf("%s: %w", stateFile, err)
		}
	} else {
		d := factory()
		m.st = state{Content: d.Content, Plans: d.Plans, Downloads: d.Downloads, Settings: Settings{Enabled: true, Payments: d.Payments}}
		if err := m.save(); err != nil {
			return err
		}
	}
	if m.st.Downloads == nil {
		d := factory()
		m.st.Downloads, m.st.Content.Downloads = d.Downloads, d.Content.Downloads
	}
	m.st.Downloads = normalizeDownloads(m.st.Downloads)
	m.st.Content = normalizeContent(m.st.Content)
	if m.st.Plans == nil {
		m.st.Plans = []Plan{}
	}
	m.log.Info("website ready", "enabled", m.st.Settings.Enabled, "plans", len(m.st.Plans), "leads", len(m.st.Leads),
		"orders", len(m.st.Orders))
	return nil
}

// factory is the content, plans and payments the service ships with.
func factory() defaults {
	var d defaults
	if err := json.Unmarshal(defaultsJSON, &d); err != nil {
		panic("landing: defaults.json: " + err.Error()) // embedded at build time
	}
	d.Content = normalizeContent(d.Content)
	d.Downloads = normalizeDownloads(d.Downloads)
	for i := range d.Plans {
		if d.Plans[i].Features == nil {
			d.Plans[i].Features = []string{}
		}
	}
	return d
}

// normalizeContent turns missing lists into empty ones, so the JSON carries [] and {} and never null.
func normalizeContent(c Content) Content {
	if c.Sectors == nil {
		c.Sectors = []string{}
	}
	for _, s := range []*CardSection{&c.Solutions, &c.Apps, &c.Steps, &c.Features} {
		if s.Items == nil {
			s.Items = []Card{}
		}
	}
	for _, s := range []*PointSection{&c.Radio, &c.Panel} {
		if s.Points == nil {
			s.Points = []string{}
		}
	}
	if c.Faq.Items == nil {
		c.Faq.Items = []Faq{}
	}
	if c.Footer.Links == nil {
		c.Footer.Links = []FooterLink{}
	}
	if c.Sections == nil {
		c.Sections = map[string]bool{}
	}
	return c
}

// save writes the state; the caller holds mu.
func (m *Module) save() error {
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

func hashToken(t string) string {
	s := sha256.Sum256([]byte(t))
	return hex.EncodeToString(s[:])
}

func randomHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// newRef is what the customer writes in a transfer: N- and five characters nobody misreads. The caller holds mu.
func (m *Module) newRef() string {
	for {
		if ref := randomRef(); !m.refUsed(ref) {
			return ref
		}
	}
}

func randomRef() string {
	const abc = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"
	b := make([]byte, 5)
	_, _ = rand.Read(b)
	ref := []byte("N-")
	for _, c := range b {
		ref = append(ref, abc[int(c)%len(abc)])
	}
	return string(ref)
}

func (m *Module) refUsed(ref string) bool {
	for _, o := range m.st.Orders {
		if o.Ref == ref {
			return true
		}
	}
	return false
}

func (m *Module) plan(id string) (Plan, bool) {
	for _, p := range m.st.Plans {
		if p.ID == id {
			return p, true
		}
	}
	return Plan{}, false
}

func (m *Module) orderIndex(id string) int {
	for i, o := range m.st.Orders {
		if o.ID == id {
			return i
		}
	}
	return -1
}

func (m *Module) leadIndex(id string) int {
	for i, l := range m.st.Leads {
		if l.ID == id {
			return i
		}
	}
	return -1
}

// orderTotal is the total of an order, the same rule as orderTotal in src/core/landing/types.ts: a year of a
// monthly plan gets the discount (0 to 90 %); the setup is added.
func orderTotal(p Plan, yearly bool, yearlyDiscount float64) float64 {
	base := p.Price
	if p.Period == "month" && yearly {
		base = p.Price * 12 * (1 - min(max(yearlyDiscount, 0), 90)/100)
	}
	return roundCents(base + p.Setup)
}

// pruneLeads keeps at most maxLeads, dropping the oldest closed ones first. The caller holds mu.
func (m *Module) pruneLeads() {
	for len(m.st.Leads) > maxLeads {
		drop := 0
		for i, l := range m.st.Leads {
			if l.Status == "closed" {
				drop = i
				break
			}
		}
		m.st.Leads = append(m.st.Leads[:drop], m.st.Leads[drop+1:]...)
	}
}

// pruneOrders keeps at most maxOrders, dropping the oldest finished ones first (and their receipts). The caller
// holds mu.
func (m *Module) pruneOrders() {
	for len(m.st.Orders) > maxOrders {
		drop := 0
		for i, o := range m.st.Orders {
			if o.Status == "paid" || o.Status == "rejected" || o.Status == "cancelled" {
				drop = i
				break
			}
		}
		_ = os.Remove(filepath.Join(m.dir, receiptDir, m.st.Orders[drop].ID))
		m.st.Orders = append(m.st.Orders[:drop], m.st.Orders[drop+1:]...)
	}
}
