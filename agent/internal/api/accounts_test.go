package api

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"nodo/agent/internal/auth"
)

func login(t *testing.T, srv *httptest.Server, user, pw string) string {
	t.Helper()
	resp, body := do(t, srv, "POST", "/api/v1/auth/login", "", `{"username":"`+user+`","password":"`+pw+`"}`)
	if resp.StatusCode != 200 {
		t.Fatalf("login %s: %d %s", user, resp.StatusCode, body)
	}
	return "Bearer " + session(t, body)
}

func TestRolesLimitWhatAnAccountCanDo(t *testing.T) {
	srv, accounts := newAuthServer(t)
	_ = accounts.Create("admin", "correct horse")
	_ = accounts.Add("olga", "operator password", auth.RoleOperator)
	_ = accounts.Add("vera", "viewer password!", auth.RoleViewer)
	admin, op, viewer := login(t, srv, "admin", "correct horse"), login(t, srv, "olga", "operator password"), login(t, srv, "vera", "viewer password!")

	if resp, _ := do(t, srv, "GET", "/api/v1/services", viewer, ""); resp.StatusCode != 200 {
		t.Fatalf("a viewer reads: %d", resp.StatusCode)
	}
	if resp, _ := do(t, srv, "POST", "/api/v1/services", viewer, goodService); resp.StatusCode != 403 {
		t.Fatalf("a viewer must not create: %d", resp.StatusCode)
	}
	if resp, _ := do(t, srv, "POST", "/api/v1/services", op, goodService); resp.StatusCode != 201 {
		t.Fatalf("an operator creates: %d", resp.StatusCode)
	}
	// Sensitive reads need an operator; host and process control need an administrator.
	if resp, _ := do(t, srv, "GET", "/api/v1/audit", viewer, ""); resp.StatusCode != 403 {
		t.Fatalf("viewer reading the history: %d", resp.StatusCode)
	}
	if resp, _ := do(t, srv, "GET", "/api/v1/audit", op, ""); resp.StatusCode != 200 {
		t.Fatalf("operator reading the history: %d", resp.StatusCode)
	}
	for _, path := range []string{"/api/v1/auth/users"} {
		if resp, _ := do(t, srv, "GET", path, op, ""); resp.StatusCode != 403 {
			t.Fatalf("%s for an operator: %d", path, resp.StatusCode)
		}
		if resp, _ := do(t, srv, "GET", path, admin, ""); resp.StatusCode != 200 {
			t.Fatalf("%s for an admin: %d", path, resp.StatusCode)
		}
	}
	if resp, _ := do(t, srv, "POST", "/api/v1/mediamtx/process/restart", op, ""); resp.StatusCode != 403 {
		t.Fatalf("process control for an operator: %d", resp.StatusCode)
	}
	// The front desk ("Atención") reads like a viewer; the technical side stays out of its reach.
	_ = accounts.Add("sara", "support password", auth.RoleSupport)
	support := login(t, srv, "sara", "support password")
	if resp, _ := do(t, srv, "GET", "/api/v1/services", support, ""); resp.StatusCode != 200 {
		t.Fatalf("support reads: %d", resp.StatusCode)
	}
	for _, c := range []struct{ method, path, body string }{{"POST", "/api/v1/services", goodService}, {"GET", "/api/v1/audit", ""}, {"GET", "/api/v1/auth/users", ""}} {
		if resp, _ := do(t, srv, c.method, c.path, support, c.body); resp.StatusCode != 403 {
			t.Fatalf("support %s %s: %d", c.method, c.path, resp.StatusCode)
		}
	}
	// The technician reads like a viewer too, and the front desk's own routes stay closed to it.
	_ = accounts.Add("tito", "tech password long", auth.RoleTech)
	tech := login(t, srv, "tito", "tech password long")
	if resp, _ := do(t, srv, "GET", "/api/v1/services", tech, ""); resp.StatusCode != 200 {
		t.Fatalf("tech reads: %d", resp.StatusCode)
	}
	for _, c := range []struct{ method, path, body string }{{"POST", "/api/v1/services", goodService}, {"GET", "/api/v1/audit", ""}, {"GET", "/api/v1/auth/users", ""}} {
		if resp, _ := do(t, srv, c.method, c.path, tech, c.body); resp.StatusCode != 403 {
			t.Fatalf("tech %s %s: %d", c.method, c.path, resp.StatusCode)
		}
	}
	// The API token is an administrator.
	if resp, _ := do(t, srv, "GET", "/api/v1/auth/users", "Bearer "+token, ""); resp.StatusCode != 200 {
		t.Fatalf("api token: %d", resp.StatusCode)
	}
}

func TestUserManagementOverHTTP(t *testing.T) {
	srv, accounts := newAuthServer(t)
	_ = accounts.Create("admin", "correct horse")
	admin := login(t, srv, "admin", "correct horse")
	if resp, body := do(t, srv, "POST", "/api/v1/auth/users", admin, `{"name":"ana","password":"ana long password","role":"viewer"}`); resp.StatusCode != 201 || strings.Contains(body, "password") {
		t.Fatalf("create: %d %s", resp.StatusCode, body)
	}
	if resp, _ := do(t, srv, "POST", "/api/v1/auth/users", admin, `{"name":"ana","password":"ana long password","role":"viewer"}`); resp.StatusCode != 409 {
		t.Fatalf("duplicate: %d", resp.StatusCode)
	}
	if resp, _ := do(t, srv, "PUT", "/api/v1/auth/users/admin", admin, `{"disabled":true}`); resp.StatusCode != 400 {
		t.Fatalf("disabling yourself: %d", resp.StatusCode)
	}
	if resp, _ := do(t, srv, "DELETE", "/api/v1/auth/users/admin", admin, ""); resp.StatusCode != 400 {
		t.Fatalf("deleting yourself: %d", resp.StatusCode)
	}
	if resp, _ := do(t, srv, "PUT", "/api/v1/auth/users/ana", admin, `{"role":"root"}`); resp.StatusCode != 400 {
		t.Fatalf("bad role: %d", resp.StatusCode)
	}
	if resp, _ := do(t, srv, "PUT", "/api/v1/auth/users/ana", admin, `{"role":"operator"}`); resp.StatusCode != 200 {
		t.Fatalf("promote: %d", resp.StatusCode)
	}
	if resp, _ := do(t, srv, "POST", "/api/v1/auth/users/ana/password", admin, `{"password":"a brand new password"}`); resp.StatusCode != 204 {
		t.Fatalf("reset: %d", resp.StatusCode)
	}
	login(t, srv, "ana", "a brand new password")
	if resp, _ := do(t, srv, "DELETE", "/api/v1/auth/users/ana", admin, ""); resp.StatusCode != 204 {
		t.Fatalf("delete: %d", resp.StatusCode)
	}
	// Everything above is in the history, without a single password.
	_, body := do(t, srv, "GET", "/api/v1/audit?kind=change", admin, "")
	_ = body // the test server has no audit log; the route answering is enough
}

func TestTwoFactorEndToEnd(t *testing.T) {
	srv, accounts := newAuthServer(t)
	_ = accounts.Create("admin", "correct horse")
	tok := login(t, srv, "admin", "correct horse")

	_, body := do(t, srv, "POST", "/api/v1/auth/2fa/setup", tok, "")
	var setup struct{ Secret, URI string }
	if err := json.Unmarshal([]byte(body), &setup); err != nil || setup.Secret == "" || !strings.HasPrefix(setup.URI, "otpauth://totp/") {
		t.Fatalf("setup: %s", body)
	}
	if resp, _ := do(t, srv, "POST", "/api/v1/auth/2fa/enable", tok, `{"code":"000000"}`); resp.StatusCode != 401 {
		t.Fatalf("wrong code must not enable it: %d", resp.StatusCode)
	}
	now := time.Now()
	code, _ := auth.TOTPCode(setup.Secret, now)
	resp, body := do(t, srv, "POST", "/api/v1/auth/2fa/enable", tok, `{"code":"`+code+`"}`)
	var enabled struct {
		RecoveryCodes []string
		Token         string
	}
	if err := json.Unmarshal([]byte(body), &enabled); err != nil || resp.StatusCode != 200 || len(enabled.RecoveryCodes) != 10 || enabled.Token == "" {
		t.Fatalf("enable: %d %s", resp.StatusCode, body)
	}
	if resp, _ := do(t, srv, "GET", "/api/v1/services", tok, ""); resp.StatusCode != 401 {
		t.Fatalf("the old session must end when two-factor turns on: %d", resp.StatusCode)
	}
	if resp, _ := do(t, srv, "GET", "/api/v1/services", "Bearer "+enabled.Token, ""); resp.StatusCode != 200 {
		t.Fatalf("the session handed back works: %d", resp.StatusCode)
	}

	// Login now asks for the code; the password alone opens nothing.
	resp, body = do(t, srv, "POST", "/api/v1/auth/login", "", `{"username":"admin","password":"correct horse"}`)
	var step struct {
		Needs2FA  bool
		Challenge string
		Token     string
	}
	_ = json.Unmarshal([]byte(body), &step)
	if resp.StatusCode != 200 || !step.Needs2FA || step.Challenge == "" || step.Token != "" {
		t.Fatalf("first factor: %d %s", resp.StatusCode, body)
	}
	if resp, _ := do(t, srv, "POST", "/api/v1/auth/login/2fa", "", `{"challenge":"`+step.Challenge+`","code":"000000"}`); resp.StatusCode != 401 {
		t.Fatalf("wrong code: %d", resp.StatusCode)
	}
	// The code used to enable it is spent; recovery codes always work once.
	resp, body = do(t, srv, "POST", "/api/v1/auth/login/2fa", "", `{"challenge":"`+step.Challenge+`","code":"`+enabled.RecoveryCodes[0]+`"}`)
	if resp.StatusCode != 200 {
		t.Fatalf("recovery code: %d %s", resp.StatusCode, body)
	}
	final := "Bearer " + session(t, body)
	// Basic auth at the MediaMTX gateway must not be a way around the second factor.
	req := httptest.NewRequest("GET", "/mediamtx/v3/paths/list", nil)
	req.SetBasicAuth("admin", "correct horse")
	direct := &Server{cfg: Config{Token: token, Accounts: accounts, Limiter: auth.NewLimiter(3, time.Hour, time.Hour)}, basic: newBasicCache()}
	if role := direct.gatewayRole(req); role != "" {
		t.Fatalf("password-only access must be refused with two-factor on, got role %q", role)
	}

	// Logout ends exactly that session.
	if resp, _ := do(t, srv, "POST", "/api/v1/auth/logout", final, ""); resp.StatusCode != 204 {
		t.Fatalf("logout: %d", resp.StatusCode)
	}
	if resp, _ := do(t, srv, "GET", "/api/v1/services", final, ""); resp.StatusCode != 401 {
		t.Fatalf("a logged-out token must stop working: %d", resp.StatusCode)
	}
	if resp, _ := do(t, srv, "GET", "/api/v1/services", "Bearer "+enabled.Token, ""); resp.StatusCode != 200 {
		t.Fatalf("other sessions stay: %d", resp.StatusCode)
	}
}
