// A reseller's screens: the TVs and players of its lines. The reseller types the code a waiting screen shows and the
// screen starts with that line, without the client typing a user or a password on the TV.
package iptv

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"nodo/agent/internal/httpx"
	"nodo/agent/internal/module"
)

// myScreen is what a reseller sees of a screen: no addresses, tokens or MACs.
type myScreen struct {
	ID         int64  `json:"id"`
	Label      string `json:"label,omitempty"`
	Kind       string `json:"kind"`
	Model      string `json:"model,omitempty"`
	AppVersion string `json:"appVersion,omitempty"`
	State      string `json:"state"`
	LastSeen   int64  `json:"lastSeen,omitempty"`
	EnabledAt  int64  `json:"enabledAt,omitempty"`
}

func toMyScreen(d Device) myScreen {
	return myScreen{ID: d.ID, Label: d.Label, Kind: d.Kind, Model: d.Model, AppVersion: d.AppVersion, State: d.State,
		LastSeen: d.LastSeen, EnabledAt: d.EnabledAt}
}

// myScreens is a line's screens and how many it may have, for the panel's "2 de 4".
type myScreens struct {
	Screens []myScreen `json:"screens"`
	Max     int        `json:"max"`
}

func (m *Module) myLineScreens(w http.ResponseWriter, r *http.Request) {
	cur, ok := m.mine(w, r)
	if !ok {
		return
	}
	list, err := m.store.Devices(DeviceFilter{Subscriber: cur.ID})
	if err != nil {
		fail(w, err)
		return
	}
	limit, err := m.store.maxDevices(cur)
	if err != nil {
		fail(w, err)
		return
	}
	out := myScreens{Screens: []myScreen{}, Max: limit}
	for _, d := range list {
		out.Screens = append(out.Screens, toMyScreen(d))
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

// activateScreen enables the waiting screen that shows the code, for the reseller's line.
func (m *Module) activateScreen(w http.ResponseWriter, r *http.Request) {
	cur, ok := m.mineToChange(w, r)
	if !ok {
		return
	}
	var in struct {
		Code  string `json:"code"`
		Label string `json:"label"`
	}
	if !httpx.DecodeBodyMax(w, r, &in, 1<<12) {
		return
	}
	if cur.State == StateGone {
		httpx.WriteError(w, http.StatusConflict, "the line is cancelled: only the operator can turn it on again")
		return
	}
	// Codes are short: a reseller guessing them one by one is slowed down like anyone else.
	key := "reseller:" + module.Actor(r.Context())
	if d := guesses.Wait(key); d > 0 {
		w.Header().Set("Retry-After", strconv.Itoa(int(d/time.Second)+1))
		httpx.WriteError(w, http.StatusTooManyRequests, "too many wrong codes: wait a moment")
		return
	}
	d, err := m.store.DeviceByCode(strings.TrimSpace(in.Code))
	if err != nil || d.State != DevPending {
		guesses.Fail(key)
		httpx.WriteError(w, http.StatusNotFound, "no screen is waiting with that code: check the code the TV shows")
		return
	}
	guesses.Succeed(key)
	d, err = m.store.Configure(d.ID, DeviceConfig{SubscriberID: cur.ID, Label: in.Label})
	if err != nil {
		if errors.Is(err, ErrLimit) {
			httpx.WriteError(w, http.StatusConflict, "the line already has all its screens: remove one first")
			return
		}
		fail(w, err)
		return
	}
	m.log.Info("screen activated by a reseller", "device", d.Code, "line", cur.Username, "reseller", module.Actor(r.Context()))
	httpx.WriteJSON(w, http.StatusOK, toMyScreen(d))
}

// removeScreen takes a screen off the reseller's line: it stops playing and shows a new code to be activated again.
func (m *Module) removeScreen(w http.ResponseWriter, r *http.Request) {
	cur, ok := m.mineToChange(w, r)
	if !ok {
		return
	}
	id, err := strconv.ParseInt(r.PathValue("device"), 10, 64)
	if err != nil || id <= 0 {
		httpx.WriteError(w, http.StatusBadRequest, "invalid screen")
		return
	}
	d, err := m.store.Device(id)
	if err != nil || d.SubscriberID != cur.ID {
		fail(w, ErrNotFound)
		return
	}
	if err := m.store.DeleteDevice(id); err != nil {
		fail(w, err)
		return
	}
	m.screens.kick(cur.ID)
	m.log.Info("screen removed by a reseller", "device", d.Code, "line", cur.Username, "reseller", module.Actor(r.Context()))
	w.WriteHeader(http.StatusNoContent)
}
