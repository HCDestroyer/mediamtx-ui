package api

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"nodo/agent/internal/audit"
	"nodo/agent/internal/auth"
)

func (s *Server) accountRoutes() {
	m := s.mux
	m.HandleFunc("POST /api/v1/auth/login/2fa", s.authLogin2FA)
	m.HandleFunc("POST /api/v1/auth/logout", s.authLogout)
	m.HandleFunc("POST /api/v1/auth/confirm", s.authConfirm)
	m.HandleFunc("POST /api/v1/auth/logout-all", s.authLogoutAll)
	m.HandleFunc("GET /api/v1/auth/me", s.authMe)
	m.HandleFunc("POST /api/v1/auth/2fa/setup", s.twoFactorSetup)
	m.HandleFunc("POST /api/v1/auth/2fa/enable", s.twoFactorEnable)
	m.HandleFunc("POST /api/v1/auth/2fa/disable", s.twoFactorDisable)
	m.HandleFunc("POST /api/v1/auth/2fa/recovery", s.twoFactorRecovery)
	m.HandleFunc("GET /api/v1/auth/users", s.admin(s.usersList))
	m.HandleFunc("POST /api/v1/auth/users", s.admin(s.usersAdd))
	m.HandleFunc("PUT /api/v1/auth/users/{name}", s.admin(s.usersUpdate))
	m.HandleFunc("DELETE /api/v1/auth/users/{name}", s.admin(s.usersRemove))
	m.HandleFunc("POST /api/v1/auth/users/{name}/password", s.admin(s.usersPassword))
	m.HandleFunc("POST /api/v1/auth/users/{name}/2fa/reset", s.admin(s.usersReset2FA))
	m.HandleFunc("GET /api/v1/auth/roles", s.admin(s.rolesList))
	m.HandleFunc("POST /api/v1/auth/roles", s.admin(s.rolesPut))
	m.HandleFunc("PUT /api/v1/auth/roles/{id}", s.admin(s.rolesPut))
	m.HandleFunc("DELETE /api/v1/auth/roles/{id}", s.admin(s.rolesRemove))
}

// me returns the account of a session token. The API token has no account: it gets a 404 so the panel knows
// there is no profile to show.
func (s *Server) me(w http.ResponseWriter, r *http.Request) (string, bool) {
	if !s.accountsEnabled(w) {
		return "", false
	}
	user, ok := s.sessionUser(bearer(r))
	if !ok {
		time.Sleep(200 * time.Millisecond)
		writeError(w, http.StatusUnauthorized, "log in first")
		return "", false
	}
	return user, true
}

func (s *Server) record(r *http.Request, user, action, msg string, level string) {
	s.cfg.Audit.Add(audit.Entry{Kind: audit.KindAuth, Level: level, Actor: user, IP: clientKey(r), Action: action, Message: msg})
}

func (s *Server) authLogin2FA(w http.ResponseWriter, r *http.Request) {
	if !s.accountsEnabled(w) {
		return
	}
	var body struct {
		Challenge string `json:"challenge"`
		Code      string `json:"code"`
	}
	if !decodeBody(w, r, &body) {
		return
	}
	who := s.cfg.Accounts.ChallengeUser(body.Challenge)
	g, ok := s.limited(w, r, who)
	if !ok {
		return
	}
	defer g.leave()
	name, epoch, err := s.cfg.Accounts.Login2FA(body.Challenge, body.Code)
	switch {
	case errors.Is(err, auth.ErrBadChalleng):
		writeError(w, http.StatusUnauthorized, err.Error())
		return
	case err != nil:
		g.fail()
		s.record(r, who, "auth.login.failed", "wrong verification code", "warn")
		writeError(w, http.StatusUnauthorized, err.Error())
		return
	}
	g.succeed()
	s.record(r, name, "auth.login", "login with a verification code", "info")
	s.newSession(w, http.StatusOK, name, epoch)
}

func (s *Server) authLogout(w http.ResponseWriter, r *http.Request) {
	if !s.accountsEnabled(w) {
		return
	}
	token := bearer(r)
	if user, ok := s.sessionUser(token); ok {
		s.cfg.Accounts.Revoke(token)
		s.record(r, user, "auth.logout", "logout", "info")
	}
	w.WriteHeader(http.StatusNoContent) // logging out twice is not an error
}

func (s *Server) authLogoutAll(w http.ResponseWriter, r *http.Request) {
	user, ok := s.me(w, r)
	if !ok {
		return
	}
	if err := s.cfg.Accounts.EndSessions(user); err != nil {
		accountError(w, err)
		return
	}
	s.record(r, user, "auth.logout-all", "all sessions ended", "info")
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) authMe(w http.ResponseWriter, r *http.Request) {
	user, ok := s.me(w, r)
	if !ok {
		return
	}
	u, found := s.cfg.Accounts.Get(user)
	if !found {
		writeError(w, http.StatusNotFound, "account not found")
		return
	}
	// A custom role travels with its name and areas: the panel shows only the entries it opens.
	if strings.HasPrefix(u.Role, auth.CustomPrefix) {
		if role, ok := s.cfg.Accounts.CustomRoleOf(u.Role); ok {
			writeJSON(w, http.StatusOK, struct {
				auth.User
				RoleName string            `json:"roleName"`
				Areas    map[string]string `json:"areas"`
			}{u, role.Name, role.Areas})
			return
		}
	}
	writeJSON(w, http.StatusOK, u)
}

func (s *Server) twoFactorSetup(w http.ResponseWriter, r *http.Request) {
	user, ok := s.me(w, r)
	if !ok {
		return
	}
	secret, uri, err := s.cfg.Accounts.SetupTOTP(user, "Nodo")
	if err != nil {
		twoFactorError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"secret": secret, "uri": uri})
}

func (s *Server) twoFactorEnable(w http.ResponseWriter, r *http.Request) {
	user, ok := s.me(w, r)
	if !ok {
		return
	}
	g, ok := s.limited(w, r, user)
	if !ok {
		return
	}
	defer g.leave()
	var body struct {
		Code string `json:"code"`
	}
	if !decodeBody(w, r, &body) {
		return
	}
	codes, err := s.cfg.Accounts.EnableTOTP(user, body.Code)
	if err != nil {
		if errors.Is(err, auth.ErrBad2FA) {
			g.fail()
		}
		twoFactorError(w, err)
		return
	}
	s.record(r, user, "auth.2fa.enable", "two-factor turned on", "info")
	// Turning it on ends the other sessions; this one continues with a fresh token.
	s.cfg.Accounts.Revoke(bearer(r))
	epoch, _ := s.cfg.Accounts.Epoch(user)
	token, exp := s.cfg.Accounts.Issue(user, epoch)
	writeJSON(w, http.StatusOK, map[string]any{"recoveryCodes": codes, "token": token, "expires": exp.Unix(), "username": user})
}

type passwordCode struct {
	Password string `json:"password"`
	Code     string `json:"code"`
}

func (s *Server) twoFactorDisable(w http.ResponseWriter, r *http.Request) {
	user, ok := s.me(w, r)
	if !ok {
		return
	}
	g, ok := s.limited(w, r, user)
	if !ok {
		return
	}
	defer g.leave()
	var body passwordCode
	if !decodeBody(w, r, &body) {
		return
	}
	if err := s.cfg.Accounts.DisableTOTP(user, body.Password, body.Code); err != nil {
		if errors.Is(err, auth.ErrBad2FA) || errors.Is(err, auth.ErrBadLogin) {
			g.fail()
		}
		twoFactorError(w, err)
		return
	}
	s.record(r, user, "auth.2fa.disable", "two-factor turned off", "warn")
	s.cfg.Accounts.Revoke(bearer(r))
	epoch, _ := s.cfg.Accounts.Epoch(user)
	token, exp := s.cfg.Accounts.Issue(user, epoch)
	writeJSON(w, http.StatusOK, map[string]any{"token": token, "expires": exp.Unix(), "username": user})
}

func (s *Server) twoFactorRecovery(w http.ResponseWriter, r *http.Request) {
	user, ok := s.me(w, r)
	if !ok {
		return
	}
	g, ok := s.limited(w, r, user)
	if !ok {
		return
	}
	defer g.leave()
	var body passwordCode
	if !decodeBody(w, r, &body) {
		return
	}
	codes, err := s.cfg.Accounts.NewRecoveryCodes(user, body.Password, body.Code)
	if err != nil {
		if errors.Is(err, auth.ErrBad2FA) || errors.Is(err, auth.ErrBadLogin) {
			g.fail()
		}
		twoFactorError(w, err)
		return
	}
	s.record(r, user, "auth.2fa.recovery", "recovery codes replaced", "info")
	writeJSON(w, http.StatusOK, map[string]any{"recoveryCodes": codes})
}

func twoFactorError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, auth.ErrBad2FA), errors.Is(err, auth.ErrBadLogin):
		writeError(w, http.StatusUnauthorized, err.Error())
	case errors.Is(err, auth.ErrAlready2FA):
		writeError(w, http.StatusConflict, err.Error())
	case errors.Is(err, auth.ErrNo2FA):
		writeError(w, http.StatusBadRequest, err.Error())
	default:
		accountError(w, err)
	}
}

// ---- user management (administrators) ----

func (s *Server) usersList(w http.ResponseWriter, _ *http.Request) {
	if !s.accountsEnabled(w) {
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"users": s.cfg.Accounts.Users()})
}

func (s *Server) usersAdd(w http.ResponseWriter, r *http.Request) {
	if !s.accountsEnabled(w) {
		return
	}
	var body struct {
		Name     string `json:"name"`
		Password string `json:"password"`
		Role     string `json:"role"`
		// The acting administrator's own password: needed to create another administrator.
		ConfirmPassword string `json:"confirmPassword"`
	}
	if !decodeBody(w, r, &body) {
		return
	}
	if body.Role == auth.RoleAdmin && !s.approved(w, r, body.ConfirmPassword) {
		return
	}
	if err := s.cfg.Accounts.Add(body.Name, body.Password, body.Role); err != nil {
		accountError(w, err)
		return
	}
	u, _ := s.cfg.Accounts.Get(body.Name)
	writeJSON(w, http.StatusCreated, u)
}

func (s *Server) usersUpdate(w http.ResponseWriter, r *http.Request) {
	if !s.accountsEnabled(w) {
		return
	}
	var body struct {
		Role     *string `json:"role"`
		Disabled *bool   `json:"disabled"`
		// The acting administrator's own password: a role change is approved with it.
		ConfirmPassword string `json:"confirmPassword"`
	}
	if !decodeBody(w, r, &body) {
		return
	}
	name := r.PathValue("name")
	self, _, _ := s.principal(r)
	if self == name && body.Disabled != nil && *body.Disabled {
		writeError(w, http.StatusBadRequest, "you cannot disable your own account")
		return
	}
	if body.Role != nil {
		current, found := s.cfg.Accounts.Get(name)
		if !found {
			accountError(w, auth.ErrNoAccount)
			return
		}
		if *body.Role != current.Role {
			if self == name {
				writeError(w, http.StatusBadRequest, "you cannot change your own role")
				return
			}
			if !s.cfg.Accounts.CanAssign(*body.Role) {
				accountError(w, auth.ErrBadRole)
				return
			}
			if !s.approved(w, r, body.ConfirmPassword) {
				return
			}
		}
	}
	if err := s.cfg.Accounts.Update(name, body.Role, body.Disabled); err != nil {
		accountError(w, err)
		return
	}
	u, _ := s.cfg.Accounts.Get(name)
	writeJSON(w, http.StatusOK, u)
}

// approved checks the acting administrator's own password before a change of privileges (a role, a new
// administrator). The API token, which has no password and is already an administrator, needs none.
func (s *Server) approved(w http.ResponseWriter, r *http.Request, password string) bool {
	self, _, _ := s.principal(r)
	if self == "api-token" {
		return true
	}
	if password == "" {
		return s.confirmed(w, r)
	}
	g, ok := s.limited(w, r, self)
	if !ok {
		return false
	}
	defer g.leave()
	if _, err := s.cfg.Accounts.Verify(self, password); err != nil {
		g.fail()
		writeError(w, http.StatusForbidden, "wrong password: the change was not made")
		return false
	}
	return true
}

// isAdminAccount: setting its password or taking away its second factor is a way to become an administrator.
func (s *Server) isAdminAccount(name string) bool {
	u, found := s.cfg.Accounts.Get(name)
	return found && u.Role == auth.RoleAdmin
}

func (s *Server) usersRemove(w http.ResponseWriter, r *http.Request) {
	if !s.accountsEnabled(w) {
		return
	}
	name := r.PathValue("name")
	if self, _, _ := s.principal(r); self == name {
		writeError(w, http.StatusBadRequest, "you cannot delete your own account")
		return
	}
	if err := s.cfg.Accounts.Remove(name); err != nil {
		accountError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) usersPassword(w http.ResponseWriter, r *http.Request) {
	if !s.accountsEnabled(w) {
		return
	}
	var body struct {
		Password string `json:"password"`
	}
	if !decodeBody(w, r, &body) {
		return
	}
	name := r.PathValue("name")
	if s.isAdminAccount(name) && !s.confirmed(w, r) {
		return
	}
	if err := s.cfg.Accounts.ResetPassword(name, body.Password); err != nil {
		accountError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) usersReset2FA(w http.ResponseWriter, r *http.Request) {
	if !s.accountsEnabled(w) {
		return
	}
	name := r.PathValue("name")
	if s.isAdminAccount(name) && !s.confirmed(w, r) {
		return
	}
	if err := s.cfg.Accounts.ResetTOTP(name); err != nil {
		accountError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ---- custom roles ----

func (s *Server) rolesList(w http.ResponseWriter, _ *http.Request) {
	if !s.accountsEnabled(w) {
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"areas": auth.Areas, "roles": s.cfg.Accounts.Roles()})
}

func (s *Server) rolesPut(w http.ResponseWriter, r *http.Request) {
	if !s.accountsEnabled(w) {
		return
	}
	var body auth.CustomRole
	if !decodeBody(w, r, &body) {
		return
	}
	body.ID = r.PathValue("id")
	saved, err := s.cfg.Accounts.PutRole(body)
	if err != nil {
		roleError(w, err)
		return
	}
	status := http.StatusOK
	if body.ID == "" {
		status = http.StatusCreated
	}
	writeJSON(w, status, saved)
}

func (s *Server) rolesRemove(w http.ResponseWriter, r *http.Request) {
	if !s.accountsEnabled(w) {
		return
	}
	if err := s.cfg.Accounts.RemoveRole(r.PathValue("id")); err != nil {
		roleError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func roleError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, auth.ErrNoRole):
		writeError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, auth.ErrRoleExists), errors.Is(err, auth.ErrRoleInUse):
		writeError(w, http.StatusConflict, err.Error())
	case errors.Is(err, auth.ErrBadRoleName), errors.Is(err, auth.ErrBadArea):
		writeError(w, http.StatusBadRequest, err.Error())
	default:
		writeError(w, http.StatusInternalServerError, err.Error())
	}
}
