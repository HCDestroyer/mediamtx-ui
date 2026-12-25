// Nodo app API: registration, login, pairing and the state of a device.
package iptv

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"nodo/agent/internal/auth"
)

// ---- devices ----

// DeviceStatus is what a device learns about itself.
type DeviceStatus struct {
	ID          int64         `json:"id"`
	Code        string        `json:"code"`
	MAC         string        `json:"mac,omitempty"`
	State       string        `json:"state"`
	Token       string        `json:"token,omitempty"` // only when it is issued
	Message     string        `json:"message,omitempty"`
	PollSeconds int           `json:"pollSeconds,omitempty"`
	Config      *DeviceView   `json:"config,omitempty"`
	Account     *AccountState `json:"account,omitempty"`
	// App is the newest Android app on the node, when the operator uploaded one: the app offers it if it is newer.
	App *AppUpdate `json:"app,omitempty"`
}

// DeviceView is how an enabled device must work.
type DeviceView struct {
	Mode         string `json:"mode"`
	Label        string `json:"label,omitempty"`
	Delivery     string `json:"delivery"`
	Fallback     string `json:"fallback,omitempty"`
	StartChannel int64  `json:"startChannel,omitempty"` // stream id
	// StartAlways opens StartChannel at every switch-on, over the viewer's last channel (set on the package).
	StartAlways bool   `json:"startAlways,omitempty"`
	Kids        bool   `json:"kids"`
	Channels    string `json:"channels"`
	Room        string `json:"room,omitempty"`
	// Link is fibra or inalambrico: on a wireless link the app keeps a longer buffer and waits longer before it
	// gives up on the main delivery.
	Link string `json:"link"`
	// Welcome is the site's greeting, shown when the TV is switched on (hotels).
	Welcome string `json:"welcome,omitempty"`
	// MulticastPermit is where the app asks before joining a group and renews every 60 s while it plays: a
	// multicast screen is counted per device. Present when the device may play by multicast.
	MulticastPermit string `json:"multicastPermit,omitempty"`
}

// AccountState is what the TV shows about the subscriber: the payment screen when cut, a reminder when overdue.
type AccountState struct {
	Name string `json:"name,omitempty"`
	// User is the subscriber's user name, shown on the TV's Ajustes when there is no name.
	User string `json:"user,omitempty"`
	// Kind is hogar or sitio: a site's TV never shows the payment screen, it asks the guest to call reception.
	Kind      string `json:"kind"`
	State     string `json:"state"`
	Overdue   bool   `json:"overdue"`
	ExpiresAt int64  `json:"expiresAt,omitempty"`
	Watch     bool   `json:"watch"`
	Support   string `json:"support,omitempty"`
	// Screen is what the TV shows over the channels (contract §6): instalacion, recordatorio, pago, sin_acceso or "".
	Screen string `json:"screen,omitempty"`
	// Statement is where the app reads the amounts for the reminder and the payment screen.
	Statement string `json:"statement,omitempty"`
}

func bearer(r *http.Request) string {
	h := r.Header.Get("Authorization")
	if len(h) > 7 && strings.EqualFold(h[:7], "Bearer ") {
		return strings.TrimSpace(h[7:])
	}
	return ""
}

// device finds the caller's device by its token; it answers 401 itself when there is none, which tells the app to
// register again (the device was deleted).
func (m *Module) device(w http.ResponseWriter, r *http.Request, tok string) (Device, bool) {
	d, err := m.store.DeviceByToken(tok)
	if err != nil {
		problem(w, http.StatusUnauthorized, "equipo_desconocido", "the device token is not valid: register again")
		return Device{}, false
	}
	m.store.Touch(d.ID, remoteIP(r))
	// The Android app names its version on every call: after it updates itself the panel sees the new one.
	if v := strings.TrimSpace(r.Header.Get("X-Nodo-App")); v != "" && v != d.AppVersion {
		m.store.SetAppVersion(d.ID, v)
		d.AppVersion = v
	}
	return d, true
}

func (m *Module) statusOf(d Device, tok string) DeviceStatus {
	st := DeviceStatus{ID: d.ID, Code: d.Code, MAC: d.MAC, State: d.State, Token: tok, App: m.appUpdate()}
	cfg := m.config()
	switch d.State {
	case DevPending:
		st.PollSeconds = 5
		st.Message = fmt.Sprintf("Para ver los canales, pida al operador que habilite este equipo. Código: %s", d.Code)
		if d.MAC != "" {
			st.Message += " · MAC: " + d.MAC
		}
	case DevEnabled:
		st.PollSeconds = 300 // the app's heartbeat: it picks up changes made in the panel
		view := &DeviceView{Mode: d.Mode, Label: d.Label, Delivery: d.Delivery, Fallback: d.Fallback, Kids: d.Kids, Channels: deviceAPI + "/canales", Room: d.Room}
		st.Config = view
		view.Link = AccessFiber
		if d.Delivery == "multicast" || d.Fallback == "multicast" {
			view.MulticastPermit = deviceAPI + "/equipo/multicast"
		}
		start := d.StartChannel
		sub, subErr := m.store.Subscriber(d.SubscriberID)
		if subErr == nil && sub.PackageID != 0 {
			// The device's own channel wins; the package's fills in. "Always" comes from the package.
			if p, err := m.store.Package(sub.PackageID); err == nil && p.StartChannel != "" {
				if start == "" {
					start = p.StartChannel
				}
				view.StartAlways = p.StartAlways
			}
		}
		if start != "" {
			if metas, err := m.store.ChannelMetas([]string{start}); err == nil {
				view.StartChannel = metas[start].StreamID
			}
		}
		if view.StartChannel == 0 {
			view.StartAlways = false
		}
		if subErr == nil {
			if m.store.Wireless(sub, d) {
				view.Link = AccessWireless
			}
			st.Account = &AccountState{Name: sub.Name, User: sub.Username, Kind: sub.Kind, State: sub.State, Overdue: sub.Overdue, ExpiresAt: sub.ExpiresAt, Watch: m.store.CanWatch(sub),
				Support: cfg.SupportPhone, Screen: screenFor(sub)}
			if s := st.Account.Screen; s == ScreenPayment || s == ScreenReminder {
				st.Account.Statement = deviceAPI + "/equipo/cuenta"
			}
			if sub.Kind == KindSite {
				if site, err := m.store.Site(sub.ID); err == nil {
					view.Welcome = site.Welcome
				}
			}
		}
	}
	return st
}

// statusPrint fingerprints the parts of a status the app acts on: its config and account. The app update is left
// out (the app checks it on its own heartbeat), and so are the id, code and token, which never change.
func statusPrint(st DeviceStatus) string {
	body, _ := json.Marshal(struct {
		Config  *DeviceView   `json:"config"`
		Account *AccountState `json:"account"`
	}{st.Config, st.Account})
	sum := sha256.Sum256(body)
	return hex.EncodeToString(sum[:6])
}

func (m *Module) registerDevice(w http.ResponseWriter, r *http.Request) {
	ip := remoteIP(r)
	if d := m.limits.registrations.Wait(auth.NetKey(ip)); d > 0 {
		w.Header().Set("Retry-After", strconv.Itoa(int(d.Seconds())+1))
		problem(w, http.StatusTooManyRequests, "demasiados_registros", "too many registrations from this address")
		return
	}
	m.limits.registrations.Fail(auth.NetKey(ip))
	var reg Registration
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<13)).Decode(&reg); err != nil {
		problem(w, http.StatusBadRequest, "cuerpo_invalido", "the body is not the JSON of a registration")
		return
	}
	d, tok, err := m.store.Register(reg, ip)
	switch {
	case errors.Is(err, ErrMACInUse):
		m.log.Warn("device registration with the MAC of an enabled device", "mac", reg.MAC, "ip", ip)
		problem(w, http.StatusConflict, "mac_en_uso", "this MAC belongs to an enabled device; the operator must free it in the panel")
		return
	case errors.Is(err, ErrInvalid):
		problem(w, http.StatusBadRequest, "datos_invalidos", err.Error())
		return
	case errors.Is(err, ErrInUse):
		problem(w, http.StatusServiceUnavailable, "demasiados_pendientes", err.Error())
		return
	case err != nil:
		m.log.Error("device registration", "error", err)
		problem(w, http.StatusInternalServerError, "error", "server error")
		return
	}
	if d.State == DevEnabled {
		m.log.Info("preset device enabled itself", "mac", d.MAC, "subscriber", d.Username)
	}
	if d.State == DevPending && d.SubscriberID == 0 {
		d = m.placeInSite(d, ip)
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusCreated)
	_ = json.NewEncoder(w).Encode(m.statusOf(d, tok))
}

func (m *Module) deviceStatus(w http.ResponseWriter, r *http.Request) {
	d, ok := m.device(w, r, bearer(r))
	if !ok {
		return
	}
	writeJSON(w, m.statusOf(d, ""))
}

// deviceLogin is the technician's shortcut: the subscriber's user and password typed on the waiting screen enable
// the device for that subscriber. The password is not kept on the device.
func (m *Module) deviceLogin(w http.ResponseWriter, r *http.Request) {
	d, ok := m.device(w, r, bearer(r))
	if !ok {
		return
	}
	key := "device:" + strconv.FormatInt(d.ID, 10)
	if wait := m.limits.logins.Wait(key); wait > 0 {
		w.Header().Set("Retry-After", strconv.Itoa(int(wait.Seconds())+1))
		problem(w, http.StatusTooManyRequests, "bloqueado", "too many wrong passwords: wait a few minutes")
		return
	}
	var body struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<12)).Decode(&body); err != nil {
		problem(w, http.StatusBadRequest, "cuerpo_invalido", "send username and password")
		return
	}
	if d.State != DevPending {
		problem(w, http.StatusConflict, "ya_habilitado", "the device is already enabled")
		return
	}
	sub, wait, err := m.checkLogin(r.Context(), remoteIP(r), body.Username, body.Password)
	if wait > 0 {
		w.Header().Set("Retry-After", strconv.Itoa(int(wait.Seconds())+1))
		problem(w, http.StatusTooManyRequests, "bloqueado", "too many wrong passwords from this address: wait a moment")
		return
	}
	if err != nil {
		m.limits.logins.Fail(key)
		problem(w, http.StatusUnauthorized, "acceso_incorrecto", "wrong user or password")
		return
	}
	m.limits.logins.Succeed(key)
	d, err = m.store.EnableFor(d.ID, sub)
	if m.deviceFail(w, err) {
		return
	}
	m.log.Info("device enabled with the subscriber's password", "device", d.Code, "subscriber", sub.Username)
	writeJSON(w, m.statusOf(d, ""))
}

// pairByCode lets a subscriber enable a TV from a phone: the code the TV shows, with the subscriber's user and password.
func (m *Module) pairByCode(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Code     string `json:"code"`
		Username string `json:"username"`
		Password string `json:"password"`
		Label    string `json:"label"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<12)).Decode(&body); err != nil {
		problem(w, http.StatusBadRequest, "cuerpo_invalido", "send code, username and password")
		return
	}
	// Codes are guessable one by one: the misses are charged too, apart from the passwords.
	codes := "code:" + auth.NetKey(remoteIP(r))
	wait := guesses.Wait(codes)
	var sub Subscriber
	var err error
	if wait == 0 {
		sub, wait, err = m.checkLogin(r.Context(), remoteIP(r), body.Username, body.Password)
	}
	if wait > 0 {
		w.Header().Set("Retry-After", strconv.Itoa(int(wait.Seconds())+1))
		problem(w, http.StatusTooManyRequests, "bloqueado", "too many attempts")
		return
	}
	if err != nil {
		problem(w, http.StatusUnauthorized, "acceso_incorrecto", "wrong user or password")
		return
	}
	d, err := m.store.DeviceByCode(body.Code)
	if err != nil || d.State != DevPending {
		guesses.Fail(codes)
		problem(w, http.StatusNotFound, "codigo_desconocido", "no device is waiting with that code")
		return
	}
	d, err = m.store.Configure(d.ID, DeviceConfig{SubscriberID: sub.ID, Label: body.Label})
	if m.deviceFail(w, err) {
		return
	}
	m.log.Info("device paired by code", "device", d.Code, "subscriber", sub.Username)
	writeJSON(w, map[string]any{"id": d.ID, "label": d.Label, "state": d.State})
}

// placeInSite puts a device that registered from a site's network in that site: enabled at once when the site says
// so (the operator gives it a room later), otherwise waiting in the site's list.
func (m *Module) placeInSite(d Device, ip string) Device {
	site, ok := m.store.SiteForIP(ip)
	if !ok {
		return d
	}
	if site.AutoEnable {
		nd, err := m.store.Configure(d.ID, DeviceConfig{SubscriberID: site.SubscriberID, Mode: ModeSTB})
		if err == nil {
			m.log.Info("device enabled in its site", "device", d.Code, "site", site.Username, "ip", ip)
			return nd
		}
		m.log.Warn("device could not be enabled in its site", "device", d.Code, "site", site.Username, "error", err)
	}
	if err := m.store.SuggestSite(d.ID, site.SubscriberID); err == nil {
		if nd, err := m.store.Device(d.ID); err == nil {
			return nd
		}
	}
	return d
}

// onSite tells whether a request may use a site's channels: a hotel TV plays only from the hotel's networks, so a
// token copied out of the building is useless. Sites without networks and homes are not bound.
func (m *Module) onSite(sub Subscriber, r *http.Request) bool {
	if sub.Kind != KindSite {
		return true
	}
	site, err := m.store.Site(sub.ID)
	if err != nil || len(site.Networks) == 0 {
		return true
	}
	return inNetworks(remoteIP(r), site.Networks)
}

func (m *Module) deviceFail(w http.ResponseWriter, err error) bool {
	switch {
	case err == nil:
		return false
	case errors.Is(err, ErrLimit):
		tvProblem(w, http.StatusConflict, "limite_de_equipos", err.Error(),
			"Esta cuenta ya tiene todos los equipos que permite su plan. Pida al operador que quite uno o que amplíe el plan.")
	case errors.Is(err, ErrInvalid):
		problem(w, http.StatusBadRequest, "datos_invalidos", err.Error())
	default:
		m.log.Error("device", "error", err)
		problem(w, http.StatusInternalServerError, "error", "server error")
	}
	return true
}
