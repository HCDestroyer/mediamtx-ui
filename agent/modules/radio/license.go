package radio

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"nodo/agent/internal/httpx"
	"nodo/agent/internal/module"
)

// The radio license comes from the Nodo service (modules/nodosvc), like the relay authorizations of Nodo TV: a daily
// check with a signed answer (Ed25519, the request's nonce, the clocks within 10 minutes) gives the plan's limits
// (stations, simultaneous listeners, transcoded outputs) and how long they hold without a new answer.
//
// Without a license the edition runs as a demo with small limits. A license that lapses (expired, suspended, or no
// answer past its date) never takes a station off the air: what runs keeps running with the last plan, and only new
// stations and outputs wait for the license.
//
// The service's address and public key are set when a release is built (-X nodo/agent/modules/radio.serviceURL=…,
// serviceKey=…, as for modules/iptv). A build without them runs as a demo.
var (
	serviceURL  = ""
	serviceKey  = "" // base64 of the service's Ed25519 public key
	nodoVersion = "dev"
)

const (
	licenseFile     = "radio-license.json"
	nodoIDFile      = "nodo-id" // shared with modules/iptv: one id per Nodo
	serviceSkew     = 10 * time.Minute
	licenseInterval = 24 * time.Hour
)

var serviceClient = &http.Client{Timeout: 10 * time.Second}

// Plan is what a license allows; 0 is no limit.
type Plan struct {
	Stations  int `json:"stations"`
	Listeners int `json:"listeners"`
	Outputs   int `json:"outputs"`
}

// demoPlan is what the edition allows without a license: enough to try it with a real booth.
var demoPlan = Plan{Stations: 1, Listeners: 10, Outputs: 1}

// license is what is kept of the radio license (radio-license.json, readable only by the agent).
type license struct {
	Key string `json:"key,omitempty"`
	// Plan and Until are the last signed answer that allowed the radio.
	Plan    *Plan  `json:"plan,omitempty"`
	Until   int64  `json:"until,omitempty"`
	Checked int64  `json:"checked,omitempty"` // last signed answer
	Code    string `json:"code,omitempty"`    // the service's refusal
	Message string `json:"message,omitempty"`
	Error   string `json:"error,omitempty"` // why the last check got no answer
}

// Modes of the license.
const (
	modeDemo   = "demo"   // no license
	modeActive = "active" // a plan holds until Until
	modeLapsed = "lapsed" // a license that does not hold now: nothing new until it does
)

// licenseState is the license and the listeners' peak since the last check, guarded by its own lock: the
// listeners' path takes it without the module's.
type licenseState struct {
	mu   sync.Mutex
	lic  license
	peak int64
	now  func() time.Time
}

func (l *licenseState) mode() string {
	switch {
	case l.lic.Key == "":
		return modeDemo
	case l.lic.Plan != nil && l.lic.Code == "" && l.lic.Until > l.now().Unix():
		return modeActive
	default:
		return modeLapsed
	}
}

// limits are the limits that apply now: the plan while it holds, the last plan while lapsed, the demo otherwise.
func (l *licenseState) limits() (Plan, string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	mode := l.mode()
	if mode != modeDemo && l.lic.Plan != nil {
		return *l.lic.Plan, mode
	}
	return demoPlan, mode
}

func (l *licenseState) listened(now int64) {
	l.mu.Lock()
	l.peak = max(l.peak, now)
	l.mu.Unlock()
}

// ErrLicense is something the radio license does not allow now.
var ErrLicense = errors.New("license")

func (m *Module) loadLicense() {
	m.lic.now = time.Now
	if b, err := os.ReadFile(filepath.Join(m.dir, licenseFile)); err == nil {
		if err := json.Unmarshal(b, &m.lic.lic); err != nil {
			m.log.Warn("bad radio license file", "error", err)
		}
	}
}

func (m *Module) saveLicenseLocked() {
	b, _ := json.MarshalIndent(m.lic.lic, "", "  ")
	p := filepath.Join(m.dir, licenseFile)
	if err := os.WriteFile(p+".tmp", b, 0o600); err == nil {
		err = os.Rename(p+".tmp", p)
		if err != nil {
			m.log.Warn("could not save the radio license", "error", err)
		}
	}
}

// allowStationLocked says whether one more station fits the license.
func (m *Module) allowStationLocked() error {
	p, mode := m.lic.limits()
	if mode == modeLapsed {
		return fmt.Errorf("%w: the radio license is not active, so no new stations can be made until it is", ErrLicense)
	}
	if p.Stations > 0 && len(m.st.Stations) >= p.Stations {
		return fmt.Errorf("%w: the radio license allows %d stations", ErrLicense, p.Stations)
	}
	return nil
}

// allowOutputsLocked says whether a station's new outputs fit the license. Outputs that already run stay, even over
// a smaller plan: only more of them wait.
func (m *Module) allowOutputsLocked(s Station) error {
	count := func(list []Station) int {
		n := 0
		for _, st := range list {
			if st.ID == s.ID {
				continue
			}
			n += enabledOutputs(st)
		}
		return n
	}
	before := count(m.st.Stations)
	if _, old := m.stationLocked(s.ID); old != nil {
		before += enabledOutputs(*old)
	}
	after := count(m.st.Stations) + enabledOutputs(s)
	if after <= before {
		return nil
	}
	p, mode := m.lic.limits()
	if mode == modeLapsed {
		return fmt.Errorf("%w: the radio license is not active, so no new outputs can be added until it is", ErrLicense)
	}
	if p.Outputs > 0 && after > p.Outputs {
		return fmt.Errorf("%w: the radio license allows %d outputs in all", ErrLicense, p.Outputs)
	}
	return nil
}

func enabledOutputs(s Station) int {
	n := 0
	if s.Disabled {
		return 0
	}
	for _, o := range s.Outputs {
		if !o.Disabled {
			n++
		}
	}
	return n
}

// ---- the service ----

type radioUse struct {
	Stations  int   `json:"stations"`
	Listeners int64 `json:"listeners"` // peak since the last check
}

type licenseRequest struct {
	Nodo    string    `json:"nodo"`
	Version string    `json:"version"`
	Nonce   string    `json:"nonce"`
	Time    int64     `json:"time"`
	Radio   *radioUse `json:"radio"`
}

type licenseAnswer struct {
	Nodo    string `json:"nodo"`
	Nonce   string `json:"nonce"`
	Time    int64  `json:"time"`
	Allowed bool   `json:"allowed"`
	Until   int64  `json:"until"`
	Plan    *Plan  `json:"plan"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

func randomHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func (m *Module) nodoID() string {
	p := filepath.Join(m.dir, nodoIDFile)
	if b, err := os.ReadFile(p); err == nil && len(strings.TrimSpace(string(b))) >= 16 {
		return strings.TrimSpace(string(b))
	}
	id := randomHex(16)
	_ = os.WriteFile(p, []byte(id+"\n"), 0o600)
	return id
}

// canAsk says whether this build knows the Nodo service.
func canAsk() bool {
	key, err := base64.StdEncoding.DecodeString(serviceKey)
	return serviceURL != "" && err == nil && len(key) == ed25519.PublicKeySize
}

// askService sends the daily check and returns the answer once its signature, nonce, Nodo and time check out.
func (m *Module) askService(ctx context.Context, key string, use radioUse) (licenseAnswer, error) {
	var a licenseAnswer
	pub, _ := base64.StdEncoding.DecodeString(serviceKey)
	if !canAsk() {
		return a, errors.New("this Nodo build cannot ask the Nodo service")
	}
	req := licenseRequest{Nodo: m.nodoID(), Version: nodoVersion, Nonce: randomHex(16), Time: time.Now().Unix(), Radio: &use}
	body, _ := json.Marshal(req)
	hr, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(serviceURL, "/")+"/api/v1/radio/check", bytes.NewReader(body))
	if err != nil {
		return a, err
	}
	hr.Header.Set("Content-Type", "application/json")
	hr.Header.Set("Authorization", "Bearer "+key)
	resp, err := serviceClient.Do(hr)
	if err != nil {
		return a, errors.New("the Nodo service did not answer")
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	switch {
	case err != nil:
		return a, errors.New("the Nodo service did not answer")
	case resp.StatusCode == http.StatusUnauthorized:
		// Not signed, so it cannot take a plan away; it is shown so the operator checks the key.
		return a, errors.New("the Nodo service does not know this license")
	case resp.StatusCode != http.StatusOK:
		return a, fmt.Errorf("the Nodo service answered %d", resp.StatusCode)
	}
	sig, err := base64.StdEncoding.DecodeString(resp.Header.Get("X-Nodo-Firma"))
	if err != nil || !ed25519.Verify(ed25519.PublicKey(pub), raw, sig) {
		return a, errors.New("the answer is not signed by the Nodo service")
	}
	if json.Unmarshal(raw, &a) != nil || a.Nodo != req.Nodo || a.Nonce != req.Nonce {
		return a, errors.New("the answer does not belong to this request")
	}
	if d := time.Since(time.Unix(a.Time, 0)); d > serviceSkew || d < -serviceSkew {
		return a, errors.New("the clocks of this Nodo and the service differ by more than 10 minutes")
	}
	return a, nil
}

// checkLicense asks the service about the license and keeps the answer. Without a signed answer the last one holds.
func (m *Module) checkLicense(ctx context.Context) {
	m.lic.mu.Lock()
	key, peak := m.lic.lic.Key, m.lic.peak
	m.lic.mu.Unlock()
	if key == "" {
		return
	}
	m.mu.Lock()
	use := radioUse{Stations: len(m.st.Stations), Listeners: max(peak, m.srvLive())}
	m.mu.Unlock()
	a, err := m.askService(ctx, key, use)

	m.lic.mu.Lock()
	defer m.lic.mu.Unlock()
	if m.lic.lic.Key != key { // changed while asking
		return
	}
	if err != nil {
		m.lic.lic.Error = err.Error()
		m.log.Warn("radio license not checked", "error", err)
	} else {
		m.lic.peak = 0
		l := &m.lic.lic
		l.Checked, l.Error, l.Code, l.Message = time.Now().Unix(), "", a.Code, a.Message
		if a.Allowed && a.Plan != nil {
			p := *a.Plan
			l.Plan, l.Until = &p, a.Until
			m.log.Info("radio license checked", "until", time.Unix(a.Until, 0).Format(time.DateOnly))
		} else {
			if l.Code == "" {
				l.Code = "sin_radio"
			}
			m.log.Warn("radio license refused", "code", l.Code)
		}
	}
	m.saveLicenseLocked()
}

// srvLive is how many listeners are connected now; the caller holds m.mu.
func (m *Module) srvLive() int64 {
	if m.srv == nil {
		return 0
	}
	return m.srv.live.Load()
}

// runLicense checks the license a few seconds after the start and then every day.
func (m *Module) runLicense(ctx context.Context) {
	t := time.NewTimer(3 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		m.checkLicense(ctx)
		t.Reset(licenseInterval)
	}
}

// ---- API ----

type licenseView struct {
	Mode    string `json:"mode"`
	Hint    string `json:"hint,omitempty"` // the key's last 4 characters
	Plan    *Plan  `json:"plan,omitempty"`
	Limits  Plan   `json:"limits"` // what applies now
	Demo    Plan   `json:"demo"`
	Until   int64  `json:"until,omitempty"`
	Checked int64  `json:"checked,omitempty"`
	Code    string `json:"code,omitempty"`
	Message string `json:"message,omitempty"`
	Error   string `json:"error,omitempty"`
	// CanCheck says whether this build knows the Nodo service.
	CanCheck bool `json:"canCheck"`
	Used     Plan `json:"used"`
}

func (m *Module) licenseRoutes(r module.Router, base string) {
	r.Mux.HandleFunc("GET "+base+"/license", r.Operator(m.getLicense))
	r.Mux.HandleFunc("PUT "+base+"/license", r.Admin(m.putLicense))
	r.Mux.HandleFunc("DELETE "+base+"/license", r.Admin(m.deleteLicense))
	r.Mux.HandleFunc("POST "+base+"/license/check", r.Admin(m.recheckLicense))
}

func (m *Module) licenseView() licenseView {
	m.mu.Lock()
	used := Plan{Stations: len(m.st.Stations), Listeners: int(m.srvLive())}
	for _, s := range m.st.Stations {
		used.Outputs += enabledOutputs(s)
	}
	m.mu.Unlock()
	limits, mode := m.lic.limits()
	m.lic.mu.Lock()
	defer m.lic.mu.Unlock()
	l := m.lic.lic
	v := licenseView{Mode: mode, Plan: l.Plan, Limits: limits, Demo: demoPlan, Until: l.Until, Checked: l.Checked, Code: l.Code,
		Message: l.Message, Error: l.Error, CanCheck: canAsk(), Used: used}
	if len(l.Key) >= 4 {
		v.Hint = l.Key[len(l.Key)-4:]
	}
	return v
}

func (m *Module) getLicense(w http.ResponseWriter, _ *http.Request) {
	httpx.WriteJSON(w, http.StatusOK, m.licenseView())
}

// putLicense keeps a new license key and asks the service about it at once.
func (m *Module) putLicense(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Key string `json:"key"`
	}
	if !httpx.DecodeBodyMax(w, r, &in, 4<<10) {
		return
	}
	key := strings.TrimSpace(in.Key)
	if len(key) < 8 || len(key) > 200 || strings.ContainsAny(key, " \t\r\n") {
		fail(w, fmt.Errorf("%w: the license is the key the Nodo service gave, without spaces", ErrInvalid))
		return
	}
	m.lic.mu.Lock()
	if m.lic.lic.Key != key {
		// A new key starts with no plan: it gets one from the service's answer.
		m.lic.lic = license{Key: key}
		m.lic.peak = 0
	}
	m.saveLicenseLocked()
	m.lic.mu.Unlock()
	m.checkLicense(r.Context())
	httpx.WriteJSON(w, http.StatusOK, m.licenseView())
}

// deleteLicense goes back to the demo.
func (m *Module) deleteLicense(w http.ResponseWriter, _ *http.Request) {
	m.lic.mu.Lock()
	m.lic.lic = license{}
	m.saveLicenseLocked()
	m.lic.mu.Unlock()
	httpx.WriteJSON(w, http.StatusOK, m.licenseView())
}

func (m *Module) recheckLicense(w http.ResponseWriter, r *http.Request) {
	m.checkLicense(r.Context())
	httpx.WriteJSON(w, http.StatusOK, m.licenseView())
}
