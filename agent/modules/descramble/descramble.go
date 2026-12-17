// Package descramble is the descrambling module: the card servers (softcam), DVB-CSA descrambling for services that
// ask for it, the /api/v1/softcam routes, the "softcam" section of the configuration file and the card servers of an
// Astra export.
//
// It is the only module that carries code derived from GPL software (internal/csa follows libdvbcsa). Editions that
// do not import it have none of that code in their binary.
package descramble

import (
	"encoding/json"
	"fmt"
	"net/http"

	"nodo/agent/internal/configbundle"
	idesc "nodo/agent/internal/descramble"
	"nodo/agent/internal/httpx"
	"nodo/agent/internal/media"
	"nodo/agent/internal/module"
	"nodo/agent/internal/softcam"
)

func init() { module.Register(&Module{}) }

// Module ties the saved card servers to the connections the services use.
type Module struct {
	store  *softcam.Store
	holder *softcam.Holder
}

// New wraps a store and holder that already exist (tests); the agent gets its module from Setup.
func New(store *softcam.Store, holder *softcam.Holder) *Module {
	return &Module{store: store, holder: holder}
}

// Name is the module's id.
func (m *Module) Name() string { return "descramble" }

// Setup reads the card servers, connects to them and lets services descramble.
func (m *Module) Setup(h *module.Host) error {
	st, err := softcam.OpenStore(h.DataDir)
	if err != nil {
		return fmt.Errorf("softcam settings: %w", err)
	}
	m.store, m.holder = st, &softcam.Holder{}
	m.apply()
	h.Media.Descramble = idesc.Factory{Req: m.holder}
	return nil
}

// apply connects to the saved servers, replacing the previous connections.
func (m *Module) apply() {
	servers := m.store.Servers()
	if len(servers) == 0 {
		m.holder.Set(nil)
		return
	}
	m.holder.Set(softcam.NewPool(servers, nil))
}

// Routes adds /api/v1/softcam (administrators only: it configures card servers).
func (m *Module) Routes(r module.Router) {
	r.Mux.HandleFunc("GET /api/v1/softcam", r.Admin(m.get))
	r.Mux.HandleFunc("PUT /api/v1/softcam", r.Admin(m.put))
}

type view struct {
	Servers []softcam.Public `json:"servers"`
	Status  []softcam.Status `json:"status"`
}

func (m *Module) view() view {
	v := view{Servers: m.store.Public(), Status: m.holder.Status()}
	if v.Status == nil {
		v.Status = []softcam.Status{}
	}
	return v
}

// get never returns passwords or keys.
func (m *Module) get(w http.ResponseWriter, _ *http.Request) {
	httpx.WriteJSON(w, http.StatusOK, m.view())
}

// put replaces the list of servers. A password or key left empty keeps the saved one.
func (m *Module) put(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Servers []softcam.Setting `json:"servers"`
	}
	if !httpx.DecodeBodyMax(w, r, &body, 1<<16) {
		return
	}
	if err := m.store.Replace(body.Servers); err != nil {
		httpx.WriteError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	m.apply()
	httpx.WriteJSON(w, http.StatusOK, m.view())
}

// ---- configuration file: the "softcam" section ----

// Section is the "softcam" section of the configuration file.
type Section struct {
	Servers []softcam.Setting `json:"servers"`
}

// Key is the section's name in the configuration file.
func (m *Module) Key() string { return "softcam" }

// Export lists the card servers; without secrets their passwords and keys are left out.
func (m *Module) Export(secrets bool) any {
	servers := m.store.Settings()
	if !secrets {
		for i := range servers {
			servers[i].Password, servers[i].Key = "", ""
		}
	}
	return Section{Servers: servers}
}

// Plan replaces the card servers with the file's (merged with the current ones unless replacing). A server the node
// does not know yet needs its password in the file.
func (m *Module) Plan(raw json.RawMessage, opt configbundle.Options, s *configbundle.Section, early, _ *[]configbundle.Step) {
	var sec Section
	if err := json.Unmarshal(raw, &sec); err != nil {
		s.Fail(fmt.Errorf("the softcam section is not valid: %w", err))
		return
	}
	cur := m.store.Settings()
	byID := map[string]softcam.Setting{}
	for _, c := range cur {
		byID[c.ID] = c
	}
	var want []softcam.Setting
	seen := map[string]bool{}
	for _, v := range sec.Servers {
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
	if err := m.store.Validate(want); err != nil {
		s.Fail(err)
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
	*early = append(*early, func() error {
		if err := m.store.Replace(want); err != nil {
			return fmt.Errorf("softcam: %w", err)
		}
		m.apply()
		return nil
	})
}

// PrepareServices does nothing: services do not refer to card servers by anything the file creates.
func (m *Module) PrepareServices(json.RawMessage, configbundle.Options, *media.Config) {}

var (
	_ module.Module          = (*Module)(nil)
	_ module.AstraImporter   = (*Module)(nil)
	_ configbundle.Extension = (*Module)(nil)
)
