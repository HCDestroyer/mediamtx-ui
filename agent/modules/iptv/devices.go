package iptv

import (
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
)

// Devices are the TVs, set-top boxes and phones that watch through the Nodo app (plan §4.5–4.6). A device registers
// itself from the app (it shows its code and MAC and waits), and the operator enables it for a subscriber from the
// panel; or the operator enters the MAC of a set-top box beforehand and the box enables itself on first contact; or
// the technician types the subscriber's user and password on the waiting screen. In every case the device ends up
// with a token of its own: the password is never kept on the device, and a MAC (which is not a secret) only counts
// for the first contact.

// Device states.
const (
	DevPending = "pendiente"   // registered by the device, waiting for the operator
	DevEnabled = "habilitado"  // belongs to a subscriber and has its token
	DevPreset  = "preasignado" // MAC entered by the operator; the first contact from that MAC enables it
)

// Device modes, as in the contract with Argos: a TV interface or a phone/tablet interface.
const (
	ModeSTB = "stb"
	ModeApp = "app"
)

// Ways of delivering the channels, in the order the app prefers them when the operator does not choose.
var deliveries = []string{"multicast", "http-ts", "hls"}

// Device kinds the app detects (contract: tipo).
var deviceKinds = map[string]bool{"android_tv": true, "fire_tv": true, "webos": true, "tizen": true, "roku": true, "ios": true, "android_movil": true, "navegador": true, "windows": true, "otro": true}

// ErrMACInUse refuses a registration that reuses the MAC of an enabled device without its token.
var ErrMACInUse = errors.New("this MAC belongs to an enabled device")

// ErrLimit refuses a device beyond the subscriber's limit.
var ErrLimit = errors.New("the subscriber has no devices left")

// maxPending caps the devices waiting to be enabled, so a script cannot fill the table: at the cap a new one takes the
// place of another (dropPending).
const maxPending = 500

// Device is one TV, box or phone.
type Device struct {
	ID           int64           `json:"id"`
	Code         string          `json:"code"`
	MAC          string          `json:"mac,omitempty"`
	Serial       string          `json:"serial,omitempty"`
	InstallID    string          `json:"installId,omitempty"`
	Kind         string          `json:"kind"`
	Model        string          `json:"model,omitempty"`
	AppVersion   string          `json:"appVersion,omitempty"`
	Mode         string          `json:"mode"`
	State        string          `json:"state"`
	SubscriberID int64           `json:"subscriberId,omitempty"`
	Username     string          `json:"username,omitempty"`
	Subscriber   string          `json:"subscriberName,omitempty"`
	Label        string          `json:"label,omitempty"`
	Delivery     string          `json:"delivery,omitempty"`
	Fallback     string          `json:"fallback,omitempty"`
	StartChannel string          `json:"startChannel,omitempty"`
	Kids         bool            `json:"kids"`
	Tests        map[string]bool `json:"tests"`
	IP           string          `json:"ip,omitempty"`
	LastIP       string          `json:"lastIp,omitempty"`
	LastSeen     int64           `json:"lastSeen,omitempty"`
	Created      int64           `json:"created"`
	EnabledAt    int64           `json:"enabledAt,omitempty"`
	// Conflicts counts registrations that came with this device's MAC and without its token (a copy, or the box
	// reinstalled); the last one is ConflictIP at ConflictAt. They are refused until the device is deleted.
	Conflicts  int    `json:"conflicts,omitempty"`
	ConflictIP string `json:"conflictIp,omitempty"`
	ConflictAt int64  `json:"conflictAt,omitempty"`
	// Room is the room number when the device belongs to a site (a hotel); unique within the site.
	Room string `json:"room,omitempty"`
	// Link is set in the panel's list: inalambrico when the device is on a wireless link.
	Link string `json:"link,omitempty"`
	// Net is the TV's last network report (net.go), nil until it sends one.
	Net *NetReport `json:"net,omitempty"`
}

// Registration is what the app sends when it registers.
type Registration struct {
	MAC        string          `json:"mac"`
	Serial     string          `json:"serial"`
	InstallID  string          `json:"installId"`
	Kind       string          `json:"kind"`
	Model      string          `json:"model"`
	AppVersion string          `json:"appVersion"`
	Tests      map[string]bool `json:"tests"`
}

// DeviceConfig is what the operator decides for a device.
type DeviceConfig struct {
	SubscriberID int64  `json:"subscriberId"`
	Mode         string `json:"mode,omitempty"`
	Label        string `json:"label,omitempty"`
	Delivery     string `json:"delivery,omitempty"`
	Fallback     string `json:"fallback,omitempty"`
	StartChannel string `json:"startChannel,omitempty"`
	Kids         bool   `json:"kids,omitempty"`
	Room         string `json:"room,omitempty"` // sites only
}

var deviceMigration = `CREATE TABLE devices (
	id INTEGER PRIMARY KEY,
	code TEXT NOT NULL UNIQUE,
	mac TEXT NOT NULL DEFAULT '',
	serial TEXT NOT NULL DEFAULT '',
	install_id TEXT NOT NULL DEFAULT '',
	kind TEXT NOT NULL DEFAULT 'otro',
	model TEXT NOT NULL DEFAULT '',
	app_version TEXT NOT NULL DEFAULT '',
	mode TEXT NOT NULL DEFAULT 'app',
	state TEXT NOT NULL,
	subscriber_id INTEGER REFERENCES subscribers(id) ON DELETE CASCADE,
	label TEXT NOT NULL DEFAULT '',
	delivery TEXT NOT NULL DEFAULT '',
	fallback TEXT NOT NULL DEFAULT '',
	start_channel TEXT NOT NULL DEFAULT '',
	kids INTEGER NOT NULL DEFAULT 0,
	tests TEXT NOT NULL DEFAULT '{}',
	token_hash BLOB UNIQUE,
	ip TEXT NOT NULL DEFAULT '',
	last_ip TEXT NOT NULL DEFAULT '',
	last_seen INTEGER NOT NULL DEFAULT 0,
	created INTEGER NOT NULL,
	enabled_at INTEGER NOT NULL DEFAULT 0,
	conflicts INTEGER NOT NULL DEFAULT 0,
	conflict_ip TEXT NOT NULL DEFAULT '',
	conflict_at INTEGER NOT NULL DEFAULT 0
);
CREATE UNIQUE INDEX devices_mac ON devices(mac) WHERE mac <> '';
CREATE UNIQUE INDEX devices_install ON devices(install_id) WHERE install_id <> '';
CREATE INDEX devices_subscriber ON devices(subscriber_id);`

var (
	macHex    = regexp.MustCompile(`^[0-9a-f]{12}$`)
	installRE = regexp.MustCompile(`^[A-Za-z0-9_-]{8,64}$`)
)

// NormalizeMAC accepts AA:BB:CC:DD:EE:FF, aa-bb-cc-dd-ee-ff, aabb.ccdd.eeff or aabbccddeeff and writes the first form.
func NormalizeMAC(s string) (string, error) {
	h := strings.ToLower(strings.NewReplacer(":", "", "-", "", ".", "", " ", "").Replace(strings.TrimSpace(s)))
	if !macHex.MatchString(h) {
		return "", fmt.Errorf("%w: %q is not a MAC address", ErrInvalid, s)
	}
	if h == "000000000000" || h == "ffffffffffff" {
		return "", fmt.Errorf("%w: %q is not a device's MAC", ErrInvalid, s)
	}
	var b strings.Builder
	for i := 0; i < 12; i += 2 {
		if i > 0 {
			b.WriteByte(':')
		}
		b.WriteString(strings.ToUpper(h[i : i+2]))
	}
	return b.String(), nil
}

// newToken is a device token and the hash the table keeps.
func newToken() (string, []byte) {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	tok := base64.RawURLEncoding.EncodeToString(b)
	return tok, tokenHash(tok)
}

func tokenHash(tok string) []byte {
	h := sha256.Sum256([]byte(tok))
	return h[:]
}

// codeAlphabet leaves out letters and digits that read alike on a TV (0/O, 1/I/L, 5/S, 8/B).
const codeAlphabet = "ACDEFGHJKMNPQRTUVWXY234679"

// newCode is a pairing code such as ACDE-2347.
func newCode() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	out := make([]byte, 0, 9)
	for i, v := range b {
		if i == 4 {
			out = append(out, '-')
		}
		out = append(out, codeAlphabet[int(v)%len(codeAlphabet)])
	}
	return string(out)
}

// NormalizeCode reads a code typed with or without the dash, in any case.
func NormalizeCode(s string) string {
	s = strings.ToUpper(strings.NewReplacer("-", "", " ", "").Replace(strings.TrimSpace(s)))
	if len(s) != 8 {
		return ""
	}
	return s[:4] + "-" + s[4:]
}

func cleanTests(t map[string]bool) map[string]bool {
	out := map[string]bool{}
	for _, d := range deliveries {
		if v, ok := t[d]; ok {
			out[d] = v
		}
	}
	return out
}

// onlyHLS reports device kinds that can only play HLS.
func onlyHLS(kind string) bool { return kind == "ios" || kind == "roku" || kind == "navegador" }

// defaultMode is the interface a kind usually wants.
func defaultMode(kind string) string {
	if kind == "ios" || kind == "android_movil" {
		return ModeApp
	}
	return ModeSTB
}

// canDeliver reports whether a device may use a delivery: Apple and Roku only HLS, and when the device tested the
// deliveries, only one that worked.
func canDeliver(d Device, delivery string) bool {
	known := false
	for _, x := range deliveries {
		known = known || x == delivery
	}
	if !known {
		return false
	}
	if onlyHLS(d.Kind) && delivery != "hls" {
		return false
	}
	if len(d.Tests) > 0 {
		return d.Tests[delivery]
	}
	return true
}

// defaultDeliveries picks the first two deliveries the device can use. Multicast is picked only when the device
// proved it reaches it and it is not on a wireless link: an untested box starts on HTTP, which works on any network.
// accountDeliveries applies the subscriber's default deliveries to a device: each one the device can use (and no
// multicast on a wireless link); what is left is chosen automatically.
func accountDeliveries(def DeviceDefaults, d Device, wireless bool) (primary, fallback string) {
	usable := func(x string) bool { return x != "" && canDeliver(d, x) && !(x == "multicast" && wireless) }
	auto, autoFallback := defaultDeliveries(d, wireless)
	switch {
	case usable(def.Delivery) && usable(def.Fallback):
		return def.Delivery, def.Fallback
	case usable(def.Delivery):
		if auto == def.Delivery {
			return def.Delivery, autoFallback
		}
		return def.Delivery, auto
	case usable(def.Fallback):
		if auto == def.Fallback {
			return auto, autoFallback
		}
		return auto, def.Fallback
	}
	return auto, autoFallback
}

func defaultDeliveries(d Device, wireless bool) (primary, fallback string) {
	for _, x := range deliveries {
		if x == "multicast" && (!d.Tests[x] || wireless) {
			continue
		}
		if canDeliver(d, x) {
			if primary == "" {
				primary = x
			} else if fallback == "" {
				fallback = x
			}
		}
	}
	if primary == "" {
		primary = "hls"
		if !onlyHLS(d.Kind) {
			primary = "http-ts"
		}
	}
	return primary, fallback
}

const deviceCols = `d.id, d.code, d.mac, d.serial, d.install_id, d.kind, d.model, d.app_version, d.mode, d.state,
	COALESCE(d.subscriber_id, 0), COALESCE(s.username, ''), COALESCE(s.name, ''), d.label, d.delivery, d.fallback,
	d.start_channel, d.kids, d.tests, d.ip, d.last_ip, d.last_seen, d.created, d.enabled_at, d.conflicts,
	d.conflict_ip, d.conflict_at, d.room, d.net`

const deviceFrom = ` FROM devices d LEFT JOIN subscribers s ON s.id = d.subscriber_id `

func scanDevice(row interface{ Scan(...any) error }) (Device, error) {
	var d Device
	var kids int
	var tests, netJSON string
	err := row.Scan(&d.ID, &d.Code, &d.MAC, &d.Serial, &d.InstallID, &d.Kind, &d.Model, &d.AppVersion, &d.Mode, &d.State,
		&d.SubscriberID, &d.Username, &d.Subscriber, &d.Label, &d.Delivery, &d.Fallback, &d.StartChannel, &kids, &tests,
		&d.IP, &d.LastIP, &d.LastSeen, &d.Created, &d.EnabledAt, &d.Conflicts, &d.ConflictIP, &d.ConflictAt, &d.Room, &netJSON)
	if errors.Is(err, sql.ErrNoRows) {
		return d, ErrNotFound
	}
	d.Kids = kids == 1
	d.Tests = map[string]bool{}
	_ = json.Unmarshal([]byte(tests), &d.Tests)
	if netJSON != "" {
		var n NetReport
		if json.Unmarshal([]byte(netJSON), &n) == nil {
			d.Net = &n
		}
	}
	return d, err
}

// DeviceFilter narrows the list.
type DeviceFilter struct {
	State      string
	Subscriber int64
}

// Devices lists devices, waiting ones first, then by subscriber and label.
func (s *Store) Devices(f DeviceFilter) ([]Device, error) {
	q := `SELECT ` + deviceCols + deviceFrom + `WHERE 1 = 1`
	var args []any
	if f.State != "" {
		q += ` AND d.state = ?`
		args = append(args, f.State)
	}
	if f.Subscriber != 0 {
		q += ` AND d.subscriber_id = ?`
		args = append(args, f.Subscriber)
	}
	q += ` ORDER BY d.state = 'pendiente' DESC, COALESCE(s.username, ''), d.label, d.id LIMIT 5000`
	rows, err := s.db.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Device{}
	for rows.Next() {
		d, err := scanDevice(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// Device reads one device.
func (s *Store) Device(id int64) (Device, error) {
	return scanDevice(s.db.QueryRow(`SELECT `+deviceCols+deviceFrom+`WHERE d.id = ?`, id))
}

// DeviceByCode finds a device waiting with this code.
func (s *Store) DeviceByCode(code string) (Device, error) {
	return scanDevice(s.db.QueryRow(`SELECT `+deviceCols+deviceFrom+`WHERE d.code = ?`, NormalizeCode(code)))
}

// DeviceByToken finds the device a token belongs to.
func (s *Store) DeviceByToken(tok string) (Device, error) {
	if tok == "" {
		return Device{}, ErrNotFound
	}
	return scanDevice(s.db.QueryRow(`SELECT `+deviceCols+deviceFrom+`WHERE d.token_hash = ?`, tokenHash(tok)))
}

// KidsDevicesSeen counts the enabled TVs in kids mode seen since then: the photos of the kids channels are taken
// only while there are some.
func (s *Store) KidsDevicesSeen(since time.Time) (int, error) {
	var n int
	err := s.db.QueryRow(`SELECT COUNT(*) FROM devices WHERE kids = 1 AND state = ? AND last_seen >= ?`, DevEnabled, since.Unix()).Scan(&n)
	return n, err
}

// Touch records that a device was seen. Like SetAppVersion it does not go through exec: no TV shows it.
func (s *Store) Touch(id int64, ip string) {
	_, _ = s.db.Exec(`UPDATE devices SET last_seen = ?, last_ip = ? WHERE id = ?`, s.now().Unix(), clean(ip, 64), id)
}

// SetAppVersion records the app version a device reports, so the panel sees which TVs still run an older app.
func (s *Store) SetAppVersion(id int64, version string) {
	_, _ = s.db.Exec(`UPDATE devices SET app_version = ? WHERE id = ?`, clean(version, 32), id)
}

// Register records a device that contacted the server. A device already waiting gets a new token; a MAC the operator
// entered beforehand is enabled at once; the MAC of an enabled device is refused (ErrMACInUse) and the attempt noted.
// It returns the device and its token.
func (s *Store) Register(reg Registration, ip string) (Device, string, error) {
	mac := ""
	if strings.TrimSpace(reg.MAC) != "" {
		var err error
		if mac, err = NormalizeMAC(reg.MAC); err != nil {
			return Device{}, "", err
		}
	}
	install := strings.TrimSpace(reg.InstallID)
	if install != "" && !installRE.MatchString(install) {
		return Device{}, "", fmt.Errorf("%w: installId is 8-64 letters, digits, - or _", ErrInvalid)
	}
	if mac == "" && install == "" {
		return Device{}, "", fmt.Errorf("%w: a device needs its MAC or an installation id", ErrInvalid)
	}
	kind := reg.Kind
	if !deviceKinds[kind] {
		kind = "otro"
	}
	tests, _ := json.Marshal(cleanTests(reg.Tests))
	now := s.now().Unix()
	tok, hash := newToken()

	var existing Device
	var err error
	if mac != "" {
		existing, err = scanDevice(s.db.QueryRow(`SELECT `+deviceCols+deviceFrom+`WHERE d.mac = ?`, mac))
	} else {
		existing, err = scanDevice(s.db.QueryRow(`SELECT `+deviceCols+deviceFrom+`WHERE d.install_id = ?`, install))
	}
	if err != nil && !errors.Is(err, ErrNotFound) {
		return Device{}, "", err
	}
	fields := []any{clean(reg.Serial, 64), kind, clean(reg.Model, 80), clean(reg.AppVersion, 32), string(tests), clean(ip, 64), now}
	switch {
	case err == nil && existing.State == DevEnabled:
		_, _ = s.exec(`UPDATE devices SET conflicts = conflicts + 1, conflict_ip = ?, conflict_at = ? WHERE id = ?`, clean(ip, 64), now, existing.ID)
		return Device{}, "", ErrMACInUse
	case err == nil:
		state, enabledAt := existing.State, existing.EnabledAt
		if state == DevPreset {
			state, enabledAt = DevEnabled, now
		}
		_, err = s.exec(`UPDATE devices SET serial = ?, kind = ?, model = ?, app_version = ?, tests = ?, ip = ?, last_ip = ?, last_seen = ?,
			install_id = CASE WHEN install_id = '' THEN ? ELSE install_id END, token_hash = ?, state = ?, enabled_at = ? WHERE id = ?`,
			append(fields[:6:6], clean(ip, 64), now, install, hash, state, enabledAt, existing.ID)...)
		if err != nil {
			return Device{}, "", err
		}
		d, err := s.Device(existing.ID)
		if err == nil && d.State == DevEnabled && existing.State == DevPreset {
			err = s.fillDefaults(d)
			d, _ = s.Device(existing.ID)
			s.reportChange(existing, d)
		}
		return d, tok, err
	}
	var pending int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM devices WHERE state = ?`, DevPending).Scan(&pending); err != nil {
		return Device{}, "", err
	}
	if pending >= maxPending {
		if err := s.dropPending(); err != nil {
			return Device{}, "", err
		}
	}
	for try := 0; try < 5; try++ {
		res, err := s.exec(`INSERT INTO devices (code, mac, install_id, serial, kind, model, app_version, mode, state, tests, ip, last_ip,
			last_seen, created, token_hash) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			newCode(), mac, install, clean(reg.Serial, 64), kind, clean(reg.Model, 80), clean(reg.AppVersion, 32), defaultMode(kind),
			DevPending, string(tests), clean(ip, 64), clean(ip, 64), now, now, hash)
		if err != nil {
			if strings.Contains(err.Error(), "devices.code") {
				continue // the rare repeated code
			}
			return Device{}, "", err
		}
		id, _ := res.LastInsertId()
		d, err := s.Device(id)
		return d, tok, err
	}
	return Device{}, "", errors.New("could not make a pairing code")
}

// dropPending makes room among the waiting devices: out goes the one seen longest ago of the address with the most, so
// a script that registers hundreds pushes out its own and not the TV somebody is installing. A TV dropped by mistake
// registers again by itself and shows a new code.
func (s *Store) dropPending() error {
	_, err := s.db.Exec(`DELETE FROM devices WHERE id = (SELECT d.id FROM devices d
		JOIN (SELECT ip, COUNT(*) AS n FROM devices WHERE state = ? GROUP BY ip) a ON a.ip = d.ip
		WHERE d.state = ? ORDER BY a.n DESC, d.last_seen, d.id LIMIT 1)`, DevPending, DevPending)
	return err
}

// fillDefaults gives a device that was enabled without choices (preset MAC, code, password) its mode and deliveries.
func (s *Store) fillDefaults(d Device) error {
	mode, primary, fallback := d.Mode, d.Delivery, d.Fallback
	if mode == "" {
		mode = defaultMode(d.Kind)
	}
	if primary == "" || !canDeliver(d, primary) {
		sub, _ := s.Subscriber(d.SubscriberID)
		primary, fallback = defaultDeliveries(d, s.Wireless(sub, d))
	} else if fallback != "" && !canDeliver(d, fallback) {
		fallback = ""
	}
	_, err := s.exec(`UPDATE devices SET mode = ?, delivery = ?, fallback = ? WHERE id = ?`, mode, primary, fallback, d.ID)
	return err
}

// maxDevices is how many devices a subscriber may have: the package's limit, or its screens plus two.
func (s *Store) maxDevices(sub Subscriber) (int, error) {
	acc, err := s.AccessOf(sub)
	if err != nil {
		return 0, err
	}
	if sub.PackageID != 0 {
		if p, err := s.Package(sub.PackageID); err == nil && p.MaxDevices > 0 {
			return p.MaxDevices, nil
		}
	}
	if sub.Kind == KindSite {
		return maxRooms, nil // a hotel has as many TVs as rooms
	}
	return acc.Screens + 2, nil
}

// checkLimit refuses one more device for a subscriber at its limit (except the device itself).
func (s *Store) checkLimit(sub Subscriber, except int64) error {
	limit, err := s.maxDevices(sub)
	if err != nil {
		return err
	}
	var n int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM devices WHERE subscriber_id = ? AND id <> ? AND state IN (?, ?)`,
		sub.ID, except, DevEnabled, DevPreset).Scan(&n); err != nil {
		return err
	}
	if n >= limit {
		return fmt.Errorf("%w: %s already has %d of %d", ErrLimit, sub.Username, n, limit)
	}
	return nil
}

// Configure enables a waiting device for a subscriber, or changes an enabled one, with the operator's choices.
func (s *Store) Configure(id int64, c DeviceConfig) (Device, error) {
	d, err := s.Device(id)
	if err != nil {
		return d, err
	}
	sub, err := s.Subscriber(c.SubscriberID)
	if err != nil {
		return d, fmt.Errorf("%w: choose the subscriber the device belongs to", ErrInvalid)
	}
	if err := s.checkLimit(sub, d.ID); err != nil {
		return d, err
	}
	if c.Mode == "" {
		c.Mode = sub.Defaults.Mode
	}
	if c.Mode == "" {
		c.Mode = defaultMode(d.Kind)
	}
	if c.Mode != ModeSTB && c.Mode != ModeApp {
		return d, fmt.Errorf("%w: the mode is stb or app", ErrInvalid)
	}
	if c.Delivery == "" {
		c.Delivery, c.Fallback = accountDeliveries(sub.Defaults, d, s.Wireless(sub, d))
	}
	if !canDeliver(d, c.Delivery) {
		return d, fmt.Errorf("%w: the device cannot use %s (it only plays what it tested, and Apple and Roku only HLS)", ErrInvalid, c.Delivery)
	}
	if c.Fallback == c.Delivery {
		c.Fallback = ""
	}
	if c.Fallback != "" && !canDeliver(d, c.Fallback) {
		return d, fmt.Errorf("%w: the device cannot use %s as a fallback", ErrInvalid, c.Fallback)
	}
	state, enabledAt := d.State, d.EnabledAt
	if state == DevPending {
		state, enabledAt = DevEnabled, s.now().Unix()
	}
	room, err := roomOf(sub, c.Room)
	if err != nil {
		return d, err
	}
	_, err = s.exec(`UPDATE devices SET subscriber_id = ?, mode = ?, label = ?, delivery = ?, fallback = ?, start_channel = ?, kids = ?,
		state = ?, enabled_at = ?, room = ? WHERE id = ?`, sub.ID, c.Mode, clean(c.Label, 60), c.Delivery, c.Fallback, clean(c.StartChannel, 64),
		b2i(c.Kids), state, enabledAt, room, d.ID)
	if err != nil {
		return d, roomTaken(err, room)
	}
	after, err := s.Device(d.ID)
	if err == nil {
		s.reportChange(d, after)
	}
	return after, err
}

// EnableFor enables a waiting device for a subscriber with the defaults (the code typed by the subscriber, or its
// user and password typed on the device).
func (s *Store) EnableFor(id int64, sub Subscriber) (Device, error) {
	d, err := s.Device(id)
	if err != nil {
		return d, err
	}
	if d.State != DevPending {
		return d, fmt.Errorf("%w: the device is not waiting", ErrInvalid)
	}
	return s.Configure(id, DeviceConfig{SubscriberID: sub.ID})
}

// Preset enters the MAC of a box for a subscriber before it is installed: its first contact enables it.
func (s *Store) Preset(mac string, c DeviceConfig) (Device, error) {
	mac, err := NormalizeMAC(mac)
	if err != nil {
		return Device{}, err
	}
	sub, err := s.Subscriber(c.SubscriberID)
	if err != nil {
		return Device{}, fmt.Errorf("%w: choose the subscriber the box belongs to", ErrInvalid)
	}
	if err := s.checkLimit(sub, 0); err != nil {
		return Device{}, err
	}
	if c.Mode == "" {
		c.Mode = ModeSTB
	}
	if c.Mode != ModeSTB && c.Mode != ModeApp {
		return Device{}, fmt.Errorf("%w: the mode is stb or app", ErrInvalid)
	}
	room, err := roomOf(sub, c.Room)
	if err != nil {
		return Device{}, err
	}
	probe := Device{Kind: "otro"}
	for _, x := range []string{c.Delivery, c.Fallback} {
		if x != "" && !canDeliver(probe, x) {
			return Device{}, fmt.Errorf("%w: unknown delivery %q", ErrInvalid, x)
		}
	}
	for try := 0; try < 5; try++ {
		res, err := s.exec(`INSERT INTO devices (code, mac, kind, mode, state, subscriber_id, label, delivery, fallback, start_channel, kids, created, room)
			VALUES (?, ?, 'otro', ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, newCode(), mac, c.Mode, DevPreset, sub.ID, clean(c.Label, 60), c.Delivery,
			c.Fallback, clean(c.StartChannel, 64), b2i(c.Kids), s.now().Unix(), room)
		if err != nil {
			if strings.Contains(err.Error(), "devices.code") {
				continue
			}
			if room != "" && strings.Contains(err.Error(), "devices.room") {
				return Device{}, roomTaken(err, room)
			}
			if strings.Contains(err.Error(), "UNIQUE") {
				return Device{}, fmt.Errorf("%w: the MAC %s is already registered", ErrExists, mac)
			}
			return Device{}, err
		}
		id, _ := res.LastInsertId()
		return s.Device(id)
	}
	return Device{}, errors.New("could not make a code")
}

// DeleteDevice removes a device: its token stops working and its MAC is free to register again.
func (s *Store) DeleteDevice(id int64) error {
	before, _ := s.Device(id)
	res, err := s.exec(`DELETE FROM devices WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	if before.State == DevEnabled && s.deviceEvent != nil {
		s.deviceEvent(before, ActRevoked)
	}
	return nil
}

// reportChange tells deviceEvent what a change did: a device that starts working is enabled, one that keeps
// working is configured, and one that moves to another subscriber is revoked for the old one and enabled for the new.
// Devices waiting or preset are not reported: they are not working yet.
func (s *Store) reportChange(before, after Device) {
	if s.deviceEvent == nil {
		return
	}
	wasOn, isOn := before.State == DevEnabled, after.State == DevEnabled
	switch {
	case wasOn && isOn && before.SubscriberID != after.SubscriberID:
		s.deviceEvent(before, ActRevoked)
		s.deviceEvent(after, ActEnabled)
	case !wasOn && isOn:
		s.deviceEvent(after, ActEnabled)
	case wasOn && isOn:
		s.deviceEvent(after, ActConfigured)
	}
}

// DeviceCounts is the number of devices by state, for the summary.
func (s *Store) DeviceCounts() (map[string]int, error) {
	rows, err := s.db.Query(`SELECT state, COUNT(*) FROM devices GROUP BY state`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int{DevPending: 0, DevEnabled: 0, DevPreset: 0}
	for rows.Next() {
		var st string
		var n int
		if err := rows.Scan(&st, &n); err != nil {
			return nil, err
		}
		out[st] = n
	}
	return out, rows.Err()
}

// Wireless tells whether a device of sub is on a wireless link: as the subscriber says, or else by the network it
// calls from.
func (s *Store) Wireless(sub Subscriber, d Device) bool {
	switch sub.Access {
	case AccessWireless:
		return true
	case AccessFiber:
		return false
	}
	ip := d.LastIP
	if ip == "" {
		ip = d.IP
	}
	return ip != "" && s.wireless != nil && s.wireless(ip)
}
