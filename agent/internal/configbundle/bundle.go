// Package configbundle exports the whole configuration of a node as one JSON document and imports it into another
// (or the same) node: services, HTTP Play, satellite receivers, card servers and accounts. It is how a node is
// backed up, moved or replicated. A document made with secrets carries the passwords it needs (the accounts' password
// hashes, softcam passwords, passphrases and tokens inside addresses, Play tokens) and must be stored like a key; one
// made without them has every secret removed. The signing secret and the API token never leave the node.
package configbundle

import (
	"fmt"
	"reflect"
	"sort"
	"strings"
	"time"

	"nodo/agent/internal/auth"
	"nodo/agent/internal/dvb"
	"nodo/agent/internal/media"
	"nodo/agent/internal/play"
	"nodo/agent/internal/service"
	"nodo/agent/internal/softcam"
)

const (
	Format  = "nodo-config"
	Version = 1

	// placeholder is what Redact leaves where a secret was.
	placeholder = "***"
)

// SoftcamSection holds the card servers.
type SoftcamSection struct {
	Servers []softcam.Setting `json:"servers"`
}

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
	DVB      *[]dvb.Adapter        `json:"dvb,omitempty"`
	Softcam  *SoftcamSection       `json:"softcam,omitempty"`
	Accounts *[]auth.AccountExport `json:"accounts,omitempty"`
}

// SoftcamTarget is the card servers' store plus the call that reconnects to the saved ones.
type SoftcamTarget interface {
	Settings() []softcam.Setting
	Validate([]softcam.Setting) error
	Replace([]softcam.Setting) error
	Apply()
}

// Node is what an export reads and an import changes. Any part may be nil: that section is then not exported and a
// file's section for it is reported as ignored.
type Node struct {
	Services *service.Manager
	Play     *play.Store
	DVB      *dvb.Registry
	Softcam  SoftcamTarget
	Accounts *auth.Store
	Version  string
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
	if n.DVB != nil {
		list := []dvb.Adapter{}
		for _, v := range n.DVB.List() {
			list = append(list, v.Adapter)
		}
		doc.DVB = &list
	}
	if n.Softcam != nil {
		servers := n.Softcam.Settings()
		if !secrets {
			for i := range servers {
				servers[i].Password, servers[i].Key = "", ""
			}
		}
		doc.Softcam = &SoftcamSection{Servers: servers}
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

func (s *Section) fail(err error) { s.Errors = append(s.Errors, err.Error()) }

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

type step func() error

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
	var early, late []step // dvb first and its removals last; the rest in between

	var extra map[string]bool
	if doc.DVB != nil {
		s := newSection()
		rep.Sections["dvb"] = s
		if n.DVB == nil {
			s.Warnings = append(s.Warnings, "this node has no satellite receivers: the section was ignored")
		} else {
			extra = n.planDVB(*doc.DVB, opt, s, &early, &late)
		}
	}
	if doc.Softcam != nil {
		s := newSection()
		rep.Sections["softcam"] = s
		if n.Softcam == nil {
			s.Warnings = append(s.Warnings, "this node has no card servers: the section was ignored")
		} else {
			n.planSoftcam(doc.Softcam.Servers, opt, s, &early)
		}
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
			n.planServices(*doc.Services, opt, s, extra, &early)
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

type withReceivers struct {
	media.DVBSource
	extra   map[string]bool
	replace bool
}

func (w withReceivers) Has(id string) bool {
	if w.extra[id] {
		return true
	}
	return !w.replace && w.DVBSource != nil && w.DVBSource.Has(id)
}

func (n Node) planServices(list []service.Service, opt Options, s *Section, extra map[string]bool, steps *[]step) {
	cfg := n.Services.MediaConfig()
	if extra != nil {
		cfg.DVB = withReceivers{DVBSource: cfg.DVB, extra: extra, replace: opt.Replace}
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

// ---- dvb ----

func (n Node) planDVB(list []dvb.Adapter, opt Options, s *Section, early, late *[]step) map[string]bool {
	have := map[string]dvb.Adapter{}
	for _, v := range n.DVB.List() {
		have[v.Adapter.ID] = v.Adapter
	}
	ids := map[string]bool{}
	var create, update []dvb.Adapter
	for _, a := range list {
		a.Normalize()
		if err := a.Validate(); err != nil {
			s.fail(fmt.Errorf("receiver %q: %w", a.ID, err))
			continue
		}
		if ids[a.ID] {
			s.fail(fmt.Errorf("receiver %q is repeated", a.ID))
			continue
		}
		ids[a.ID] = true
		switch cur, ok := have[a.ID]; {
		case !ok:
			create = append(create, a)
		case reflect.DeepEqual(cur, a):
			s.Skipped++
		default:
			update = append(update, a)
		}
	}
	var remove []string
	if opt.Replace {
		for id := range have {
			if !ids[id] {
				remove = append(remove, id)
			}
		}
		sort.Strings(remove)
	}
	s.Created, s.Updated, s.Removed = len(create), len(update), len(remove)
	*early = append(*early, func() error {
		for _, a := range create {
			if _, err := n.DVB.Create(a); err != nil {
				return fmt.Errorf("receiver %q: %w", a.ID, err)
			}
		}
		for _, a := range update {
			if _, err := n.DVB.Update(a); err != nil {
				return fmt.Errorf("receiver %q: %w", a.ID, err)
			}
		}
		return nil
	})
	if len(remove) > 0 {
		*late = append(*late, func() error {
			for _, id := range remove {
				if err := n.DVB.Delete(id); err != nil {
					s.Warnings = append(s.Warnings, fmt.Sprintf("receiver %q could not be removed: %v", id, err))
				}
			}
			return nil
		})
	}
	return ids
}

// ---- softcam ----

func (n Node) planSoftcam(list []softcam.Setting, opt Options, s *Section, steps *[]step) {
	cur := n.Softcam.Settings()
	byID := map[string]softcam.Setting{}
	for _, c := range cur {
		byID[c.ID] = c
	}
	var want []softcam.Setting
	seen := map[string]bool{}
	for _, v := range list {
		if _, known := byID[v.ID]; !known && v.Password == "" {
			s.Warnings = append(s.Warnings, fmt.Sprintf("card server %q was skipped: the file has no password for it (add it in the Softcam page)", v.ID))
			s.Skipped++
			continue
		}
		seen[v.ID] = true
		want = append(want, v)
	}
	if !opt.Replace {
		for _, c := range cur {
			if !seen[c.ID] {
				want = append(want, c)
			}
		}
	}
	if err := n.Softcam.Validate(want); err != nil {
		s.fail(err)
		return
	}
	for _, v := range want {
		if !seen[v.ID] {
			continue
		}
		c, known := byID[v.ID]
		switch {
		case !known:
			s.Created++
		case (v.Password == "" || v.Password == c.Password) && (v.Key == "" || v.Key == c.Key) &&
			v.Name == c.Name && v.Host == c.Host && v.Port == c.Port && v.User == c.User:
			s.Skipped++
		default:
			s.Updated++
		}
	}
	if opt.Replace {
		for _, c := range cur {
			if !seen[c.ID] {
				s.Removed++
			}
		}
	}
	if s.Created+s.Updated+s.Removed == 0 {
		return
	}
	*steps = append(*steps, func() error {
		if err := n.Softcam.Replace(want); err != nil {
			return fmt.Errorf("softcam: %w", err)
		}
		n.Softcam.Apply()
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
