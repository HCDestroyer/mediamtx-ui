// Package configbundle exports the whole configuration of a node as one JSON document and imports it into another
// (or the same) node: services, HTTP Play, accounts and the sections of the node's modules (satellite receivers, card
// servers...). It is how a node is
// backed up, moved or replicated. A document made with secrets carries the passwords it needs (the accounts' password
// hashes, softcam passwords, passphrases and tokens inside addresses, Play tokens) and must be stored like a key; one
// made without them has every secret removed. The signing secret and the API token never leave the node.
package configbundle

import (
	"encoding/json"
	"fmt"
	"reflect"
	"sort"
	"strings"
	"time"

	"nodo/agent/internal/auth"
	"nodo/agent/internal/media"
	"nodo/agent/internal/play"
	"nodo/agent/internal/service"
)

const (
	Format  = "nodo-config"
	Version = 1

	// placeholder is what Redact leaves where a secret was.
	placeholder = "***"
)

// Document is the file. A section that is nil is absent: an import leaves that part of the node alone.
type Document struct {
	Format       string `json:"format"`
	Version      int    `json:"version"`
	ExportedAt   string `json:"exportedAt"`
	AgentVersion string `json:"agentVersion,omitempty"`
	// ContainsSecrets is true when the file carries passwords: guard it.
	ContainsSecrets bool `json:"containsSecrets"`

	Services *[]service.Service    `json:"services,omitempty"`
	Play     *play.Config          `json:"play,omitempty"`
	Accounts *[]auth.AccountExport `json:"accounts,omitempty"`

	// Sections are the modules' parts of the file ("dvb", "softcam"...), kept as they are. They sit at the top level
	// of the JSON next to the core sections.
	Sections map[string]json.RawMessage `json:"-"`
}

// HasAccounts reports whether importing the file can add or change accounts of the panel.
func (d Document) HasAccounts() bool { return d.Accounts != nil && len(*d.Accounts) > 0 }

// Step is one change an import makes once every section is valid.
type Step = func() error

// Extension is a module's part of the configuration file.
type Extension interface {
	// Key is the section's name at the top level of the file ("dvb").
	Key() string
	// Export is the section's value; with secrets false it carries no password or key.
	Export(secrets bool) any
	// Plan checks the file's section and queues its changes: early ones run before the core sections (in the order
	// of the keys), late ones after everything else. Problems go to s; any error in any section changes nothing.
	Plan(raw json.RawMessage, opt Options, s *Section, early, late *[]Step)
	// PrepareServices lets the services of the same file refer to what Plan creates (dvb:// receivers).
	PrepareServices(raw json.RawMessage, opt Options, cfg *media.Config)
}

// Personal is an Extension with things that belong to one person of the panel: the file of another carries them without
// their secrets. actor is as in Options.
type Personal interface {
	ExportFor(actor string, secrets bool) any
}

// Node is what an export reads and an import changes. Any part may be nil: that section is then not exported and a
// file's section for it is reported as ignored.
type Node struct {
	Services *service.Manager
	Play     *play.Store
	Accounts *auth.Store
	Version  string
	// Extensions are the sections of the node's modules.
	Extensions []Extension
	// Actor is the account that asks for an export; empty for the server's own token.
	Actor string
}

// Export builds the document. With secrets false every secret is removed or replaced by "***".
func (n Node) Export(secrets bool) Document {
	doc := Document{Format: Format, Version: Version, ExportedAt: time.Now().UTC().Format(time.RFC3339), AgentVersion: n.Version, ContainsSecrets: secrets}
	if n.Services != nil {
		list := []service.Service{}
		for _, v := range n.Services.List() {
			svc := v.Service
			if !secrets {
				svc.Inputs = append([]service.Input{}, svc.Inputs...)
				for i := range svc.Inputs {
					svc.Inputs[i].URL = media.Redact(svc.Inputs[i].URL)
				}
				svc.Outputs = append([]service.Output{}, svc.Outputs...)
				for i := range svc.Outputs {
					svc.Outputs[i].URL = media.Redact(svc.Outputs[i].URL)
				}
			}
			list = append(list, svc)
		}
		sort.Slice(list, func(i, j int) bool { return list[i].ID < list[j].ID })
		doc.Services = &list
	}
	if n.Play != nil {
		c := n.Play.Get()
		if !secrets {
			for i := range c.Users {
				c.Users[i].Token = ""
			}
		}
		doc.Play = &c
	}
	for _, e := range n.Extensions {
		var section any
		if p, ok := e.(Personal); ok {
			section = p.ExportFor(n.Actor, secrets)
		} else {
			section = e.Export(secrets)
		}
		raw, err := json.Marshal(section)
		if err != nil {
			continue // a section that cannot be written is left out rather than breaking the whole file
		}
		if doc.Sections == nil {
			doc.Sections = map[string]json.RawMessage{}
		}
		doc.Sections[e.Key()] = raw
	}
	if n.Accounts != nil {
		list := n.Accounts.ExportAccounts(secrets)
		doc.Accounts = &list
	}
	return doc
}

// Options of an import.
type Options struct {
	// Replace makes the node equal to the file for the sections it has; otherwise the file is added to what exists.
	Replace bool
	DryRun  bool
	// Actor is the account making the request; it is never changed or removed.
	Actor string
}

// Section is what an import does (or would do) to one part of the node.
type Section struct {
	Created  int      `json:"created"`
	Updated  int      `json:"updated"`
	Skipped  int      `json:"skipped"`
	Removed  int      `json:"removed"`
	Warnings []string `json:"warnings"`
	Errors   []string `json:"errors"`
}

// Report is the result of an import. Nothing is written unless Applied.
type Report struct {
	DryRun   bool                `json:"dryRun"`
	Mode     string              `json:"mode"`
	Applied  bool                `json:"applied"`
	Sections map[string]*Section `json:"sections"`
	Errors   []string            `json:"errors"`
}

func newSection() *Section { return &Section{Warnings: []string{}, Errors: []string{}} }

// Fail records an error: the import then changes nothing.
func (s *Section) Fail(err error) { s.Errors = append(s.Errors, err.Error()) }

func (s *Section) fail(err error) { s.Fail(err) }

// Check refuses a document that is not one of ours or comes from a newer format.
func (d Document) Check() error {
	if d.Format != Format {
		return fmt.Errorf("this is not a Nodo configuration file")
	}
	if d.Version != Version {
		return fmt.Errorf("configuration file version %d is not supported (this agent reads version %d)", d.Version, Version)
	}
	return nil
}

type step = Step

// Import validates the whole document and, when nothing is wrong and it is not a dry run, applies it. A document
// with any error in any section changes nothing.
func (n Node) Import(doc Document, opt Options) Report {
	mode := "merge"
	if opt.Replace {
		mode = "replace"
	}
	rep := Report{DryRun: opt.DryRun, Mode: mode, Sections: map[string]*Section{}, Errors: []string{}}
	if err := doc.Check(); err != nil {
		rep.Errors = append(rep.Errors, err.Error())
		return rep
	}
	var early, late []step // the modules' sections first and their removals last; the core sections in between

	byKey := map[string]Extension{}
	for _, e := range n.Extensions {
		byKey[e.Key()] = e
	}
	keys := make([]string, 0, len(doc.Sections))
	for k := range doc.Sections {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var prepare []func(*media.Config)
	for _, k := range keys {
		raw := doc.Sections[k]
		s := newSection()
		rep.Sections[k] = s
		e, ok := byKey[k]
		if !ok {
			s.Warnings = append(s.Warnings, missing(k))
			continue
		}
		e.Plan(raw, opt, s, &early, &late)
		prepare = append(prepare, func(cfg *media.Config) { e.PrepareServices(raw, opt, cfg) })
	}
	if doc.Play != nil {
		s := newSection()
		rep.Sections["play"] = s
		if n.Play == nil {
			s.Warnings = append(s.Warnings, "this node has no HTTP Play: the section was ignored")
		} else {
			n.planPlay(*doc.Play, opt, s, &early)
		}
	}
	if doc.Accounts != nil {
		s := newSection()
		rep.Sections["accounts"] = s
		if n.Accounts == nil {
			s.Warnings = append(s.Warnings, "this node has no accounts: the section was ignored")
		} else {
			n.planAccounts(*doc.Accounts, opt, s, &early)
		}
	}
	if doc.Services != nil {
		s := newSection()
		rep.Sections["services"] = s
		if n.Services == nil {
			s.Warnings = append(s.Warnings, "this node has no services: the section was ignored")
		} else {
			n.planServices(*doc.Services, opt, s, prepare, &early)
		}
	}

	for _, s := range rep.Sections {
		if len(s.Errors) > 0 {
			return rep
		}
	}
	if opt.DryRun {
		return rep
	}
	for _, st := range append(early, late...) {
		if err := st(); err != nil {
			rep.Errors = append(rep.Errors, err.Error())
			return rep
		}
	}
	rep.Applied = true
	return rep
}

// ---- services ----

// resolveSecrets turns the "***" of a file made without secrets into the value the node already has, or strips it.
// It reports whether any placeholder could not be resolved.
func resolveSecrets(svc *service.Service, current *service.Service) bool {
	unresolved := false
	fix := func(url string, old *string) string {
		if !strings.Contains(url, placeholder) {
			return url
		}
		if old != nil && media.Redact(*old) == url {
			return *old
		}
		unresolved = true
		return strings.ReplaceAll(strings.ReplaceAll(url, placeholder+"@", ""), placeholder, "")
	}
	for i := range svc.Inputs {
		var old *string
		if current != nil && i < len(current.Inputs) {
			old = &current.Inputs[i].URL
		}
		svc.Inputs[i].URL = fix(svc.Inputs[i].URL, old)
	}
	for i := range svc.Outputs {
		var old *string
		if current != nil && i < len(current.Outputs) {
			old = &current.Outputs[i].URL
		}
		svc.Outputs[i].URL = fix(svc.Outputs[i].URL, old)
	}
	return unresolved
}

func (n Node) planServices(list []service.Service, opt Options, s *Section, prepare []func(*media.Config), steps *[]step) {
	cfg := n.Services.MediaConfig()
	for _, p := range prepare {
		p(&cfg)
	}
	ready := make([]service.Service, 0, len(list))
	skipped := 0
	for _, in := range list {
		svc := in
		svc.Inputs = append([]service.Input{}, in.Inputs...)
		svc.Outputs = append([]service.Output{}, in.Outputs...)
		var cur *service.Service
		if v, err := n.Services.Get(svc.ID); err == nil {
			c := v.Service
			cur = &c
		}
		if resolveSecrets(&svc, cur) {
			// The address lost its credentials: keep the service but do not let it run half configured.
			svc.Normalize()
			if err := svc.Validate(cfg); err != nil {
				s.Warnings = append(s.Warnings, fmt.Sprintf("service %q was skipped: its addresses need credentials the file does not have (%v)", svc.ID, err))
				skipped++
				continue
			}
			if svc.Enabled {
				svc.Enabled = false
				s.Warnings = append(s.Warnings, fmt.Sprintf("service %q was imported disabled: its addresses need credentials the file does not have", svc.ID))
			} else {
				s.Warnings = append(s.Warnings, fmt.Sprintf("service %q needs the credentials of its addresses completed", svc.ID))
			}
		}
		ready = append(ready, svc)
	}
	plan, err := n.Services.PlanImport(ready, opt.Replace, cfg)
	if err != nil {
		s.fail(err)
		return
	}
	s.Created, s.Updated, s.Skipped, s.Removed = len(plan.Created), len(plan.Updated), len(plan.Unchanged)+skipped, len(plan.Removed)
	*steps = append(*steps, func() error {
		applied, err := n.Services.ApplyImport(ready, opt.Replace, cfg)
		s.Warnings = append(s.Warnings, applied.Warnings...)
		if err != nil {
			return fmt.Errorf("services: %w", err)
		}
		return nil
	})
}

// ---- play ----

func (n Node) planPlay(in play.Config, opt Options, s *Section, steps *[]step) {
	cur := n.Play.Get()
	want := in
	tokens := map[string]string{}
	for _, u := range cur.Users {
		tokens[u.Name] = u.Token
	}
	want.Users = append([]play.User{}, in.Users...)
	for i, u := range want.Users {
		if u.Token == "" {
			if t, ok := tokens[u.Name]; ok {
				want.Users[i].Token = t
			}
		}
	}
	if !opt.Replace {
		have := map[string]bool{}
		for _, u := range want.Users {
			have[u.Name] = true
		}
		for _, u := range cur.Users {
			if !have[u.Name] {
				want.Users = append(want.Users, u)
			}
		}
		pools := map[string]bool{}
		want.Pools = append([]play.Pool{}, in.Pools...)
		for _, p := range want.Pools {
			pools[p.Name] = true
		}
		for _, p := range cur.Pools {
			if !pools[p.Name] {
				want.Pools = append(want.Pools, p)
			}
		}
	}
	generated := map[string]bool{}
	for _, u := range want.Users {
		if u.Token == "" {
			generated[u.Name] = true
		}
	}
	norm, err := play.Normalize(want)
	if err != nil {
		s.fail(err)
		return
	}
	if _, err := play.Compile(norm); err != nil {
		s.fail(err)
		return
	}
	for _, u := range norm.Users {
		if generated[u.Name] {
			s.Warnings = append(s.Warnings, fmt.Sprintf("play user %q has no token in the file: a new one was generated", u.Name))
		}
	}
	if reflect.DeepEqual(cur, norm) {
		s.Skipped = 1
		return
	}
	s.Updated = 1
	*steps = append(*steps, func() error {
		if _, err := n.Play.Set(norm); err != nil {
			return fmt.Errorf("play: %w", err)
		}
		return nil
	})
}

// ---- accounts ----

func (n Node) planAccounts(list []auth.AccountExport, opt Options, s *Section, steps *[]step) {
	plan, err := n.Accounts.ImportAccounts(list, opt.Replace, opt.Actor, true)
	if err != nil {
		s.fail(err)
		return
	}
	s.Created, s.Updated, s.Skipped, s.Removed = len(plan.Created), len(plan.Updated), len(plan.Skipped), len(plan.Removed)
	s.Warnings = append(s.Warnings, plan.Warnings...)
	*steps = append(*steps, func() error {
		if _, err := n.Accounts.ImportAccounts(list, opt.Replace, opt.Actor, false); err != nil {
			return fmt.Errorf("accounts: %w", err)
		}
		return nil
	})
}
