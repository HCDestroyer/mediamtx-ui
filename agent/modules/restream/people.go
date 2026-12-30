package restream

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"nodo/agent/internal/auth"
	"nodo/agent/internal/httpx"
	"nodo/agent/internal/module"
)

// Everything here belongs to a person of the panel. An account is only of whoever connected it. A destination is of
// whoever made it, who may lend it to others: they send to it, but do not see its address or change it. A broadcast is
// of whoever made it and of whoever may use all of its destinations: nobody starts, on the page of another, something
// they were not lent. An administrator sees that the rest exists and whose it is, and may take it away, nothing more.

// person is who makes a request.
type person struct {
	name  string
	admin bool
}

// me is who makes a request. The server's own token acts for the oldest administrator.
func (m *Module) me(r *http.Request) person {
	m.adopt()
	p := person{name: module.Actor(r.Context()), admin: module.Role(r.Context()) == auth.RoleAdmin}
	if p.admin && m.people != nil && !m.people.Has(p.name) {
		p.name = m.people.Chief()
	}
	return p
}

// adopt gives what belongs to nobody, as everything did in the first versions, to the oldest administrator.
func (m *Module) adopt() {
	if m.people == nil {
		return
	}
	chief := m.people.Chief()
	if chief == "" {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	st, found := m.st.clone(), false
	take := func(owner *string) {
		if *owner == "" {
			*owner, found = chief, true
		}
	}
	for i := range st.Accounts {
		take(&st.Accounts[i].Owner)
	}
	for i := range st.Destinations {
		take(&st.Destinations[i].Owner)
	}
	for i := range st.Broadcasts {
		take(&st.Broadcasts[i].Owner)
	}
	for i := range st.Studios {
		take(&st.Studios[i].By)
	}
	if found {
		if err := m.saveLocked(st); err != nil {
			m.log.Warn("cannot save the restream file", "err", err)
			return
		}
	}
	found = false
	for i := range m.history {
		take(&m.history[i].Owner)
	}
	if found {
		m.saveHistoryLocked()
	}
}

// usableBy says whether a person may send to a destination.
func (d Destination) usableBy(name string) bool {
	return d.Owner == name || slices.Contains(d.Shared, name)
}

// usable makes the check of a broadcast's destinations: each one must be of, or lent to, all these people.
func (st *state) usable(names ...string) func(id string) bool {
	return func(id string) bool {
		i, err := st.destination(id)
		return err == nil && !slices.ContainsFunc(names, func(n string) bool { return !st.Destinations[i].usableBy(n) })
	}
}

// handles says whether a person may see and run a broadcast.
func (st *state) handles(b Broadcast, name string) bool {
	if b.Owner == name {
		return true
	}
	may := st.usable(name)
	return len(b.Targets) > 0 && !slices.ContainsFunc(b.Targets, func(t Target) bool { return !may(t.ID) })
}

// broadcastOf finds a broadcast that a person may run. To anybody else it does not exist.
func (st *state) broadcastOf(id string, who person) (int, error) {
	i, err := st.broadcast(id)
	if err == nil && !st.handles(st.Broadcasts[i], who.name) {
		return -1, ErrNotFound
	}
	return i, err
}

// destinationOf finds a destination of a person.
func (st *state) destinationOf(id string, who person) (int, error) {
	i, err := st.destination(id)
	if err == nil && st.Destinations[i].Owner != who.name {
		return -1, ErrNotFound
	}
	return i, err
}

// runs says whether whoever makes the request may run a broadcast.
func (m *Module) runs(who person, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	_, err := m.st.broadcastOf(id, who)
	return err
}

// settle keeps every broadcast with only what its owner may use, and every studio with a broadcast that whoever
// connected it may run. It is called after every change: taking back what was lent works at once, also on the air.
func (st *state) settle() {
	for i := range st.Broadcasts {
		b := &st.Broadcasts[i]
		may, cut := st.usable(b.Owner), false
		b.Targets = slices.DeleteFunc(b.Targets, func(t Target) bool {
			if may(t.ID) {
				return false
			}
			cut = cut || !t.Off
			return true
		})
		if cut && !slices.ContainsFunc(b.Targets, func(t Target) bool { return !t.Off }) {
			b.Live = false
		}
	}
	stays := func(s Studio) bool {
		i, err := st.broadcast(s.Broadcast)
		return err == nil && st.handles(st.Broadcasts[i], s.By)
	}
	for i, s := range st.Studios {
		if s.Whole && !stays(s) {
			st.Studios[i].Broadcast = "" // it chooses another
		}
	}
	st.Studios = slices.DeleteFunc(st.Studios, func(s Studio) bool { return !s.Whole && !stays(s) })
}

// ---- lending a destination ----

const maxLent = 50

var errNobody = errors.New("nobody")

// putPeople says who else may send to a destination.
func (m *Module) putPeople(w http.ResponseWriter, r *http.Request) {
	var in struct {
		People []string `json:"people"`
	}
	if !httpx.DecodeBodyMax(w, r, &in, bodyMax) {
		return
	}
	who, id := m.me(r), r.PathValue("id")
	list := cleanPeople(in.People, who.name)
	if len(list) > maxLent {
		fail(w, invalid("a destination is lent to up to %d people", maxLent))
		return
	}
	for _, name := range list {
		if m.people == nil || !m.people.Has(name) {
			fail(w, errNobody)
			return
		}
	}
	err := m.change(func(st *state) error {
		i, err := st.destinationOf(id, who)
		if err == nil {
			st.Destinations[i].Shared = list
		}
		return err
	})
	m.answerDestination(w, http.StatusOK, id, who, err)
}

func cleanPeople(list []string, owner string) []string {
	var out []string
	for _, name := range list {
		if name = strings.TrimSpace(name); name != "" && name != owner && !slices.Contains(out, name) {
			out = append(out, name)
		}
	}
	return out
}

// ---- what an administrator sees of the others ----

// Foreign is something of another person: that it exists, and whose it is.
type Foreign struct {
	Kind     string `json:"kind"` // account, destination or broadcast
	ID       string `json:"id"`
	Name     string `json:"name"`
	Platform string `json:"platform,omitempty"`
	Owner    string `json:"owner"`
	On       bool   `json:"on,omitempty"` // a broadcast that is on the air
}

// foreignLocked lists what a person cannot use, for an administrator to take away.
func (m *Module) foreignLocked(who person) []Foreign {
	out := []Foreign{}
	if !who.admin {
		return out
	}
	for _, b := range m.st.Broadcasts {
		if !m.st.handles(b, who.name) {
			out = append(out, Foreign{Kind: "broadcast", ID: b.ID, Name: b.Name, Owner: b.Owner, On: m.runners[b.ID] != nil})
		}
	}
	for _, d := range m.st.Destinations {
		if !d.usableBy(who.name) {
			out = append(out, Foreign{Kind: "destination", ID: d.ID, Name: d.Name, Platform: d.Platform, Owner: d.Owner})
		}
	}
	for _, a := range m.st.Accounts {
		if a.Owner != who.name {
			out = append(out, Foreign{Kind: "account", ID: a.ID, Name: a.Name, Platform: a.Platform, Owner: a.Owner})
		}
	}
	return out
}

// ---- somebody leaves ----

// leaving is what stays at the platforms when accounts are deleted here.
type leaving struct {
	accounts []Account
	posts    []Post
	broad    []string
}

// drop takes accounts out, with the destinations that publish with them.
func (st *state) drop(out *leaving, is func(Account) bool) {
	for _, a := range st.Accounts {
		if !is(a) {
			continue
		}
		out.accounts = append(out.accounts, a)
		for _, p := range st.Posts {
			if p.Account == a.ID {
				out.posts = append(out.posts, p)
			}
		}
		st.Destinations = slices.DeleteFunc(st.Destinations, func(d Destination) bool { return d.Account == a.ID })
	}
	st.Accounts = slices.DeleteFunc(st.Accounts, is)
}

// removed forgets everything of a person whose account of the panel was deleted: another one may get the same name.
func (m *Module) removed(name string) {
	var out leaving
	err := m.change(func(st *state) error {
		st.drop(&out, func(a Account) bool { return a.Owner == name })
		st.Destinations = slices.DeleteFunc(st.Destinations, func(d Destination) bool { return d.Owner == name })
		for i := range st.Destinations {
			st.Destinations[i].Shared = cleanPeople(st.Destinations[i].Shared, name)
		}
		st.Broadcasts = slices.DeleteFunc(st.Broadcasts, func(b Broadcast) bool {
			if b.Owner == name {
				out.broad = append(out.broad, b.ID)
			}
			return b.Owner == name
		})
		st.Studios = slices.DeleteFunc(st.Studios, func(s Studio) bool { return s.By == name })
		return nil
	})
	if err != nil {
		m.log.Error("what a deleted user had in the restream could not be deleted", "err", err)
		return
	}
	m.mu.Lock()
	for id, f := range m.flows {
		if f.who == name {
			delete(m.flows, id)
		}
	}
	m.history = slices.DeleteFunc(m.history, func(s Session) bool { return s.Owner == name })
	m.saveHistoryLocked()
	m.mu.Unlock()
	for _, id := range out.broad {
		m.frames.forget(id)
	}
	m.closed.Go(func() { m.leave(context.Background(), out) })
}

// leave closes at the platforms the live videos of accounts that are no longer here, and gives back their permission.
func (m *Module) leave(ctx context.Context, out leaving) {
	for _, a := range out.accounts {
		for _, p := range out.posts {
			if p.Account != a.ID || a.Broken {
				continue
			}
			c, cancel := context.WithTimeout(ctx, 15*time.Second)
			if err := m.platform(a.Platform).end(c, a, p); err != nil && !errors.As(err, new(gone)) {
				m.log.Warn("the live video could not be closed at the platform", "platform", a.Platform, "err", err)
			}
			cancel()
		}
		if a.Platform != platformYouTube || a.Token == "" {
			continue
		}
		// Google takes back the permission of the whole channel, also the one another person of the panel gave.
		m.mu.Lock()
		again := slices.ContainsFunc(m.st.Accounts, func(x Account) bool { return x.Platform == a.Platform && x.Ref == a.Ref })
		m.mu.Unlock()
		if again {
			continue
		}
		c, cancel := context.WithTimeout(ctx, 15*time.Second)
		if status, _, err := m.web.form(c, m.web.google+"/revoke", url.Values{"token": {a.Token}}, nil); err != nil || status/100 != 2 {
			m.log.Warn("Google did not confirm that the permission was withdrawn", "status", status, "err", err)
		}
		cancel()
	}
}
