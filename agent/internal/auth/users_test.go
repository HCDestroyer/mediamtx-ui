package auth

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func TestTOTPMatchesRFC6238(t *testing.T) {
	secret := []byte("12345678901234567890")
	// RFC 6238 appendix B, SHA-1: the 6 low digits of each 8-digit test value.
	for at, want := range map[int64]string{59: "287082", 1111111109: "081804", 1234567890: "005924", 2000000000: "279037"} {
		if got := totpCode(secret, at/30); got != want {
			t.Errorf("t=%d: got %s want %s", at, got, want)
		}
	}
	now := time.Unix(1234567890, 0)
	if _, ok := totpMatch(secret, "005924", now); !ok {
		t.Error("current code refused")
	}
	if _, ok := totpMatch(secret, "081804", now); ok {
		t.Error("a code from long ago must fail")
	}
	if _, ok := totpMatch(secret, "00 5924", now); !ok {
		t.Error("spaces are allowed")
	}
}

// enroll turns two-factor on for an account and returns the secret and recovery codes.
func enroll(t *testing.T, s *Store, name string) ([]byte, []string) {
	t.Helper()
	secret, uri, err := s.SetupTOTP(name, "Nodo")
	if err != nil || !strings.HasPrefix(uri, "otpauth://totp/Nodo:"+name) || !strings.Contains(uri, "secret="+secret) {
		t.Fatalf("setup: %v %s", err, uri)
	}
	raw, _ := b32.DecodeString(secret)
	codes, err := s.EnableTOTP(name, totpCode(raw, s.now().Unix()/30))
	if err != nil || len(codes) != recoveryCount {
		t.Fatalf("enable: %v %v", err, codes)
	}
	return raw, codes
}

func TestLoginWithSecondFactor(t *testing.T) {
	s, _ := open(t)
	s.now = func() time.Time { return time.Unix(1_700_000_000, 0) }
	_ = s.Create("admin", "correct horse")
	secret, codes := enroll(t, s, "admin")

	_, challenge, err := s.Login("admin", "correct horse")
	if !errors.Is(err, ErrNeeds2FA) || challenge == "" {
		t.Fatalf("the password alone must not open a session: %v", err)
	}
	if _, _, err := s.Login2FA(challenge, "000000"); !errors.Is(err, ErrBad2FA) {
		t.Fatalf("wrong code: %v", err)
	}
	// The enrolment code is used up; the next 30 s window works.
	s.now = func() time.Time { return time.Unix(1_700_000_000+30, 0) }
	_, challenge, _ = s.Login("admin", "correct horse")
	code := totpCode(secret, s.now().Unix()/30)
	name, _, err := s.Login2FA(challenge, code)
	if err != nil || name != "admin" {
		t.Fatalf("login: %v", err)
	}
	_, challenge, _ = s.Login("admin", "correct horse")
	if _, _, err := s.Login2FA(challenge, code); !errors.Is(err, ErrBad2FA) {
		t.Fatalf("a code must work only once: %v", err)
	}
	// A recovery code works once, in any case and with or without the dash.
	_, challenge, _ = s.Login("admin", "correct horse")
	if _, _, err := s.Login2FA(challenge, strings.ToLower(strings.ReplaceAll(codes[0], "-", ""))); err != nil {
		t.Fatalf("recovery: %v", err)
	}
	_, challenge, _ = s.Login("admin", "correct horse")
	if _, _, err := s.Login2FA(challenge, codes[0]); !errors.Is(err, ErrBad2FA) {
		t.Fatalf("a recovery code is single use: %v", err)
	}
	if u, _ := s.Get("admin"); u.RecoveryLeft != recoveryCount-1 || !u.TwoFactor {
		t.Fatalf("%+v", u)
	}
	// A challenge expires and cannot be forged.
	s.now = func() time.Time { return time.Unix(1_700_000_000+30+int64(challengeTTL.Seconds())+1, 0) }
	if _, _, err := s.Login2FA(challenge, "123456"); !errors.Is(err, ErrBadChalleng) {
		t.Fatalf("expired: %v", err)
	}
	if _, _, err := s.Login2FA("c1.eyJ9.xx", "123456"); !errors.Is(err, ErrBadChalleng) {
		t.Fatalf("forged: %v", err)
	}
}

func TestDisableAndResetTwoFactor(t *testing.T) {
	s, _ := open(t)
	_ = s.Create("admin", "correct horse")
	secret, _ := enroll(t, s, "admin")
	s.now = func() time.Time { return time.Now().Add(time.Minute) }
	if err := s.DisableTOTP("admin", "wrong password", totpCode(secret, s.now().Unix()/30)); !errors.Is(err, ErrBadLogin) {
		t.Fatalf("needs the password: %v", err)
	}
	if err := s.DisableTOTP("admin", "correct horse", "000000"); !errors.Is(err, ErrBad2FA) {
		t.Fatalf("needs a code: %v", err)
	}
	if err := s.DisableTOTP("admin", "correct horse", totpCode(secret, s.now().Unix()/30)); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Login("admin", "correct horse"); err != nil {
		t.Fatalf("plain login again: %v", err)
	}
	enroll(t, s, "admin")
	if err := s.ResetTOTP("admin"); err != nil {
		t.Fatal(err)
	}
	if u, _ := s.Get("admin"); u.TwoFactor {
		t.Fatal("reset must turn it off")
	}
}

func TestUsersRolesAndLastAdmin(t *testing.T) {
	s, _ := open(t)
	_ = s.Create("admin", "correct horse")
	if err := s.Add("ana", "short", RoleViewer); !errors.Is(err, ErrWeak) {
		t.Fatal(err)
	}
	if err := s.Add("ana", "long enough pw", "boss"); !errors.Is(err, ErrBadRole) {
		t.Fatal(err)
	}
	if err := s.Add("ana", "long enough pw", RoleOperator); err != nil {
		t.Fatal(err)
	}
	if err := s.Add("ana", "long enough pw", RoleOperator); !errors.Is(err, ErrExists) {
		t.Fatal(err)
	}
	if s.Role("ana") != RoleOperator || s.Role("admin") != RoleAdmin || s.Role("nobody") != "" {
		t.Fatal("roles")
	}
	// The only administrator can be neither demoted, disabled nor removed.
	viewer, yes := RoleViewer, true
	if err := s.Update("admin", &viewer, nil); !errors.Is(err, ErrLastAdmin) {
		t.Fatalf("demote: %v", err)
	}
	if err := s.Update("admin", nil, &yes); !errors.Is(err, ErrLastAdmin) {
		t.Fatalf("disable: %v", err)
	}
	if err := s.Remove("admin"); !errors.Is(err, ErrLastAdmin) {
		t.Fatalf("remove: %v", err)
	}
	admin := RoleAdmin
	if err := s.Update("ana", &admin, nil); err != nil {
		t.Fatal(err)
	}
	if err := s.Remove("admin"); err != nil {
		t.Fatalf("with another admin it is fine: %v", err)
	}
	// A disabled account cannot log in and its sessions stop working.
	_, _, _ = s.Login("ana", "long enough pw")
	epoch, _, _ := s.Login("ana", "long enough pw")
	token, _ := s.Issue("ana", epoch)
	if _, ok := s.Check(token); !ok {
		t.Fatal("fresh session")
	}
	_ = s.Add("bob", "another long pw", RoleAdmin)
	if err := s.Update("ana", nil, &yes); err != nil {
		t.Fatal(err)
	}
	if _, ok := s.Check(token); ok {
		t.Fatal("disabling must end the sessions")
	}
	if _, _, err := s.Login("ana", "long enough pw"); !errors.Is(err, ErrDisabled) {
		t.Fatalf("disabled login: %v", err)
	}
	if err := s.ResetPassword("bob", "brand new password"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Login("bob", "brand new password"); err != nil {
		t.Fatal(err)
	}
}

func TestLogoutEndsOnlyThatSession(t *testing.T) {
	s, dir := open(t)
	_ = s.Create("admin", "correct horse")
	a, _ := s.Issue("admin", 0)
	b, _ := s.Issue("admin", 0)
	s.Revoke(a)
	if _, ok := s.Check(a); ok {
		t.Fatal("logged-out token still works")
	}
	if _, ok := s.Check(b); !ok {
		t.Fatal("another device must stay logged in")
	}
	s.Revoke("garbage") // must not panic or revoke anything
	// A restart keeps the revocation.
	s2, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := s2.Check(a); ok {
		t.Fatal("revocation must survive a restart")
	}
	if _, ok := s2.Check(b); !ok {
		t.Fatal("b after restart")
	}
	_ = s2.EndSessions("admin")
	if _, ok := s2.Check(b); ok {
		t.Fatal("log out everywhere")
	}
}

func TestMaySaysWhatAnAccountCanStillDo(t *testing.T) {
	s, _ := open(t)
	if err := s.Create("ana", "correct horse battery"); err != nil {
		t.Fatal(err)
	}
	role, err := s.PutRole(CustomRole{Name: "Transmisiones", Areas: map[string]string{"restream": AccessWrite}})
	if err != nil {
		t.Fatal(err)
	}
	for name, role := range map[string]string{"beto": RoleOperator, "caro": role.ID, "dani": RoleSupport} {
		if err := s.Add(name, "correct horse battery", role); err != nil {
			t.Fatal(err)
		}
	}
	may := func(name string) bool { return s.May(name, "POST", "/api/v1/restream") }
	if !may("ana") || !may("beto") || !may("caro") || may("dani") || may("nobody") {
		t.Error("a role reaches what is not its own, or not what is")
	}
	off := true
	if err := s.Update("beto", nil, &off); err != nil || may("beto") {
		t.Errorf("a disabled account still may: %v", err)
	}
}
