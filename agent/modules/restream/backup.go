package restream

import (
	"encoding/json"
	"fmt"
	"reflect"
	"slices"

	"nodo/agent/internal/configbundle"
	"nodo/agent/internal/media"
)

// ---- configuration file: the "restream" section ----

// Key is the section's name in the configuration file.
func (m *Module) Key() string { return "restream" }

// Export gives the destinations and the broadcasts. Without secrets the keys, and what some addresses hide, stay out.
func (m *Module) Export(secrets bool) any {
	m.mu.Lock()
	defer m.mu.Unlock()
	st := state{Destinations: []Destination{}, Broadcasts: []Broadcast{}, Apps: m.st.Apps, Accounts: slices.Clone(m.st.Accounts)}
	if !secrets {
		for _, a := range []*App{&st.Apps.YouTube, &st.Apps.Facebook} {
			if a.Secret != "" {
				a.Secret = hidden
			}
		}
		for i := range st.Accounts {
			st.Accounts[i].Token = hidden
		}
	}
	for _, d := range m.st.Destinations {
		if !secrets {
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

// Plan adds the file's destinations and broadcasts, or makes the node equal to them when it replaces.
func (m *Module) Plan(raw json.RawMessage, opt configbundle.Options, s *configbundle.Section, _, late *[]configbundle.Step) {
	var in state
	if err := json.Unmarshal(raw, &in); err != nil {
		s.Fail(fmt.Errorf("the restream section is not valid: %w", err))
		return
	}
	m.mu.Lock()
	cur := m.st
	m.mu.Unlock()
	next := state{Destinations: []Destination{}, Broadcasts: []Broadcast{}, Apps: cur.Apps, Accounts: slices.Clone(cur.Accounts)}
	if err := next.takeAccounts(in); err != nil {
		s.Fail(err)
		return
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
	for _, d := range in.Destinations {
		if !idRe.MatchString(d.ID) || inFile[d.ID] {
			s.Fail(fmt.Errorf("destination %q: its id is not valid or is repeated", d.Name))
			continue
		}
		inFile[d.ID] = true
		i, err := cur.destination(d.ID)
		if err == nil { // a file without secrets keeps those of the node
			old := cur.Destinations[i]
			if d.Key == hidden {
				d.Key = old.Key
			}
			if d.URL == old.publicURL() {
				d.URL = old.URL
			}
		} else if d.Key == hidden {
			d.Key = ""
			s.Warnings = append(s.Warnings, fmt.Sprintf("destination %q comes without its key: write it before sending", d.Name))
		}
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
	if !opt.Replace {
		for _, d := range cur.Destinations {
			if !inFile[d.ID] {
				next.Destinations = append(next.Destinations, d)
			}
		}
	} else {
		for _, d := range cur.Destinations {
			if !inFile[d.ID] {
				s.Removed++
			}
		}
	}
	bInFile := map[string]bool{}
	for _, b := range in.Broadcasts {
		if !idRe.MatchString(b.ID) || bInFile[b.ID] {
			s.Fail(fmt.Errorf("broadcast %q: its id is not valid or is repeated", b.Name))
			continue
		}
		bInFile[b.ID] = true
		b.Live, b.SkipUntil = false, nil
		i, err := cur.broadcast(b.ID)
		if err == nil { // one that is on stays on
			b.Live, b.SkipUntil = cur.Broadcasts[i].Live, cur.Broadcasts[i].SkipUntil
		}
		if cerr := b.clean(next.known); cerr != nil {
			s.Fail(fmt.Errorf("broadcast %q: %w", b.Name, cerr))
			continue
		}
		count(err == nil, err == nil && reflect.DeepEqual(cur.Broadcasts[i], b))
		next.Broadcasts = append(next.Broadcasts, b)
	}
	for _, b := range cur.Broadcasts {
		switch {
		case bInFile[b.ID]:
		case opt.Replace:
			s.Removed++
		default:
			next.Broadcasts = append(next.Broadcasts, b)
		}
	}
	if len(next.Destinations) > maxDestinations || len(next.Broadcasts) > maxBroadcasts {
		s.Fail(fmt.Errorf("the node holds up to %d destinations and %d broadcasts", maxDestinations, maxBroadcasts))
		return
	}
	*late = append(*late, func() error {
		return m.change(func(st *state) error {
			next.Posts = st.Posts
			*st = next
			return nil
		})
	})
}

// takeAccounts adds the file's applications and accounts to those of the node. The accounts never go away with a file:
// other destinations may use them. One without its permission must be connected again.
func (st *state) takeAccounts(in state) error {
	for _, x := range []struct{ in, to *App }{{&in.Apps.YouTube, &st.Apps.YouTube}, {&in.Apps.Facebook, &st.Apps.Facebook}} {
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
		*x.to = *x.in
	}
	for _, a := range in.Accounts {
		if !idRe.MatchString(a.ID) || a.Platform != platformYouTube && a.Platform != platformFacebook || len(a.Name) > 300 || len(a.Ref) > 100 {
			return invalid("the account %q of the file is not valid", a.Name)
		}
		i := slices.IndexFunc(st.Accounts, func(x Account) bool { return x.ID == a.ID })
		if a.Token == hidden || a.Token == "" {
			a.Token, a.Broken = "", true
		}
		switch {
		case i < 0:
			st.Accounts = append(st.Accounts, a)
		case !a.Broken:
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

var _ configbundle.Extension = (*Module)(nil)
