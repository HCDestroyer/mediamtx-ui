package restream

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"nodo/agent/internal/httpx"
	"nodo/agent/internal/module"
	"nodo/agent/internal/svclicense"
)

// Receiving a stream by several network links at once needs a license of the Nodo service, checked every day. It never
// cuts anything: without one a stream comes in by a single link, and one that already uses several keeps them.

const (
	licenseFile  = "bonding-license.json"
	licenseEvery = 24 * time.Hour
)

// Modes of the license.
const (
	modeNone   = "none"
	modeActive = "active" // it holds until Until
	modeLapsed = "lapsed" // there is a key, and it does not hold now
)

// BondingPlan is what a license allows: how many streams by several links at once; 0 is no limit.
type BondingPlan struct {
	Streams int `json:"streams"`
}

// license is what is kept of it, readable only by the agent.
type license struct {
	Key     string       `json:"key,omitempty"`
	Plan    *BondingPlan `json:"plan,omitempty"`
	Until   int64        `json:"until,omitempty"`
	Checked int64        `json:"checked,omitempty"` // last signed answer
	Code    string       `json:"code,omitempty"`    // the service's refusal
	Message string       `json:"message,omitempty"`
	Error   string       `json:"error,omitempty"` // why the last check got no answer
}

type licensing struct {
	mu  sync.Mutex
	lic license
}

func (l license) mode() string {
	switch {
	case l.Key == "":
		return modeNone
	case l.Plan != nil && l.Code == "" && l.Until > time.Now().Unix():
		return modeActive
	}
	return modeLapsed
}

// limit is how many streams may start using several links; less than 0 is no limit.
func (l *licensing) limit() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	switch {
	case l.lic.mode() != modeActive:
		return 0
	case l.lic.Plan.Streams == 0:
		return -1
	}
	return l.lic.Plan.Streams
}

func (m *Module) loadLicense() {
	b, err := os.ReadFile(filepath.Join(m.dir, licenseFile))
	if err != nil {
		return
	}
	if err := json.Unmarshal(b, &m.lic.lic); err != nil {
		m.log.Warn("bad bonding license file", "error", err)
	}
}

// keepLicense changes the license and writes it.
func (m *Module) keepLicense(edit func(l *license)) {
	m.lic.mu.Lock()
	defer m.lic.mu.Unlock()
	edit(&m.lic.lic)
	b, _ := json.MarshalIndent(m.lic.lic, "", "  ")
	if err := writeFile(filepath.Join(m.dir, licenseFile), b); err != nil {
		m.log.Warn("could not save the bonding license", "error", err)
	}
}

// checkLicense asks the service and keeps the answer. Without a signed one the last holds.
func (m *Module) checkLicense(ctx context.Context) {
	m.lic.mu.Lock()
	key := m.lic.lic.Key
	m.lic.mu.Unlock()
	if key == "" {
		return
	}
	var a struct {
		Allowed bool         `json:"allowed"`
		Until   int64        `json:"until"`
		Plan    *BondingPlan `json:"plan"`
		Code    string       `json:"code"`
		Message string       `json:"message"`
	}
	n, _ := m.gate.Use()
	err := svclicense.Ask(ctx, m.dir, "/api/v1/bonding/check", key, map[string]any{"bonding": map[string]int{"streams": n}}, &a)
	m.keepLicense(func(l *license) {
		switch {
		case l.Key != key: // changed while asking
		case err != nil:
			l.Error = err.Error()
			m.log.Warn("bonding license not checked", "error", err)
		case a.Allowed && a.Plan != nil:
			*l = license{Key: key, Plan: a.Plan, Until: a.Until, Checked: time.Now().Unix()}
		default:
			l.Checked, l.Error, l.Code, l.Message = time.Now().Unix(), "", cmp.Or(a.Code, "sin_enlaces"), a.Message
			m.log.Warn("bonding license refused", "code", l.Code)
		}
	})
}

func (m *Module) runLicense() {
	t := time.NewTimer(3 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-m.ctx.Done():
			return
		case <-t.C:
		}
		m.checkLicense(m.ctx)
		t.Reset(licenseEvery)
	}
}

type licenseView struct {
	Mode    string       `json:"mode"`
	Hint    string       `json:"hint,omitempty"` // the key's last 4 characters
	Plan    *BondingPlan `json:"plan,omitempty"`
	Until   int64        `json:"until,omitempty"`
	Checked int64        `json:"checked,omitempty"`
	Code    string       `json:"code,omitempty"`
	Message string       `json:"message,omitempty"`
	Error   string       `json:"error,omitempty"`
	// CanCheck says whether this build knows the Nodo service.
	CanCheck bool `json:"canCheck"`
	Used     int  `json:"used"`
	// Refused is when a stream was last kept to one link, in unix seconds.
	Refused int64 `json:"refused,omitempty"`
}

func (m *Module) licenseView() licenseView {
	used, refused := m.gate.Use()
	m.lic.mu.Lock()
	defer m.lic.mu.Unlock()
	l := m.lic.lic
	v := licenseView{Mode: l.mode(), Plan: l.Plan, Until: l.Until, Checked: l.Checked, Code: l.Code, Message: l.Message, Error: l.Error,
		CanCheck: svclicense.Ready(), Used: used}
	if !refused.IsZero() {
		v.Refused = refused.Unix()
	}
	if len(l.Key) >= 4 {
		v.Hint = l.Key[len(l.Key)-4:]
	}
	return v
}

func (m *Module) licenseRoutes(r module.Router, base string) {
	show := func(w http.ResponseWriter) { httpx.WriteJSON(w, http.StatusOK, m.licenseView()) }
	r.Mux.HandleFunc("GET "+base+"/license", r.Operator(func(w http.ResponseWriter, _ *http.Request) { show(w) }))
	r.Mux.HandleFunc("PUT "+base+"/license", r.Admin(func(w http.ResponseWriter, q *http.Request) {
		var in struct {
			Key string `json:"key"`
		}
		if !httpx.DecodeBodyMax(w, q, &in, 4<<10) {
			return
		}
		key := strings.TrimSpace(in.Key)
		if len(key) < 8 || len(key) > 200 || strings.ContainsAny(key, " \t\r\n") {
			fail(w, errors.Join(ErrInvalid, errors.New("the license is the key the Nodo service gave, without spaces")))
			return
		}
		m.keepLicense(func(l *license) {
			if l.Key != key {
				*l = license{Key: key}
			}
		})
		m.checkLicense(q.Context())
		show(w)
	}))
	r.Mux.HandleFunc("DELETE "+base+"/license", r.Admin(func(w http.ResponseWriter, _ *http.Request) {
		m.keepLicense(func(l *license) { *l = license{} })
		show(w)
	}))
	r.Mux.HandleFunc("POST "+base+"/license/check", r.Admin(func(w http.ResponseWriter, q *http.Request) {
		m.checkLicense(q.Context())
		show(w)
	}))
}
