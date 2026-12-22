// Panel API for the lineup: channels, categories, bouquets and packages.
package iptv

import (
	"net/http"

	"nodo/agent/internal/httpx"
)

// AdminChannel is a service with what the module adds to it.
type AdminChannel struct {
	ChannelMeta
	Name    string `json:"name"`
	Number  int    `json:"number,omitempty"`
	Running bool   `json:"running"`
	Hidden  bool   `json:"hidden"`
}

func (m *Module) listChannels(w http.ResponseWriter, _ *http.Request) {
	if m.streams == nil {
		httpx.WriteJSON(w, http.StatusOK, []AdminChannel{})
		return
	}
	chans := m.streams.Channels()
	ids := make([]string, len(chans))
	for i, c := range chans {
		ids[i] = c.ID
	}
	metas, err := m.store.ChannelMetas(ids)
	if err != nil {
		fail(w, err)
		return
	}
	out := make([]AdminChannel, 0, len(chans))
	for _, c := range chans {
		out = append(out, AdminChannel{ChannelMeta: metas[c.ID], Name: c.Name, Number: c.Number, Running: c.Running, Hidden: c.Hidden})
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

func (m *Module) putChannel(w http.ResponseWriter, r *http.Request) {
	var c ChannelMeta
	if !httpx.DecodeBodyMax(w, r, &c, 1<<16) {
		return
	}
	c.ServiceID = r.PathValue("id")
	c, err := m.store.SetChannelMeta(c)
	if err != nil {
		fail(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, c)
}

func (m *Module) listCategories(w http.ResponseWriter, _ *http.Request) {
	v, err := m.store.Categories()
	if err != nil {
		fail(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, v)
}

func (m *Module) putCategory(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var c Category
	if !httpx.DecodeBodyMax(w, r, &c, 1<<16) {
		return
	}
	if id != 0 {
		c.ID = id
	}
	c, err := m.store.PutCategory(c)
	if err != nil {
		fail(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, c)
}

func (m *Module) deleteCategory(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if err := m.store.DeleteCategory(id); err != nil {
		fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (m *Module) listBouquets(w http.ResponseWriter, _ *http.Request) {
	v, err := m.store.Bouquets()
	if err != nil {
		fail(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, v)
}

func (m *Module) putBouquet(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var b Bouquet
	if !httpx.DecodeBodyMax(w, r, &b, 4<<20) {
		return
	}
	if id != 0 {
		b.ID = id
	}
	b, err := m.store.PutBouquet(b)
	if err != nil {
		fail(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, b)
}

func (m *Module) deleteBouquet(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if err := m.store.DeleteBouquet(id); err != nil {
		fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (m *Module) listPackages(w http.ResponseWriter, _ *http.Request) {
	v, err := m.store.Packages()
	if err != nil {
		fail(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, v)
}

func (m *Module) putPackage(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var p Package
	if !httpx.DecodeBodyMax(w, r, &p, 1<<20) {
		return
	}
	p.ID = id
	if id != 0 {
		cur, err := m.store.Package(id)
		if err != nil {
			fail(w, err)
			return
		}
		if cur.ArgosPlan != "" {
			httpx.WriteError(w, http.StatusConflict, "the package comes from Argos: change the plan in Argos")
			return
		}
	}
	p.ArgosPlan, p.CompanyID, p.Version = "", "", 0
	p, err := m.store.PutPackage(p)
	if err != nil {
		fail(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, p)
}

// putPackageStart sets the channel the package's TVs open when switched on; allowed on Argos packages too.
func (m *Module) putPackageStart(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var in struct {
		Channel string `json:"startChannel"`
		Always  bool   `json:"startAlways"`
	}
	if !httpx.DecodeBodyMax(w, r, &in, 1<<12) {
		return
	}
	if in.Channel != "" && !m.hasChannel(in.Channel) {
		httpx.WriteError(w, http.StatusBadRequest, "that channel does not exist")
		return
	}
	p, err := m.store.SetPackageStart(id, in.Channel, in.Always)
	if err != nil {
		fail(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, p)
}

// hasChannel says whether a service of this agent has that id.
func (m *Module) hasChannel(id string) bool {
	if m.streams == nil {
		return false
	}
	for _, c := range m.streams.Channels() {
		if c.ID == id {
			return true
		}
	}
	return false
}

func (m *Module) deletePackage(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if cur, err := m.store.Package(id); err == nil && cur.ArgosPlan != "" {
		httpx.WriteError(w, http.StatusConflict, "the package comes from Argos: remove the plan in Argos")
		return
	}
	if err := m.store.DeletePackage(id); err != nil {
		fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
