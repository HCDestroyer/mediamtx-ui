package restream

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"

	"nodo/agent/internal/configbundle"
	"nodo/agent/internal/media"
)

// ---- configuration file: the "restream" section ----

// Key is the section's name in the configuration file.
func (m *Module) Key() string { return "restream" }

// Export gives the section as the server itself sees it: for the oldest administrator.
func (m *Module) Export(secrets bool) any { return m.ExportFor("", secrets) }

// ExportFor gives the destinations and the broadcasts. Without secrets the keys, and what some addresses hide, stay out;
// so do, always, those of what belongs to another person: the file of an administrator does not open their pages.
func (m *Module) ExportFor(actor string, secrets bool) any {
	actor = m.importer(actor)
	m.mu.Lock()
	defer m.mu.Unlock()
	st := state{Destinations: []Destination{}, Broadcasts: []Broadcast{}, Apps: m.st.Apps, Accounts: slices.Clone(m.st.Accounts)}
	if !secrets {
		for _, a := range []*App{&st.Apps.YouTube, &st.Apps.Facebook} {
			if a.Secret != "" {
				a.Secret = hidden
			}
		}
	}
	for i, a := range st.Accounts {
		if !secrets || a.Owner != actor {
			st.Accounts[i].Token = hidden
		}
	}
	for _, d := range m.st.Destinations {
		if !secrets || d.Owner != actor {
			d.URL = d.publicURL()
			if d.Key != "" {
				d.Key = hidden
			}
		}
		st.Destinations = append(st.Destinations, d)
	}
	for _, b := range m.st.Broadcasts {
		b.Live, b.SkipUntil = false, nil // a copy never goes on the air by itself: two servers would fight for the keys
		st.Broadcasts = append(st.Broadcasts, b)
	}
	return st
}

// importer is the person who asks for a file or brings one; the server's own token acts for the oldest administrator.
func (m *Module) importer(actor string) string {
	m.adopt()
	if actor == "" && m.people != nil {
		return m.people.Chief()
	}
	return actor
}

// Plan adds the file's destinations and broadcasts, or makes the node equal to them when it replaces.
func (m *Module) Plan(raw json.RawMessage, opt configbundle.Options, s *configbundle.Section, _, late *[]configbundle.Step) {
	var in state
	if err := json.Unmarshal(raw, &in); err != nil {
		s.Fail(fmt.Errorf("the restream section is not valid: %w", err))
		return
	}
	g := merging{in: in, actor: m.importer(opt.Actor), replace: opt.Replace, has: func(string) bool { return true }}
	m.mu.Lock()
	cur := m.st.clone()
	m.mu.Unlock()
	if g.into(cur, s); len(s.Errors) > 0 {
		return
	}
	*late = append(*late, func() error {
		if m.people != nil {
			g.has = m.people.Has // the file's own accounts of the panel are in by now
		}
		return m.change(func(st *state) error {
			var again configbundle.Section
			next := g.into(*st, &again)
			if len(again.Errors) > 0 {
				return errors.New(strings.Join(again.Errors, "; "))
			}
			*st = next
			return nil
		})
	})
}

// merging puts a file into the state of the node, for the person who brings it. What is of another person stays as it
// is, and nothing changes hands: a file cannot give anybody the page of someone else.
type merging struct {
	in      state
	actor   string
	replace bool
	has     func(name string) bool
}

// owner is whose something that is not on the node will be.
func (g merging) owner(name string) string {
	if name == "" || !g.has(name) {
		return g.actor
	}
	return name
}

func (g merging) into(cur state, s *configbundle.Section) state {
	next := cur
	next.Destinations, next.Broadcasts, next.Accounts = []Destination{}, []Broadcast{}, slices.Clone(cur.Accounts)
	if err := g.accounts(&next); err != nil {
		s.Fail(err)
		return cur
	}
	count := func(had, same bool) {
		switch {
		case !had:
			s.Created++
		case same:
			s.Skipped++
		default:
			s.Updated++
		}
	}
	inFile := map[string]bool{}
	for _, d := range g.in.Destinations {
		if !idRe.MatchString(d.ID) || inFile[d.ID] {
			s.Fail(fmt.Errorf("destination %q: its id is not valid or is repeated", d.Name))
			continue
		}
		inFile[d.ID] = true
		i, err := cur.destination(d.ID)
		if err == nil { // a file without secrets keeps those of the node
			old := cur.Destinations[i]
			if old.Owner != g.actor {
				count(true, true)
				next.Destinations = append(next.Destinations, old)
				continue
			}
			d.Owner = old.Owner
			if d.Key == hidden {
				d.Key = old.Key
			}
			if d.URL == old.publicURL() {
				d.URL = old.URL
			}
		} else {
			d.Owner = g.owner(d.Owner)
			if d.Key == hidden {
				d.Key = ""
				s.Warnings = append(s.Warnings, fmt.Sprintf("destination %q comes without its key: write it before sending", d.Name))
			}
		}
		d.Shared = cleanPeople(d.Shared, d.Owner)
		if cerr := d.clean(); cerr != nil {
			s.Fail(fmt.Errorf("destination %q: %w", d.Name, cerr))
			continue
		}
		if d.Account != "" {
			if cerr := next.linked(&d); cerr != nil {
				s.Fail(fmt.Errorf("destination %q: %w", d.Name, cerr))
				continue
			}
		}
		if err == nil {
			d.Stream = cur.Destinations[i].Stream
		}
		count(err == nil, err == nil && reflect.DeepEqual(cur.Destinations[i], d))
		next.Destinations = append(next.Destinations, d)
	}
	for _, d := range cur.Destinations {
		switch {
		case inFile[d.ID]:
		case g.replace:
			s.Removed++
		default:
			next.Destinations = append(next.Destinations, d)
		}
	}
	bInFile := map[string]bool{}
	for _, b := range g.in.Broadcasts {
		if !idRe.MatchString(b.ID) || bInFile[b.ID] {
			s.Fail(fmt.Errorf("broadcast %q: its id is not valid or is repeated", b.Name))
			continue
		}
		bInFile[b.ID] = true
		b.Live, b.SkipUntil = false, nil
		b.Targets = slices.Clone(b.Targets)
		i, err := cur.broadcast(b.ID)
		if err == nil { // one that is on stays on
			old := cur.Broadcasts[i]
			if old.Owner != g.actor {
				count(true, true)
				next.Broadcasts = append(next.Broadcasts, old)
				continue
			}
			b.Owner, b.Live, b.SkipUntil = old.Owner, old.Live, old.SkipUntil
		} else {
			b.Owner = g.owner(b.Owner)
		}
		if cerr := b.clean(next.usable(b.Owner)); cerr != nil {
			s.Fail(fmt.Errorf("broadcast %q: %w", b.Name, cerr))
			continue
		}
		count(err == nil, err == nil && reflect.DeepEqual(cur.Broadcasts[i], b))
		next.Broadcasts = append(next.Broadcasts, b)
	}
	for _, b := range cur.Broadcasts {
		switch {
		case bInFile[b.ID]:
		case g.replace:
			s.Removed++
		default:
			next.Broadcasts = append(next.Broadcasts, b)
		}
	}
	if len(next.Destinations) > maxDestinations || len(next.Broadcasts) > maxBroadcasts {
		s.Fail(fmt.Errorf("the node holds up to %d destinations and %d broadcasts", maxDestinations, maxBroadcasts))
	}
	return next
}

// accounts adds the file's applications and accounts to those of the node. The accounts never go away with a file:
// other destinations may use them. One without its permission must be connected again.
func (g merging) accounts(st *state) error {
	for _, x := range []struct {
		in App
		to *App
	}{{g.in.Apps.YouTube, &st.Apps.YouTube}, {g.in.Apps.Facebook, &st.Apps.Facebook}} {
		if x.in.ID == "" {
			continue
		}
		if x.in.Secret == hidden {
			x.in.Secret = ""
			if x.in.ID == x.to.ID {
				x.in.Secret = x.to.Secret
			}
		}
		if err := x.in.check(); err != nil {
			return err
		}
		*x.to = x.in
	}
	for _, a := range g.in.Accounts {
		if !idRe.MatchString(a.ID) || a.Platform != platformYouTube && a.Platform != platformFacebook || len(a.Name) > 300 || len(a.Ref) > 100 {
			return invalid("the account %q of the file is not valid", a.Name)
		}
		i := slices.IndexFunc(st.Accounts, func(x Account) bool { return x.ID == a.ID })
		if a.Token == hidden || a.Token == "" {
			a.Token, a.Broken = "", true
		}
		switch {
		case i < 0:
			a.Owner = g.owner(a.Owner)
			st.Accounts = append(st.Accounts, a)
		case !a.Broken && st.Accounts[i].Owner == g.actor:
			a.Owner = g.actor
			st.Accounts[i] = a
		}
	}
	if len(st.Accounts) > maxDestinations {
		return invalid("the node holds up to %d accounts", maxDestinations)
	}
	return nil
}

// PrepareServices has nothing to say: no service depends on a broadcast.
func (m *Module) PrepareServices(json.RawMessage, configbundle.Options, *media.Config) {}

var (
	_ configbundle.Extension = (*Module)(nil)
	_ configbundle.Personal  = (*Module)(nil)
)
