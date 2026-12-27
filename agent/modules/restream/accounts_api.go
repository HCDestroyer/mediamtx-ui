package restream

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"nodo/agent/internal/httpx"
	"nodo/agent/internal/module"
)

func (m *Module) accountRoutes(r module.Router, base string) {
	r.Mux.HandleFunc("GET "+base+"/apps", r.Admin(m.getApps))
	r.Mux.HandleFunc("PUT "+base+"/apps", r.Admin(m.putApps))
	r.Mux.HandleFunc("POST "+base+"/connect", r.Operator(m.connectAccount))
	r.Mux.HandleFunc("GET "+base+"/connect/{id}", r.Operator(m.pollAccount))
	r.Mux.HandleFunc("POST "+base+"/accounts/token", r.Operator(m.tokenAccount))
	r.Mux.HandleFunc("GET "+base+"/accounts/{id}/pages", r.Operator(m.accountPages))
	r.Mux.HandleFunc("DELETE "+base+"/accounts/{id}", r.Operator(m.deleteAccount))
}

// AccountView is an account without its token.
type AccountView struct {
	ID       string `json:"id"`
	Platform string `json:"platform"`
	Name     string `json:"name"`
	Broken   bool   `json:"broken,omitempty"`
}

// accountsView lists the accounts of a person, and the platforms whose application is ready to connect more.
func (m *Module) accountsView(who person) map[string]any {
	m.mu.Lock()
	defer m.mu.Unlock()
	list, ready := []AccountView{}, []string{}
	for _, a := range m.st.Accounts {
		if a.Owner == who.name {
			list = append(list, AccountView{a.ID, a.Platform, a.Name, a.Broken})
		}
	}
	for _, p := range []string{platformYouTube, platformFacebook} {
		if a := m.st.Apps.of(p); a.ID != "" && a.Secret != "" {
			ready = append(ready, p)
		}
	}
	return map[string]any{"list": list, "ready": ready, "crosspost": m.st.Apps.Facebook.Crosspost}
}

type appView struct {
	ID        string `json:"id"`
	HasSecret bool   `json:"hasSecret"`
	Crosspost bool   `json:"crosspost,omitempty"`
}

func (m *Module) getApps(w http.ResponseWriter, _ *http.Request) {
	m.mu.Lock()
	defer m.mu.Unlock()
	view := func(a App) appView { return appView{a.ID, a.Secret != "", a.Crosspost} }
	httpx.WriteJSON(w, http.StatusOK, map[string]appView{platformYouTube: view(m.st.Apps.YouTube), platformFacebook: view(m.st.Apps.Facebook)})
}

// putApps saves the applications. A secret that does not come stays as it is, unless the application is another.
func (m *Module) putApps(w http.ResponseWriter, r *http.Request) {
	type in struct {
		ID     string  `json:"id"`
		Secret *string `json:"secret"`
		// Crosspost is Facebook's; what does not come stays.
		Crosspost *bool `json:"crosspost"`
	}
	var body struct {
		YouTube  *in `json:"youtube"`
		Facebook *in `json:"facebook"`
	}
	if !httpx.DecodeBodyMax(w, r, &body, bodyMax) {
		return
	}
	err := m.change(func(st *state) error {
		for _, x := range []struct {
			in *in
			to *App
		}{{body.YouTube, &st.Apps.YouTube}, {body.Facebook, &st.Apps.Facebook}} {
			if x.in == nil {
				continue
			}
			a := App{ID: strings.TrimSpace(x.in.ID), Crosspost: x.to.Crosspost}
			if x.in.Crosspost != nil {
				a.Crosspost = *x.in.Crosspost && x.to == &st.Apps.Facebook
			}
			if x.in.Secret != nil {
				a.Secret = strings.TrimSpace(*x.in.Secret)
			} else if a.ID == x.to.ID {
				a.Secret = x.to.Secret
			}
			if err := a.check(); err != nil {
				return err
			}
			*x.to = a
		}
		return nil
	})
	if err != nil {
		fail(w, err)
		return
	}
	m.getApps(w, r)
}

func (a App) check() error {
	if len(a.ID) > 200 || len(a.Secret) > 200 || strings.ContainsFunc(a.ID+a.Secret, blank) {
		return invalid("the application's id and secret have no spaces")
	}
	return nil
}

const maxFlows = 20

func (m *Module) connectAccount(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Platform string `json:"platform"`
	}
	if !httpx.DecodeBodyMax(w, r, &in, bodyMax) {
		return
	}
	if in.Platform != platformYouTube && in.Platform != platformFacebook {
		fail(w, invalid("that platform is not connected with an account"))
		return
	}
	f, err := m.platform(in.Platform).connect(r.Context())
	if err != nil {
		fail(w, err)
		return
	}
	id := randomID()
	f.who = m.me(r).name
	m.mu.Lock()
	for k, old := range m.flows {
		if time.Now().After(old.Until) || len(m.flows) >= maxFlows {
			delete(m.flows, k)
		}
	}
	f.last = time.Now()
	m.flows[id] = &f
	m.mu.Unlock()
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"id": id, "code": f.Code, "url": f.URL, "until": f.Until, "every": int(f.Every.Seconds())})
}

// pollAccount says whether the person has allowed the connection. The platform is asked no more often than it wants.
func (m *Module) pollAccount(w http.ResponseWriter, r *http.Request) {
	id, who := r.PathValue("id"), m.me(r)
	m.mu.Lock()
	f := m.flows[id]
	if f != nil && f.who != who.name {
		m.mu.Unlock()
		fail(w, ErrNotFound)
		return
	}
	if f == nil || time.Now().After(f.Until) {
		delete(m.flows, id)
		m.mu.Unlock()
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"state": "expired"})
		return
	}
	if time.Since(f.last) < f.Every {
		m.mu.Unlock()
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"state": "pending"})
		return
	}
	f.last = time.Now()
	copied := *f
	m.mu.Unlock()
	list, err := m.platform(copied.platform).poll(r.Context(), copied)
	if errors.Is(err, errPending) {
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"state": "pending"})
		return
	}
	var out []AccountView
	if err == nil {
		out, err = m.addAccounts(who, list)
	}
	if err != nil && errors.Is(r.Context().Err(), context.Canceled) {
		return
	}
	m.mu.Lock()
	delete(m.flows, id)
	m.mu.Unlock()
	if err != nil {
		fail(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"state": "done", "accounts": out})
}

// tokenAccount connects a Facebook page with a token made by hand, for whoever cannot use the code.
func (m *Module) tokenAccount(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Token string `json:"token"`
	}
	if !httpx.DecodeBodyMax(w, r, &in, bodyMax) {
		return
	}
	in.Token = strings.TrimSpace(in.Token)
	if in.Token == "" || len(in.Token) > 1000 || strings.ContainsFunc(in.Token, blank) {
		fail(w, invalid("write the page's token"))
		return
	}
	a, err := m.platform(platformFacebook).(facebook).page(r.Context(), in.Token)
	var out []AccountView
	if err == nil {
		out, err = m.addAccounts(m.me(r), []Account{a})
	}
	if err != nil {
		fail(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, map[string]any{"accounts": out})
}

// addAccounts keeps the accounts of a person; one they already had gets its new permission. The same page connected by
// two people is two accounts, each with its own permission.
func (m *Module) addAccounts(who person, list []Account) ([]AccountView, error) {
	out := []AccountView{}
	err := m.change(func(st *state) error {
		for _, a := range list {
			a.Owner = who.name
			i := slices.IndexFunc(st.Accounts, func(x Account) bool { return x.Owner == a.Owner && x.Platform == a.Platform && x.Ref == a.Ref })
			if i >= 0 {
				a.ID = st.Accounts[i].ID
				st.Accounts[i] = a
			} else {
				if len(st.Accounts) >= maxDestinations {
					return invalid("there are already %d accounts", maxDestinations)
				}
				a.ID = randomID()
				st.Accounts = append(st.Accounts, a)
			}
			out = append(out, AccountView{ID: a.ID, Platform: a.Platform, Name: a.Name})
		}
		return nil
	})
	return out, err
}

func (m *Module) accountPages(w http.ResponseWriter, r *http.Request) {
	who := m.me(r)
	m.mu.Lock()
	a, ok := m.st.account(r.PathValue("id"))
	m.mu.Unlock()
	if !ok || a.Owner != who.name || a.Platform != platformFacebook {
		fail(w, ErrNotFound)
		return
	}
	list, err := m.platform(platformFacebook).(facebook).partners(r.Context(), a)
	if err != nil {
		fail(w, m.told(a, err))
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"pages": list})
}

// deleteAccount forgets an account, and tells Google. One with destinations stays until they are gone, unless it is an
// administrator who takes away the one of another: then its destinations go with it.
func (m *Module) deleteAccount(w http.ResponseWriter, r *http.Request) {
	id, who := r.PathValue("id"), m.me(r)
	var out leaving
	err := m.change(func(st *state) error {
		a, ok := st.account(id)
		mine := a.Owner == who.name
		if !ok || !mine && !who.admin {
			return ErrNotFound
		}
		if mine && slices.ContainsFunc(st.Destinations, func(d Destination) bool { return d.Account == id }) {
			return ErrInUse
		}
		st.drop(&out, func(a Account) bool { return a.ID == id })
		return nil
	})
	if err != nil {
		fail(w, err)
		return
	}
	m.leave(context.WithoutCancel(r.Context()), out)
	w.WriteHeader(http.StatusNoContent)
}
