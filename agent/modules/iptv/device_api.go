package iptv

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"nodo/agent/internal/auth"
	"nodo/agent/internal/module"
)

// The API the Nodo app speaks, under /nodo/v1 on the subscribers' listener. Everything after registration goes with
// the device's token (Authorization: Bearer, or in the path of a stream so players can follow HLS links).

const deviceAPI = "/nodo/v1"

// deviceLimits are the module's brakes on the device API.
type deviceLimits struct {
	// registrations slows down a script registering devices from one address; a hotel behind one address gets
	// plenty before the first wait.
	registrations *auth.Limiter
	// logins locks the user-and-password shortcut of a device for 5 minutes after 5 wrong tries.
	logins *auth.Limiter
}

func newDeviceLimits() deviceLimits {
	return deviceLimits{registrations: auth.NewLimiter(60, time.Second, time.Minute), logins: auth.NewLimiter(4, 5*time.Minute, 5*time.Minute)}
}

func (m *Module) deviceRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET "+deviceAPI+"/sitio", m.siteDescriptor)
	mux.HandleFunc("GET "+deviceAPI+"/servidores", m.otherServers)
	mux.HandleFunc("GET "+deviceAPI+"/servidores/{id}/logo", func(w http.ResponseWriter, r *http.Request) { serveRelayLogo(m, w, r) })
	mux.HandleFunc("GET "+deviceAPI+"/openapi.yaml", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/yaml; charset=utf-8")
		_, _ = w.Write(deviceOpenAPI)
	})
	mux.HandleFunc("POST "+deviceAPI+"/equipos", m.registerDevice)
	mux.HandleFunc("GET "+deviceAPI+"/equipo", m.deviceStatus)
	mux.HandleFunc("POST "+deviceAPI+"/equipo/acceso", m.deviceLogin)
	mux.HandleFunc("DELETE "+deviceAPI+"/equipo/acceso", m.deviceLogout)
	mux.HandleFunc("GET "+deviceAPI+"/prueba", m.netProbe)
	mux.HandleFunc("POST "+deviceAPI+"/equipo/red", m.netReport)
	mux.HandleFunc("GET "+deviceAPI+"/equipo/cuenta", m.deviceAccount)
	mux.HandleFunc("POST "+deviceAPI+"/equipo/multicast", m.multicastLease)
	mux.HandleFunc("DELETE "+deviceAPI+"/equipo/multicast", m.multicastRelease)
	mux.HandleFunc("POST "+deviceAPI+"/emparejar", m.pairByCode)
	mux.HandleFunc("GET "+deviceAPI+"/canales", m.deviceChannels)
	mux.HandleFunc("GET "+deviceAPI+"/guia", m.deviceGuide)
	mux.HandleFunc("GET "+deviceAPI+"/guia/{key}", m.deviceChannelGuide)
	mux.HandleFunc("GET "+deviceAPI+"/live/{token}/{file}", m.deviceLive)
	mux.HandleFunc("GET "+deviceAPI+"/live/{token}/{id}/{seg}", m.deviceSegment)
	mux.HandleFunc("GET "+deviceAPI+"/foto/{token}/{file}", m.deviceThumb)
	mux.HandleFunc("GET "+deviceAPI+"/mensajes", m.deviceMessages)
	mux.HandleFunc("GET "+deviceAPI+"/eventos", m.deviceEvents)
	mux.HandleFunc("GET "+deviceAPI+"/imagenes/{hash}", m.deviceMessageImage)
	mux.HandleFunc("GET "+logoPrefix+"{hash}", m.serveLogo)
	mux.HandleFunc("GET "+deviceAPI+"/app.apk", m.deviceApp)
	mux.HandleFunc("POST "+deviceAPI+"/mensajes/{id}/{accion}", m.deviceMessageSeen)
}

// ---- the site key ----

// keyFile holds the Ed25519 key the site descriptor is signed with. Every node of the operator should carry the same
// key (imported from the panel), whose public half is built into the app; a node without one makes its own.
const keyFile = "iptv-site.key"

// siteKey returns the signing key, creating it on first use.
func (m *Module) siteKey() (ed25519.PrivateKey, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.key != nil {
		return m.key, nil
	}
	path := filepath.Join(m.dir, keyFile)
	data, err := os.ReadFile(path)
	if err == nil {
		seed, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(data)))
		if err != nil || len(seed) != ed25519.SeedSize {
			return nil, fmt.Errorf("%s: not an Ed25519 key", keyFile)
		}
		m.key = ed25519.NewKeyFromSeed(seed)
		return m.key, nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	_, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	if err := writeKey(path, key); err != nil {
		return nil, err
	}
	m.key = key
	return key, nil
}

func writeKey(path string, key ed25519.PrivateKey) error {
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, []byte(base64.StdEncoding.EncodeToString(key.Seed())+"\n"), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// importKey replaces the signing key with the operator's (its 32-byte seed, base64).
func (m *Module) importKey(seed string) (ed25519.PublicKey, error) {
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(seed))
	if err != nil || len(raw) != ed25519.SeedSize {
		return nil, fmt.Errorf("%w: the key is the 32-byte Ed25519 seed in base64", ErrInvalid)
	}
	key := ed25519.NewKeyFromSeed(raw)
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := writeKey(filepath.Join(m.dir, keyFile), key); err != nil {
		return nil, err
	}
	m.key = key
	return key.Public().(ed25519.PublicKey), nil
}

// keyID names a public key briefly: the first 8 bytes of its SHA-256.
func keyID(pub ed25519.PublicKey) string {
	h := sha256.Sum256(pub)
	return hex.EncodeToString(h[:8])
}

// ---- site descriptor ----

// SiteDescriptor tells the app what this server is and how it can deliver the channels. It is signed: the body goes
// as it is, and X-Nodo-Signature carries the Ed25519 signature of those exact bytes (base64).
type SiteDescriptor struct {
	V           int            `json:"v"`
	Name        string         `json:"name"`
	Time        int64          `json:"time"`
	API         string         `json:"api"`
	Deliveries  []string       `json:"deliveries"`
	Recommended string         `json:"recommended"`
	Multicast   *MulticastInfo `json:"multicast,omitempty"`
	Support     string         `json:"support,omitempty"`
	Key         string         `json:"key"`
}

// MulticastInfo says where multicast arrives and which group to try.
type MulticastInfo struct {
	Networks []string `json:"networks"`
	// TestURL is a group of the lineup the app joins for a moment to see whether multicast reaches it.
	TestURL string `json:"testUrl"`
}

// groups maps each channel to its multicast group, from the multicast module when the edition has it.
func (m *Module) groups() map[string]module.Group {
	out := map[string]module.Group{}
	if m.groupsFn != nil { // tests
		for _, g := range m.groupsFn() {
			out[g.Channel] = g
		}
		return out
	}
	for _, other := range module.All() {
		if src, ok := other.(module.GroupSource); ok {
			for _, g := range src.Groups() {
				if _, seen := out[g.Channel]; !seen {
					out[g.Channel] = g
				}
			}
		}
	}
	return out
}

func groupURL(g module.Group) string {
	scheme := "udp"
	if g.RTP {
		scheme = "rtp"
	}
	return fmt.Sprintf("%s://@%s:%d", scheme, g.IP, g.Port)
}

func inNetworks(ip string, nets []string) bool {
	a, err := netip.ParseAddr(ip)
	if err != nil {
		return false
	}
	a = a.Unmap()
	for _, n := range nets {
		if p, err := netip.ParsePrefix(n); err == nil && p.Contains(a) {
			return true
		}
	}
	return false
}

func (m *Module) siteDescriptor(w http.ResponseWriter, r *http.Request) {
	key, err := m.siteKey()
	if err != nil {
		m.log.Error("site key", "error", err)
		http.Error(w, "server error", http.StatusInternalServerError)
		return
	}
	cfg := m.config()
	d := SiteDescriptor{V: 1, Name: m.serverName(cfg), Time: m.store.now().Unix(), API: deviceAPI, Deliveries: []string{"http-ts", "hls"},
		Recommended: "http-ts", Support: cfg.SupportPhone, Key: keyID(key.Public().(ed25519.PublicKey))}
	if d.Name == "" {
		d.Name = "Nodo"
	}
	if groups := m.groups(); len(groups) > 0 {
		info := &MulticastInfo{Networks: append([]string{}, cfg.MulticastNetworks...)}
		for _, c := range m.streams.Channels() {
			if g, ok := groups[c.ID]; ok && !c.Hidden {
				info.TestURL = groupURL(g)
				break
			}
		}
		if info.TestURL != "" {
			d.Multicast = info
			d.Deliveries = append([]string{"multicast"}, d.Deliveries...)
			ip := remoteIP(r)
			if inNetworks(ip, cfg.MulticastNetworks) && !inNetworks(ip, cfg.WirelessNetworks) {
				d.Recommended = "multicast"
			}
		}
	}
	body, _ := json.Marshal(d)
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Nodo-Signature", base64.StdEncoding.EncodeToString(ed25519.Sign(key, body)))
	_, _ = w.Write(body)
}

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
	if d := m.limits.registrations.Wait(ip); d > 0 {
		w.Header().Set("Retry-After", strconv.Itoa(int(d.Seconds())+1))
		problem(w, http.StatusTooManyRequests, "demasiados_registros", "too many registrations from this address")
		return
	}
	m.limits.registrations.Fail(ip)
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
	sub, err := m.store.Login(body.Username, body.Password)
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
	ip := remoteIP(r)
	if d := guesses.Wait(ip); d > 0 {
		w.Header().Set("Retry-After", strconv.Itoa(int(d.Seconds())+1))
		problem(w, http.StatusTooManyRequests, "bloqueado", "too many attempts")
		return
	}
	sub, err := m.store.Login(body.Username, body.Password)
	if err != nil {
		guesses.FailGuess(ip, body.Username, body.Password)
		problem(w, http.StatusUnauthorized, "acceso_incorrecto", "wrong user or password")
		return
	}
	d, err := m.store.DeviceByCode(body.Code)
	if err != nil || d.State != DevPending {
		guesses.Fail(ip) // codes are guessable one by one: charge the misses too
		problem(w, http.StatusNotFound, "codigo_desconocido", "no device is waiting with that code")
		return
	}
	guesses.Succeed(ip)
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

// AppLineup is GET /nodo/v1/canales: the channels a device may watch.
type AppLineup struct {
	APIVersion int    `json:"apiVersion"`
	Version    string `json:"version"`
	Watch      bool   `json:"watch"`
	// Cut: the subscriber is cut and Channels holds only the operator's channel, for the payment screen.
	Cut bool `json:"cut,omitempty"`
	// Status is a fingerprint of what /equipo says (how the device works and the account): when it differs from
	// the one the app last saw, it asks /equipo again. The lineup is what apps check often, so a change in the
	// panel (kids mode, the start channel, a payment reminder) reaches the TV within a check, not at the next
	// switch-on.
	Status string `json:"status,omitempty"`
	// Events is where the app hears live that something of its own changed (Server-Sent Events, events.go).
	Events string `json:"events,omitempty"`
	// MonoLogos: the operator wants the logos in black and white. Gallery logos already come grey; the app greys the
	// ones at outside addresses.
	MonoLogos bool `json:"monoLogos,omitempty"`
	// Web is the version of the web app (Nodo TV) this server carries: a web TV running another one reloads.
	Web        string       `json:"web,omitempty"`
	Categories []Category   `json:"categories"`
	Channels   []AppChannel `json:"channels"`
}

// AppChannel is one channel of a device's lineup, with every way to receive it.
type AppChannel struct {
	Num int   `json:"num"` // the number the viewer dials: the channel number, or the position when it has none
	LCN int   `json:"lcn,omitempty"`
	ID  int64 `json:"id"` // the stream id, the same as in Xtream
	// Key is the service's own id: stable, for favorites and the last channel even when numbers change.
	Key        string        `json:"key"`
	Name       string        `json:"name"`
	Category   int64         `json:"category,omitempty"`
	Logo       string        `json:"logo,omitempty"`
	EPG        string        `json:"epgId,omitempty"`
	Audio      []string      `json:"audio"`     // ISO 639-2, in the order the stream carries them
	Subtitles  []string      `json:"subtitles"` // ISO 639-2
	Deliveries []AppDelivery `json:"deliveries"`
	// Frame and Thumb show what a kids channel is on, renewed every minute and a half while TVs in kids mode are on
	// (the app adds ?t= to fetch the newest): Frame is an MPEG-TS clip of one keyframe, cut by Nodo, for apps that
	// decode it themselves; Thumb is the same picture as a JPEG, only when the host has FFmpeg. Absent before the
	// first cut.
	Frame string `json:"frame,omitempty"`
	Thumb string `json:"thumb,omitempty"`
}

// AppDelivery is one way to receive a channel.
type AppDelivery struct {
	Type string `json:"type"` // multicast, http-ts or hls
	URL  string `json:"url"`
	// Networks, on multicast, are where it arrives: the app tries it only from an address inside them (none: the
	// device's own setup decides).
	Networks []string `json:"networks,omitempty"`
}

// lineupAPIVersion is the version of the lineup's shape: a new field keeps it, a change an app must know raises it.
const lineupAPIVersion = 1

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

// deviceChannels is the lineup of an enabled device, with a version (ETag) so the app refreshes only on changes.
func (m *Module) deviceChannels(w http.ResponseWriter, r *http.Request) {
	tok := bearer(r)
	d, ok := m.device(w, r, tok)
	if !ok {
		return
	}
	if d.State != DevEnabled {
		problem(w, http.StatusForbidden, "pendiente", "the device is not enabled yet")
		return
	}
	sub, err := m.store.Subscriber(d.SubscriberID)
	if err != nil {
		problem(w, http.StatusForbidden, "sin_abonado", "the device has no subscriber")
		return
	}
	if !m.onSite(sub, r) {
		problem(w, http.StatusForbidden, "fuera_del_sitio", "this TV plays only from its site's network")
		return
	}
	mono := m.config().MonoLogos
	out := AppLineup{APIVersion: lineupAPIVersion, Watch: m.store.CanWatch(sub), Categories: []Category{}, Channels: []AppChannel{}}
	var items []lineupItem
	if out.Watch {
		var err error
		if items, err = m.lineup(sub); err != nil {
			problem(w, http.StatusInternalServerError, "error", "server error")
			return
		}
	} else if it, ok := m.cutItem(sub); ok {
		items, out.Cut = []lineupItem{it}, true
	}
	ticket, err := m.streamTicket(d.ID)
	if err != nil {
		problem(w, http.StatusInternalServerError, "error", "server error")
		return
	}
	scheme, host, port := originOf(r)
	origin := scheme + "://" + net.JoinHostPort(strings.Trim(host, "[]"), port)
	out.Events = eventsURL(origin, ticket)
	if len(items) > 0 {
		base := origin + deviceAPI + "/live/" + ticket + "/"
		groups := m.groups()
		networks := m.config().MulticastNetworks
		used := map[int64]bool{}
		for _, it := range items {
			c := AppChannel{Num: it.Num, LCN: it.Channel.Number, ID: it.Meta.StreamID, Key: it.Channel.ID, Name: it.Channel.Name,
				Category: it.Category, Logo: logoURL(r, it.Meta.Logo, mono), EPG: epgID(it), Audio: nonNil(it.Channel.Audio), Subtitles: nonNil(it.Channel.Subtitles)}
			if g, ok := groups[it.Channel.ID]; ok && !onlyHLS(d.Kind) {
				c.Deliveries = append(c.Deliveries, AppDelivery{Type: "multicast", URL: groupURL(g), Networks: networks})
			}
			if !onlyHLS(d.Kind) {
				c.Deliveries = append(c.Deliveries, AppDelivery{Type: "http-ts", URL: base + strconv.FormatInt(c.ID, 10) + ".ts"})
			}
			c.Deliveries = append(c.Deliveries, AppDelivery{Type: "hls", URL: base + strconv.FormatInt(c.ID, 10) + ".m3u8"})
			if frame, jpeg := m.thumbOf(it.Channel.ID); frame {
				foto := strings.Replace(base, "/live/", "/foto/", 1) + strconv.FormatInt(c.ID, 10)
				c.Frame = foto + ".ts"
				if jpeg {
					c.Thumb = foto + ".jpg"
				}
			}
			out.Channels = append(out.Channels, c)
			used[it.Category] = true
		}
		if cats, err := m.store.Categories(); err == nil {
			for _, c := range cats {
				if used[c.ID] {
					out.Categories = append(out.Categories, c)
				}
			}
		}
	}
	out.Status = statusPrint(m.statusOf(d, ""))
	out.MonoLogos = mono
	out.Web = webTVVersion
	body, _ := json.Marshal(out)
	sum := sha256.Sum256(body)
	out.Version = hex.EncodeToString(sum[:8])
	etag := `"` + out.Version + `"`
	w.Header().Set("ETag", etag)
	w.Header().Set("Cache-Control", "no-cache")
	if r.Header.Get("If-None-Match") == etag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	writeJSON(w, out)
}

// deviceSubscriber resolves the token in a stream path to the subscriber of an enabled device. who names the device
// for the screens count: a TV is the same viewer whichever address (IPv4 or IPv6) each request comes from.
func (m *Module) deviceSubscriber(w http.ResponseWriter, r *http.Request) (sub Subscriber, who string, ok bool) {
	id, ok := m.ticketDevice(r.PathValue("token"))
	if !ok {
		http.Error(w, "unauthorized", http.StatusUnauthorized) // the app reloads the lineup for fresh URLs
		return Subscriber{}, "", false
	}
	d, err := m.store.Device(id)
	if err != nil || d.State != DevEnabled {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return Subscriber{}, "", false
	}
	sub, err = m.store.Subscriber(d.SubscriberID)
	if err != nil {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return Subscriber{}, "", false
	}
	if !m.onSite(sub, r) {
		http.Error(w, "outside the site", http.StatusForbidden)
		return Subscriber{}, "", false
	}
	if r.PathValue("seg") == "" {
		m.store.Touch(d.ID, remoteIP(r)) // the start of a stream, not each HLS segment
	}
	return sub, "device:" + strconv.FormatInt(d.ID, 10), true
}

func (m *Module) deviceLive(w http.ResponseWriter, r *http.Request) {
	file := r.PathValue("file")
	id, ext := file, ""
	if i := strings.LastIndexByte(file, '.'); i > 0 {
		id, ext = file[:i], file[i:]
	}
	if ext != ".ts" && ext != ".m3u8" {
		http.NotFound(w, r)
		return
	}
	sub, who, ok := m.deviceSubscriber(w, r)
	if !ok {
		return
	}
	m.serveLive(w, r, sub, id, ext, who)
}

func (m *Module) deviceSegment(w http.ResponseWriter, r *http.Request) {
	seg := r.PathValue("seg")
	if !strings.HasSuffix(seg, ".ts") {
		http.NotFound(w, r)
		return
	}
	sub, who, ok := m.deviceSubscriber(w, r)
	if !ok {
		return
	}
	m.serveSegment(w, r, sub, r.PathValue("id"), seg, who)
}

// otherServers lists, by name, the servers Nodo TV's «Otro servidor» may open: the ones the operator chose from the
// Nodo service's catalog and that are authorized now. The app picks one; nobody types an address.
func (m *Module) otherServers(w http.ResponseWriter, _ *http.Request) {
	list := []map[string]string{}
	for _, c := range m.activeRelayServers() {
		e := map[string]string{"id": c.ID, "nombre": c.Name}
		if c.Logo {
			e["logo"] = deviceAPI + "/servidores/" + c.ID + "/logo"
		}
		list = append(list, e)
	}
	out := map[string]any{"servidores": list}
	// The TV also lists the servers the Nodo service offers to the apps, asking the service itself: one «Otro
	// servidor» with every server the viewer may open.
	if serviceURL != "" {
		out["apps"] = strings.TrimRight(serviceURL, "/")
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(out)
}

// tvProblem is an RFC 9457 answer with "mensaje": the text the TV shows as it is, for a viewer.
func tvProblem(w http.ResponseWriter, status int, code, detail, message string) {
	w.Header().Set("Content-Type", "application/problem+json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{"type": "about:blank", "title": code, "status": status, "detail": detail, "code": code, "mensaje": message})
}

// denyScreens refuses a stream beyond the plan's screens. A Nodo app gets a message to show and how many screens
// are in use; an Xtream player gets the plain answer it understands.
func (m *Module) denyScreens(w http.ResponseWriter, r *http.Request, sub Subscriber, limit int) {
	if !strings.HasPrefix(r.URL.Path, deviceAPI+"/") {
		http.Error(w, "maximum connections reached", http.StatusForbidden)
		return
	}
	plural := "pantallas"
	if limit == 1 {
		plural = "pantalla"
	}
	msg := fmt.Sprintf("Su plan permite ver %d %s a la vez y ya están todas en uso. Apague otro televisor o teléfono y vuelva a intentar.", limit, plural)
	if sub.Kind == KindSite {
		msg = "Este canal no está disponible en este momento. Consulte en recepción."
	}
	tvProblem(w, http.StatusTooManyRequests, "pantallas_ocupadas", fmt.Sprintf("%d of %d screens in use", m.screens.count(sub.ID), limit), msg)
}

// denyAccount refuses a stream to an account that may not watch; a Nodo app gets the screen to show (contract §6).
func (m *Module) denyAccount(w http.ResponseWriter, r *http.Request, sub Subscriber) {
	if !strings.HasPrefix(r.URL.Path, deviceAPI+"/") {
		http.Error(w, "account not active", http.StatusForbidden)
		return
	}
	screen := screenFor(sub)
	msg := "Este servicio no está disponible. Comuníquese con su proveedor."
	switch {
	case sub.Kind == KindSite:
		msg = "La televisión no está disponible en este momento. Consulte en recepción."
	case screen == ScreenInstall:
		msg = "Su servicio todavía no está activo: se activa al terminar la instalación."
	case screen == ScreenPayment:
		msg = "Su servicio está suspendido por falta de pago. Pague para volver a ver los canales."
	}
	w.Header().Set("Content-Type", "application/problem+json")
	w.WriteHeader(http.StatusForbidden)
	_ = json.NewEncoder(w).Encode(map[string]any{"type": "about:blank", "title": "cuenta_sin_acceso", "status": http.StatusForbidden,
		"detail": "account not active", "code": "cuenta_sin_acceso", "mensaje": msg, "pantalla": screen})
}

// multicastLease answers POST /nodo/v1/equipo/multicast {"streamId": n}: the app asks before joining a channel's
// group, and again every 60 s while it plays (the heartbeat). Nodo sends the group once to the network and the
// network copies it, so this permit is how a multicast screen is counted, per device. Refused at the limit with the
// same message as HTTP. The OLT's IGMP profile (max groups per ONT) is the hard limit for a device that is not ours.
func (m *Module) multicastLease(w http.ResponseWriter, r *http.Request) {
	d, ok := m.device(w, r, bearer(r))
	if !ok {
		return
	}
	if d.State != DevEnabled || d.SubscriberID == 0 {
		problem(w, http.StatusConflict, "equipo_no_habilitado", "the device is not enabled for a subscriber")
		return
	}
	var body struct {
		StreamID int64 `json:"streamId"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<10)).Decode(&body); err != nil || body.StreamID <= 0 {
		problem(w, http.StatusBadRequest, "datos_invalidos", "streamId is required")
		return
	}
	sub, err := m.store.Subscriber(d.SubscriberID)
	if err != nil || !m.onSite(sub, r) {
		problem(w, http.StatusForbidden, "fuera_de_red", "the device is not where its subscriber watches")
		return
	}
	svc, ok, allowed := m.watchable(sub, strconv.FormatInt(body.StreamID, 10))
	if !allowed {
		m.denyAccount(w, r, sub)
		return
	}
	if !ok {
		problem(w, http.StatusNotFound, "canal_no_disponible", "the channel is not in the subscriber's lineup")
		return
	}
	acc, err := m.store.AccessOf(sub)
	if err != nil {
		problem(w, http.StatusInternalServerError, "error", "server error")
		return
	}
	if !m.screens.lease(sub, acc.Screens, d.ID, svc, remoteIP(r)) {
		m.denyScreens(w, r, sub, acc.Screens)
		return
	}
	writeStatusJSON(w, http.StatusOK, map[string]int{"renewSeconds": 60, "expiresSeconds": int(mcastIdle.Seconds())})
}

// multicastRelease answers DELETE /nodo/v1/equipo/multicast: the app stopped playing by multicast.
func (m *Module) multicastRelease(w http.ResponseWriter, r *http.Request) {
	d, ok := m.device(w, r, bearer(r))
	if !ok {
		return
	}
	m.screens.unlease(d.SubscriberID, d.ID)
	w.WriteHeader(http.StatusNoContent)
}
