// Panel API for subscribers, their devices and the site key.
package iptv

import (
	"crypto/ed25519"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"nodo/agent/internal/httpx"
)

func (m *Module) listSubscribers(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limit, _ := strconv.Atoi(q.Get("limit"))
	v, err := m.store.Subscribers(SubscriberFilter{Query: q.Get("q"), State: q.Get("state"), Holder: q.Get("owner"), Limit: limit})
	if err != nil {
		fail(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, v)
}

func (m *Module) getSubscriber(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	v, err := m.store.Subscriber(id)
	if err != nil {
		fail(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, v)
}

func (m *Module) createSubscriber(w http.ResponseWriter, r *http.Request) {
	var v Subscriber
	if !httpx.DecodeBodyMax(w, r, &v, 1<<16) {
		return
	}
	// The panel creates Nodo-only subscribers; a link to Argos comes through the integration (contract §4.2 vincular).
	v.ArgosService, v.ArgosClient, v.ArgosCompany, v.Version = "", "", "", 0
	v.Owner = "" // a reseller's lines are sold from its own page
	defaults := v.Defaults
	v, err := m.store.CreateSubscriber(v, true)
	if err != nil {
		fail(w, err)
		return
	}
	if defaults != (DeviceDefaults{}) {
		if v, err = m.store.SetDeviceDefaults(v.ID, defaults); err != nil {
			fail(w, err)
			return
		}
	}
	httpx.WriteJSON(w, http.StatusCreated, v)
}

func (m *Module) updateSubscriber(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var v Subscriber
	if !httpx.DecodeBodyMax(w, r, &v, 1<<16) {
		return
	}
	defaults := v.Defaults // Nodo's own, for a linked subscriber too
	cur, err := m.store.Subscriber(id)
	if err != nil {
		fail(w, err)
		return
	}
	if cur.Linked() {
		// Argos owns the data, package and state of a linked subscriber (contract §1): only the note and how it
		// reaches the network (Nodo's) change here.
		cur.Note, cur.Access = v.Note, v.Access
		v = cur
	}
	v.ID, v.ArgosService, v.ArgosClient, v.ArgosCompany, v.Version = id, cur.ArgosService, cur.ArgosClient, cur.ArgosCompany, 0
	v, err = m.store.UpdateSubscriber(v)
	if err != nil {
		fail(w, err)
		return
	}
	if defaults != cur.Defaults {
		if v, err = m.store.SetDeviceDefaults(id, defaults); err != nil {
			fail(w, err)
			return
		}
	}
	if !m.store.CanWatch(v) {
		m.screens.kick(v.ID)
	}
	httpx.WriteJSON(w, http.StatusOK, v)
}

func (m *Module) setPassword(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var body struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if !httpx.DecodeBodyMax(w, r, &body, 1<<12) {
		return
	}
	cur, err := m.store.Subscriber(id)
	if err != nil {
		fail(w, err)
		return
	}
	if cur.Linked() {
		httpx.WriteError(w, http.StatusConflict, "Argos owns the credentials of this subscriber: ask Argos for a new password")
		return
	}
	if err := m.store.SetPassword(id, body.Username, body.Password, true); err != nil {
		fail(w, err)
		return
	}
	m.screens.kick(id)
	w.WriteHeader(http.StatusNoContent)
}

func (m *Module) deleteSubscriber(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if cur, err := m.store.Subscriber(id); err == nil && cur.Linked() {
		httpx.WriteError(w, http.StatusConflict, "the subscriber is linked to Argos: remove the service in Argos")
		return
	}
	if err := m.store.DeleteSubscriber(id); err != nil {
		fail(w, err)
		return
	}
	m.screens.kick(id)
	w.WriteHeader(http.StatusNoContent)
}

// ---- devices ----

func deviceFail(w http.ResponseWriter, err error) {
	if errors.Is(err, ErrLimit) {
		httpx.WriteError(w, http.StatusConflict, err.Error())
		return
	}
	fail(w, err)
}

func (m *Module) listDevices(w http.ResponseWriter, r *http.Request) {
	f := DeviceFilter{State: r.URL.Query().Get("state")}
	if v := r.URL.Query().Get("subscriber"); v != "" {
		f.Subscriber, _ = strconv.ParseInt(v, 10, 64)
	}
	list, err := m.store.Devices(f)
	if err != nil {
		fail(w, err)
		return
	}
	subs := map[int64]Subscriber{}
	for i, d := range list {
		sub, ok := subs[d.SubscriberID] // a waiting device has none: its network decides
		if !ok {
			sub, _ = m.store.Subscriber(d.SubscriberID)
			subs[d.SubscriberID] = sub
		}
		if m.store.Wireless(sub, d) {
			list[i].Link = AccessWireless
		}
	}
	httpx.WriteJSON(w, http.StatusOK, list)
}

// presetDevice enters the MAC of a box for a subscriber before it is installed.
func (m *Module) presetDevice(w http.ResponseWriter, r *http.Request) {
	var body struct {
		DeviceConfig
		MAC string `json:"mac"`
	}
	if !httpx.DecodeBodyMax(w, r, &body, 1<<12) {
		return
	}
	d, err := m.store.Preset(body.MAC, body.DeviceConfig)
	if err != nil {
		deviceFail(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, d)
}

// DeviceImportReport says what a list of MACs did.
type DeviceImportReport struct {
	Added  int      `json:"added"`
	Errors []string `json:"errors"`
}

// importDevices reads "mac,username[,label]" lines (the list that comes with a batch of boxes, with their owners).
func (m *Module) importDevices(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Data string `json:"data"`
	}
	if !httpx.DecodeBodyMax(w, r, &body, 2<<20) {
		return
	}
	rep := DeviceImportReport{Errors: []string{}}
	byUser := map[string]Subscriber{}
	subs, err := m.store.Subscribers(SubscriberFilter{})
	if err != nil {
		fail(w, err)
		return
	}
	for _, s := range subs {
		byUser[s.Username] = s
	}
	for n, line := range strings.Split(strings.ReplaceAll(body.Data, "\r", ""), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(strings.ToLower(line), "mac") || strings.HasPrefix(line, "#") {
			continue
		}
		f := strings.FieldsFunc(line, func(r rune) bool { return r == ',' || r == ';' || r == '\t' })
		if len(f) < 2 {
			rep.Errors = append(rep.Errors, fmt.Sprintf("line %d: mac,username[,label]", n+1))
			continue
		}
		sub, ok := byUser[strings.TrimSpace(f[1])]
		if !ok {
			rep.Errors = append(rep.Errors, fmt.Sprintf("line %d: no subscriber %q", n+1, strings.TrimSpace(f[1])))
			continue
		}
		c := DeviceConfig{SubscriberID: sub.ID}
		if len(f) > 2 {
			// For a site the third field is the room; for a home, the device's name.
			if sub.Kind == KindSite {
				c.Room = strings.TrimSpace(f[2])
			} else {
				c.Label = strings.TrimSpace(f[2])
			}
		}
		if _, err := m.store.Preset(f[0], c); err != nil {
			rep.Errors = append(rep.Errors, fmt.Sprintf("line %d: %v", n+1, err))
			continue
		}
		rep.Added++
		if len(rep.Errors) > 200 {
			break
		}
	}
	httpx.WriteJSON(w, http.StatusOK, rep)
}

// configureDevice enables a waiting device or changes an enabled one.
func (m *Module) configureDevice(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var c DeviceConfig
	if !httpx.DecodeBodyMax(w, r, &c, 1<<12) {
		return
	}
	before, _ := m.store.Device(id)
	d, err := m.store.Configure(id, c)
	if err != nil {
		deviceFail(w, err)
		return
	}
	if before.SubscriberID != d.SubscriberID {
		m.kickDevice(id)
	}
	httpx.WriteJSON(w, http.StatusOK, d)
}

// deleteDevice revokes a device (its token stops working) and frees its MAC to register again.
func (m *Module) deleteDevice(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if err := m.store.DeleteDevice(id); err != nil {
		fail(w, err)
		return
	}
	m.kickDevice(id)
	w.WriteHeader(http.StatusNoContent)
}

// SiteKeyView shows the public half of the signing key, which the app must carry.
type SiteKeyView struct {
	PublicKey string `json:"publicKey"`
	KeyID     string `json:"keyId"`
}

func (m *Module) getSiteKey(w http.ResponseWriter, _ *http.Request) {
	key, err := m.siteKey()
	if err != nil {
		fail(w, err)
		return
	}
	pub := key.Public().(ed25519.PublicKey)
	httpx.WriteJSON(w, http.StatusOK, SiteKeyView{PublicKey: base64.StdEncoding.EncodeToString(pub), KeyID: keyID(pub)})
}

// putSiteKey imports the operator's key, so every node signs with the key the app trusts.
func (m *Module) putSiteKey(w http.ResponseWriter, r *http.Request) {
	var body struct {
		PrivateKey string `json:"privateKey"`
	}
	if !httpx.DecodeBodyMax(w, r, &body, 1<<12) {
		return
	}
	pub, err := m.importKey(body.PrivateKey)
	if err != nil {
		fail(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, SiteKeyView{PublicKey: base64.StdEncoding.EncodeToString(pub), KeyID: keyID(pub)})
}
