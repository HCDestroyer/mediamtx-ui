// Package dvb is the satellite receivers module: dvb:// inputs, the /api/v1/dvb routes, the "dvb" section of the
// configuration file and the receivers (dvb_tune) of an Astra export. Editions that import it can read satellite
// transponders; the others have none of it.
package dvb

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"sort"

	"nodo/agent/internal/configbundle"
	idvb "nodo/agent/internal/dvb"
	"nodo/agent/internal/httpx"
	"nodo/agent/internal/media"
	"nodo/agent/internal/module"
)

func init() { module.Register(&Module{}) }

// Module holds the receivers.
type Module struct {
	reg *idvb.Registry
}

// New wraps a registry that already exists (tests); the agent gets its module from Setup.
func New(reg *idvb.Registry) *Module { return &Module{reg: reg} }

// Name is the module's id.
func (m *Module) Name() string { return "dvb" }

// Registry is the receivers; nil before Setup.
func (m *Module) Registry() *idvb.Registry { return m.reg }

// Setup restores the saved receivers and makes dvb:// inputs available.
func (m *Module) Setup(h *module.Host) error {
	file := idvb.OpenFile(h.DataDir)
	m.reg = idvb.NewRegistry(h.Ctx, idvb.OpenDevice, h.Log, file.Save)
	saved, err := file.Load()
	if err != nil {
		return err
	}
	m.reg.Restore(saved)
	h.Media.DVB = m.reg
	return nil
}

// Routes adds /api/v1/dvb.
func (m *Module) Routes(r module.Router) {
	r.Mux.HandleFunc("GET /api/v1/dvb/devices", r.Auth(m.devices))
	r.Mux.HandleFunc("GET /api/v1/dvb/adapters", r.Auth(m.list))
	r.Mux.HandleFunc("POST /api/v1/dvb/adapters", r.Auth(m.create))
	r.Mux.HandleFunc("PUT /api/v1/dvb/adapters/{id}", r.Auth(m.update))
	r.Mux.HandleFunc("DELETE /api/v1/dvb/adapters/{id}", r.Auth(m.remove))
}

func failure(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, idvb.ErrNotFound):
		httpx.WriteError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, idvb.ErrExists):
		httpx.WriteError(w, http.StatusConflict, err.Error())
	default:
		httpx.WriteError(w, http.StatusBadRequest, err.Error())
	}
}

func (m *Module) devices(w http.ResponseWriter, _ *http.Request) {
	found := idvb.Detect()
	if found == nil {
		found = []idvb.Found{}
	}
	httpx.WriteJSON(w, http.StatusOK, found)
}

func (m *Module) list(w http.ResponseWriter, _ *http.Request) {
	httpx.WriteJSON(w, http.StatusOK, m.reg.List())
}

func decodeAdapter(w http.ResponseWriter, r *http.Request) (idvb.Adapter, bool) {
	var a idvb.Adapter
	return a, httpx.DecodeBodyMax(w, r, &a, 1<<20)
}

func (m *Module) create(w http.ResponseWriter, r *http.Request) {
	a, ok := decodeAdapter(w, r)
	if !ok {
		return
	}
	if a.ID == "" {
		a.ID = httpx.Slug(a.Name)
	}
	v, err := m.reg.Create(a)
	if err != nil {
		failure(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, v)
}

func (m *Module) update(w http.ResponseWriter, r *http.Request) {
	a, ok := decodeAdapter(w, r)
	if !ok {
		return
	}
	if a.ID != "" && a.ID != r.PathValue("id") {
		httpx.WriteError(w, http.StatusBadRequest, "the id of a receiver cannot change")
		return
	}
	a.ID = r.PathValue("id")
	v, err := m.reg.Update(a)
	if err != nil {
		failure(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, v)
}

func (m *Module) remove(w http.ResponseWriter, r *http.Request) {
	if err := m.reg.Delete(r.PathValue("id")); err != nil {
		failure(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// withReceivers is a DVB source that also knows receivers about to be created (an import), so the dvb:// inputs of
// the same file that point at them are valid. With replace, the receivers that exist now do not count: the import
// removes those the file does not have.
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

// ---- configuration file: the "dvb" section ----

// Key is the section's name in the configuration file.
func (m *Module) Key() string { return "dvb" }

// Export lists the receivers. They hold no secrets.
func (m *Module) Export(bool) any {
	list := []idvb.Adapter{}
	for _, v := range m.reg.List() {
		list = append(list, v.Adapter)
	}
	return list
}

// valid reads the section and keeps the receivers that can be created, reporting the others.
func valid(raw json.RawMessage, s *configbundle.Section) ([]idvb.Adapter, map[string]bool, bool) {
	var list []idvb.Adapter
	if err := json.Unmarshal(raw, &list); err != nil {
		if s != nil {
			s.Fail(fmt.Errorf("the dvb section is not a list of receivers: %w", err))
		}
		return nil, nil, false
	}
	ids := map[string]bool{}
	var out []idvb.Adapter
	for _, a := range list {
		a.Normalize()
		if err := a.Validate(); err != nil {
			if s != nil {
				s.Fail(fmt.Errorf("receiver %q: %w", a.ID, err))
			}
			continue
		}
		if ids[a.ID] {
			if s != nil {
				s.Fail(fmt.Errorf("receiver %q is repeated", a.ID))
			}
			continue
		}
		ids[a.ID] = true
		out = append(out, a)
	}
	return out, ids, true
}

// Plan creates and updates receivers before the services (their dvb:// inputs need them) and removes the ones a
// replace leaves out after everything else.
func (m *Module) Plan(raw json.RawMessage, opt configbundle.Options, s *configbundle.Section, early, late *[]configbundle.Step) {
	list, ids, ok := valid(raw, s)
	if !ok {
		return
	}
	have := map[string]idvb.Adapter{}
	for _, v := range m.reg.List() {
		have[v.Adapter.ID] = v.Adapter
	}
	var create, update []idvb.Adapter
	for _, a := range list {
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
			if _, err := m.reg.Create(a); err != nil {
				return fmt.Errorf("receiver %q: %w", a.ID, err)
			}
		}
		for _, a := range update {
			if _, err := m.reg.Update(a); err != nil {
				return fmt.Errorf("receiver %q: %w", a.ID, err)
			}
		}
		return nil
	})
	if len(remove) > 0 {
		*late = append(*late, func() error {
			for _, id := range remove {
				if err := m.reg.Delete(id); err != nil {
					s.Warnings = append(s.Warnings, fmt.Sprintf("receiver %q could not be removed: %v", id, err))
				}
			}
			return nil
		})
	}
}

// PrepareServices lets the services of the file use the receivers the file creates.
func (m *Module) PrepareServices(raw json.RawMessage, opt configbundle.Options, cfg *media.Config) {
	if _, ids, ok := valid(raw, nil); ok {
		cfg.DVB = withReceivers{DVBSource: cfg.DVB, extra: ids, replace: opt.Replace}
	}
}

var (
	_ module.Module          = (*Module)(nil)
	_ module.AstraImporter   = (*Module)(nil)
	_ configbundle.Extension = (*Module)(nil)
)
