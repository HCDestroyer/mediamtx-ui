package api

import (
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"nodo/agent/internal/astra"
	"nodo/agent/internal/audit"
	"nodo/agent/internal/module"
	"time"

	"nodo/agent/internal/auth"
)

// ---- handlers ----

func (s *Server) info(w http.ResponseWriter, _ *http.Request) {
	info := s.cfg.Info
	info.Modules, info.Off = module.Names(s.cfg.Modules), module.SwitchedOff(s.cfg.Modules)
	info.Name = s.nodeName()
	writeJSON(w, http.StatusOK, info)
}

func (s *Server) list(w http.ResponseWriter, r *http.Request) {
	views := s.mgr.List()
	if !s.seesSecrets(r, "services") {
		for i := range views {
			views[i] = hideServiceSecrets(views[i])
		}
	}
	writeJSON(w, http.StatusOK, views)
}

func (s *Server) get(w http.ResponseWriter, r *http.Request) {
	v, err := s.mgr.Get(r.PathValue("id"))
	if err != nil {
		failure(w, err)
		return
	}
	if !s.seesSecrets(r, "services") {
		v = hideServiceSecrets(v)
	}
	writeJSON(w, http.StatusOK, v)
}

func (s *Server) create(w http.ResponseWriter, r *http.Request) {
	svc, ok := decodeService(w, r)
	if !ok {
		return
	}
	if svc.ID == "" {
		svc.ID = slug(svc.Name)
	}
	v, err := s.mgr.Create(svc)
	if err != nil {
		failure(w, err)
		return
	}
	setService(r, v.Service.ID)
	writeJSON(w, http.StatusCreated, v)
}

// importAstra converts an Astra JSON export. With dryRun=1 it only reports what would happen; otherwise it
// creates the services that can run. enable=1 keeps the streams enabled in Astra enabled (off by default).
func (s *Server) importAstra(w http.ResponseWriter, r *http.Request) {
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 16<<20))
	if err != nil {
		writeError(w, http.StatusBadRequest, "could not read the file: "+err.Error())
		return
	}
	q := r.URL.Query()
	mediaCfg := s.mgr.MediaConfig()
	// What the modules create from the same file (receivers) comes first when it is imported, so inputs that point at
	// it (dvb://) are valid.
	for _, m := range s.cfg.Modules {
		if im, ok := m.(module.AstraImporter); ok {
			im.PrepareAstraServices(data, &mediaCfg)
		}
	}
	res, err := astra.Convert(data, astra.Options{
		Media: mediaCfg,
		Taken: s.mgr.Exists,
		NumberTaken: func(n int) bool {
			for _, v := range s.mgr.List() {
				if v.Service.Number == n {
					return true
				}
			}
			return false
		},
		Enable:      q.Get("enable") == "1",
		Passthrough: q.Get("passthrough") == "1",
	})
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	dry := q.Get("dryRun") == "1"
	created := 0
	if !dry {
		for i := range res.Items {
			it := &res.Items[i]
			if it.Status != astra.StatusOK || it.Service == nil {
				continue
			}
			if _, err := s.mgr.Create(*it.Service); err != nil {
				it.Status, it.Error = astra.StatusError, err.Error()
				continue
			}
			created++
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"dryRun": dry, "created": created, "items": res.Items})
}

func (s *Server) update(w http.ResponseWriter, r *http.Request) {
	svc, ok := decodeService(w, r)
	if !ok {
		return
	}
	if svc.ID != "" && svc.ID != r.PathValue("id") {
		writeError(w, http.StatusBadRequest, "the id of a service cannot change")
		return
	}
	svc.ID = r.PathValue("id")
	before, _ := s.mgr.Get(svc.ID)
	v, err := s.mgr.Update(svc)
	if err != nil {
		failure(w, err)
		return
	}
	setDetail(r, changedFields(before.Service, v.Service))
	writeJSON(w, http.StatusOK, v)
}

func (s *Server) remove(w http.ResponseWriter, r *http.Request) {
	if err := s.mgr.Delete(r.PathValue("id")); err != nil {
		failure(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) setEnabled(enabled bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		v, err := s.mgr.SetEnabled(r.PathValue("id"), enabled)
		if err != nil {
			failure(w, err)
			return
		}
		writeJSON(w, http.StatusOK, v)
	}
}

func (s *Server) switchInput(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Input *int `json:"input"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody)).Decode(&body); err != nil || body.Input == nil {
		writeError(w, http.StatusBadRequest, `body must be {"input": n} with n starting at 0`)
		return
	}
	if err := s.mgr.Switch(r.PathValue("id"), *body.Input); err != nil {
		failure(w, err)
		return
	}
	v, _ := s.mgr.Get(r.PathValue("id"))
	writeJSON(w, http.StatusOK, v)
}

// releaseInput lets the backup policy move the service again after a manual choice of input.
func (s *Server) releaseInput(w http.ResponseWriter, r *http.Request) {
	if err := s.mgr.Release(r.PathValue("id")); err != nil {
		failure(w, err)
		return
	}
	v, _ := s.mgr.Get(r.PathValue("id"))
	writeJSON(w, http.StatusOK, v)
}

// ---- accounts ----

type credentials struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

type sessionReply struct {
	Token    string `json:"token"`
	Expires  int64  `json:"expires"`
	Username string `json:"username"`
	Role     string `json:"role"`
}

func clientKey(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host // X-Forwarded-For is not trusted: anyone could forge it to dodge the limiter
}

func decodeBody(w http.ResponseWriter, r *http.Request, v any) bool {
	return decodeBodyMax(w, r, v, 1<<14)
}

func decodeBodyMax(w http.ResponseWriter, r *http.Request, v any, limit int64) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, limit))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON: "+err.Error())
		return false
	}
	return true
}

func (s *Server) accountsEnabled(w http.ResponseWriter) bool {
	if s.cfg.Accounts == nil {
		writeError(w, http.StatusNotFound, "accounts are not enabled")
		return false
	}
	return true
}

// authStatus is public: the panel uses it to decide between "set up", "log in" and "enter the token".
func (s *Server) authStatus(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"agent":    true,
		"version":  s.cfg.Info.Version,
		"accounts": s.cfg.Accounts != nil,
		"setup":    s.cfg.Accounts != nil && !s.cfg.Accounts.HasAccounts(),
	})
}

func (s *Server) newSession(w http.ResponseWriter, status int, name string, epoch int) {
	token, exp := s.cfg.Accounts.Issue(name, epoch)
	writeJSON(w, status, sessionReply{Token: token, Expires: exp.Unix(), Username: name, Role: s.cfg.Accounts.Role(name)})
}

func accountError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, auth.ErrExists):
		writeError(w, http.StatusConflict, err.Error())
	case errors.Is(err, auth.ErrWeak), errors.Is(err, auth.ErrBadUsername), errors.Is(err, auth.ErrBadRole):
		writeError(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, auth.ErrNoAccount):
		writeError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, auth.ErrLastAdmin):
		writeError(w, http.StatusConflict, err.Error())
	default:
		writeError(w, http.StatusInternalServerError, "could not save the account")
	}
}

// authSetup creates the first account. It needs the API token, so only whoever installed the agent
// (and can read the token file) can claim an empty panel.
func (s *Server) authSetup(w http.ResponseWriter, r *http.Request) {
	if !s.accountsEnabled(w) {
		return
	}
	if !s.isAPIToken(bearer(r)) {
		time.Sleep(200 * time.Millisecond)
		writeError(w, http.StatusUnauthorized, "the API token is needed to create the first account")
		return
	}
	var c credentials
	if !decodeBody(w, r, &c) {
		return
	}
	if err := s.cfg.Accounts.Create(c.Username, c.Password); err != nil {
		accountError(w, err)
		return
	}
	s.newSession(w, http.StatusCreated, c.Username, 0)
}

func (s *Server) authLogin(w http.ResponseWriter, r *http.Request) {
	if !s.accountsEnabled(w) {
		return
	}
	var c credentials
	if !decodeBody(w, r, &c) { // before taking a turn: a body sent slowly must not hold it
		return
	}
	ip := clientKey(r)
	key := auth.NetKey(ip)
	wait, leave := s.cfg.Limiter.Enter(key)
	if wait > 0 {
		tooMany(w, wait)
		return
	}
	defer leave()
	version, _ := s.cfg.Accounts.Epoch(c.Username)
	var (
		epoch     int
		challenge string
		err       error = auth.ErrBadLogin
	)
	if !s.cfg.Limiter.KnownBad(key, c.Username, c.Password, version) {
		epoch, challenge, err = s.cfg.Accounts.Login(c.Username, c.Password)
	}
	switch {
	case errors.Is(err, auth.ErrNeeds2FA):
		// The password was right: the limiter is not charged, but the code will be.
		writeJSON(w, http.StatusOK, map[string]any{"needs2fa": true, "challenge": challenge})
		return
	case errors.Is(err, auth.ErrDisabled):
		s.cfg.Audit.Add(audit.Entry{Kind: audit.KindAuth, Level: "warn", Actor: c.Username, IP: ip, Action: "auth.login.failed", Message: "login of a disabled account"})
		writeError(w, http.StatusForbidden, err.Error())
		return
	case err != nil:
		s.cfg.Limiter.FailAt(key, c.Username, c.Password, version)
		s.cfg.Audit.Add(audit.Entry{Kind: audit.KindAuth, Level: "warn", Actor: c.Username, IP: ip, Action: "auth.login.failed", Message: "failed login"})
		writeError(w, http.StatusUnauthorized, "wrong username or password")
		return
	}
	s.cfg.Limiter.SucceedAs(key, c.Username)
	s.cfg.Audit.Add(audit.Entry{Kind: audit.KindAuth, Actor: c.Username, IP: ip, Action: "auth.login", Message: "login"})
	s.newSession(w, http.StatusOK, c.Username, epoch)
}

// authPassword changes the password of the logged-in account; it needs a session, not the API token.
func (s *Server) authPassword(w http.ResponseWriter, r *http.Request) {
	if !s.accountsEnabled(w) {
		return
	}
	user, ok := s.sessionUser(bearer(r))
	if !ok {
		writeError(w, http.StatusUnauthorized, "log in first")
		return
	}
	var body struct {
		Current string `json:"current"`
		New     string `json:"new"`
	}
	if !decodeBody(w, r, &body) {
		return
	}
	g, ok := s.limited(w, r, user)
	if !ok {
		return
	}
	defer g.leave()
	if _, err := s.cfg.Accounts.Verify(user, body.Current); err != nil {
		g.fail()
		writeError(w, http.StatusUnauthorized, "the current password is not correct")
		return
	}
	if err := s.cfg.Accounts.Set(user, body.New); err != nil {
		accountError(w, err)
		return
	}
	s.record(r, user, "auth.password", "password changed", "info")
	epoch, _ := s.cfg.Accounts.Epoch(user)
	s.newSession(w, http.StatusOK, user, epoch)
}
