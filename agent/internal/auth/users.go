package auth

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base32"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"
)

// Roles, from most to least powerful.
const (
	RoleAdmin    = "admin"    // everything, including users, MediaMTX configuration and binaries
	RoleOperator = "operator" // services, channels, HTTP play; no users, no configuration of the host
	RoleSupport  = "support"  // the front desk ("Atención"): reads, and manages subscribers and their TVs only
	// RoleTech is the field technician ("Técnico"), beside the front desk rather than below it: reads, and manages
	// the TVs (enable, preset by MAC, configure), their quality and who is watching; never billing, nor the
	// subscribers' data or passwords.
	RoleTech   = "tech"
	RoleViewer = "viewer" // read only
	// RoleReseller sells lines: it reaches only its own lines and credits (the iptv module's reseller routes), not
	// any other part of Nodo, not even to read.
	RoleReseller = "reseller"
)

// RoleRank orders roles; an unknown role ranks below viewer.
func RoleRank(role string) int {
	switch role {
	case RoleAdmin:
		return 4
	case RoleOperator:
		return 3
	case RoleSupport, RoleTech:
		return 2
	case RoleViewer:
		return 1
	}
	return 0
}

// Allows reports whether role may use what needs at least need. The technician ranks with the front desk for
// reading, but the front desk's own routes stay closed to it; the routes for TVs (need RoleTech) let in the
// technician, the front desk and everyone above.
func Allows(role, need string) bool {
	if role == RoleReseller || need == RoleReseller {
		return role == need
	}
	switch need {
	case "":
		return RoleRank(role) > 0
	case RoleTech:
		return role == RoleTech || RoleRank(role) >= RoleRank(RoleSupport)
	case RoleSupport:
		return role != RoleTech && RoleRank(role) >= RoleRank(RoleSupport)
	}
	return RoleRank(role) >= RoleRank(need)
}

// ValidRole reports whether a role name can be assigned.
func ValidRole(role string) bool { return RoleRank(role) > 0 || role == RoleReseller }

// ResellerAllows reports whether a reseller may use a route of the core that needs need: only its own routes and
// reading the agent's identity (the panel needs it to start).
func ResellerAllows(need, method, path string) bool {
	if need == RoleReseller {
		return true
	}
	return need == "" && (method == http.MethodGet || method == http.MethodHead) && path == "/api/v1/info"
}

var (
	ErrLastAdmin   = errors.New("there must be at least one active administrator")
	ErrBadRole     = errors.New("the role must be admin, operator, support, tech, viewer, reseller or an existing custom role")
	ErrDisabled    = errors.New("this account is disabled")
	ErrNeeds2FA    = errors.New("a verification code is required")
	ErrBad2FA      = errors.New("the verification code is not correct")
	ErrNo2FA       = errors.New("two-factor authentication is not set up")
	ErrAlready2FA  = errors.New("two-factor authentication is already on")
	ErrBadChalleng = errors.New("the login attempt expired: log in again")
)

// User is what the panel may know about an account; no secret leaves the store.
type User struct {
	Name         string `json:"name"`
	Role         string `json:"role"`
	Disabled     bool   `json:"disabled"`
	TwoFactor    bool   `json:"twoFactor"`
	RecoveryLeft int    `json:"recoveryLeft"`
	Created      int64  `json:"created,omitempty"`
	LastLogin    int64  `json:"lastLogin,omitempty"`
}

func (a account) role() string {
	if a.Role == "" {
		return RoleAdmin
	}
	return a.Role
}

func (a account) user() User {
	left := 0
	for _, c := range a.Recovery {
		if !c.Used {
			left++
		}
	}
	return User{Name: a.Name, Role: a.role(), Disabled: a.Disabled, TwoFactor: a.TOTPEnabled, RecoveryLeft: left, Created: a.Created, LastLogin: a.LastLogin}
}

// Users lists every account, sorted as stored.
func (s *Store) Users() []User {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.refresh()
	out := make([]User, 0, len(s.accounts))
	for _, a := range s.accounts {
		out = append(out, a.user())
	}
	return out
}

// Get returns one account.
func (s *Store) Get(name string) (User, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.refresh()
	if i := s.find(name); i >= 0 {
		return s.accounts[i].user(), true
	}
	return User{}, false
}

// Role returns the role of an active account ("" when unknown or disabled).
func (s *Store) Role(name string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.refresh()
	if i := s.find(name); i >= 0 && !s.accounts[i].Disabled {
		return s.accounts[i].role()
	}
	return ""
}

func (s *Store) activeAdmins(except string) int {
	n := 0
	for _, a := range s.accounts {
		if a.Name != except && !a.Disabled && a.role() == RoleAdmin {
			n++
		}
	}
	return n
}

// Add creates an account (not the first-run one: Create does that).
func (s *Store) Add(name, pw, role string) error {
	if !validUsername(name) {
		return ErrBadUsername
	}
	if err := validPassword(pw); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.refresh()
	if !s.assignable(role) {
		return ErrBadRole
	}
	if s.find(name) >= 0 {
		return ErrExists
	}
	a, err := hashPassword(name, pw)
	if err != nil {
		return err
	}
	a.Role, a.Created = role, s.now().Unix()
	s.accounts = append(s.accounts, a)
	return s.save()
}

// Update changes the role and/or the disabled flag. nil leaves a field alone. The last active administrator
// can be neither demoted nor disabled. A change ends the account's sessions.
func (s *Store) Update(name string, role *string, disabled *bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.refresh()
	i := s.find(name)
	if i < 0 {
		return ErrNoAccount
	}
	a := s.accounts[i]
	if role != nil {
		if !s.assignable(*role) {
			return ErrBadRole
		}
		a.Role = *role
	}
	if disabled != nil {
		a.Disabled = *disabled
	}
	if (a.Disabled || a.role() != RoleAdmin) && s.accounts[i].role() == RoleAdmin && !s.accounts[i].Disabled && s.activeAdmins(name) == 0 {
		return ErrLastAdmin
	}
	a.Epoch++
	s.accounts[i] = a
	return s.save()
}

// Has says whether an account exists, also a disabled one.
func (s *Store) Has(name string) bool {
	_, ok := s.Get(name)
	return ok
}

// May says whether an active account may do something of an operator: a request made with something they left
// connected goes no further than they do.
func (s *Store) May(name, method, path string) bool {
	role := s.Role(name)
	if strings.HasPrefix(role, CustomPrefix) {
		custom, ok := s.CustomRoleOf(role)
		return ok && CustomAllows(custom, RoleOperator, method, path)
	}
	return role != "" && role != RoleReseller && Allows(role, RoleOperator)
}

// Chief is the oldest active administrator, "" when there is none.
func (s *Store) Chief() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.refresh()
	name, since := "", int64(0)
	for _, a := range s.accounts {
		if !a.Disabled && a.role() == RoleAdmin && (name == "" || a.Created < since) {
			name, since = a.Name, a.Created
		}
	}
	return name
}

// OnRemove runs f after an account is deleted, with its name.
func (s *Store) OnRemove(f func(name string)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.gone = append(s.gone, f)
}

// told runs what waits for deleted accounts. The caller does not hold s.mu.
func (s *Store) told(names ...string) {
	s.mu.Lock()
	list := slices.Clone(s.gone)
	s.mu.Unlock()
	for _, name := range names {
		for _, f := range list {
			f(name)
		}
	}
}

// Remove deletes an account.
func (s *Store) Remove(name string) error {
	err := s.remove(name)
	if err == nil {
		s.told(name)
	}
	return err
}

func (s *Store) remove(name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.refresh()
	i := s.find(name)
	if i < 0 {
		return ErrNoAccount
	}
	if s.accounts[i].role() == RoleAdmin && !s.accounts[i].Disabled && s.activeAdmins(name) == 0 {
		return ErrLastAdmin
	}
	s.accounts = append(s.accounts[:i], s.accounts[i+1:]...)
	return s.save()
}

// ResetPassword sets a new password without knowing the old one (an administrator's action) and ends the
// account's sessions.
func (s *Store) ResetPassword(name, pw string) error {
	if err := validPassword(pw); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.refresh()
	i := s.find(name)
	if i < 0 {
		return ErrNoAccount
	}
	a, err := hashPassword(name, pw)
	if err != nil {
		return err
	}
	old := s.accounts[i]
	old.Salt, old.Iterations, old.Hash, old.Epoch = a.Salt, a.Iterations, a.Hash, old.Epoch+1
	s.accounts[i] = old
	return s.save()
}

// EndSessions invalidates every session of an account ("log out everywhere").
func (s *Store) EndSessions(name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.refresh()
	i := s.find(name)
	if i < 0 {
		return ErrNoAccount
	}
	s.accounts[i].Epoch++
	return s.save()
}

// Login is the first factor. When the account has two-factor on it returns a challenge (valid for a few
// minutes) to be completed with Login2FA; otherwise the session epoch.
func (s *Store) Login(name, pw string) (epoch int, challenge string, err error) {
	epoch, err = s.Verify(name, pw)
	if err != nil {
		return 0, "", err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.refresh()
	i := s.find(name)
	if i < 0 {
		return 0, "", ErrBadLogin
	}
	a := s.accounts[i]
	if a.Disabled {
		return 0, "", ErrDisabled
	}
	if a.TOTPEnabled {
		return epoch, s.challenge(name, epoch), ErrNeeds2FA
	}
	s.touch(i)
	return epoch, "", nil
}

func (s *Store) touch(i int) {
	s.accounts[i].LastLogin = s.now().Unix()
	_ = s.save() // not worth failing a login over
}

const challengeTTL = 5 * time.Minute

// challenge is "c1.<payload>.<mac>": the password was right, the code is still missing.
func (s *Store) challenge(name string, epoch int) string {
	raw, _ := json.Marshal(claims{User: name, Epoch: epoch, Expiry: s.now().Add(challengeTTL).Unix()})
	payload := encode(raw)
	return "c1." + payload + "." + s.mac("c1"+payload)
}

func (s *Store) openChallenge(token string) (claims, bool) {
	parts := strings.Split(token, ".")
	if len(parts) != 3 || parts[0] != "c1" || !hmac.Equal([]byte(parts[2]), []byte(s.mac("c1"+parts[1]))) {
		return claims{}, false
	}
	raw, err := decode(parts[1])
	if err != nil {
		return claims{}, false
	}
	var c claims
	if json.Unmarshal(raw, &c) != nil || s.now().Unix() >= c.Expiry {
		return claims{}, false
	}
	return c, true
}

// ChallengeUser is the account a login challenge belongs to, "" when it is not valid.
func (s *Store) ChallengeUser(challenge string) string {
	c, ok := s.openChallenge(challenge)
	if !ok {
		return ""
	}
	return c.User
}

// Login2FA completes a login with a TOTP code or an unused recovery code. It returns the account and its
// epoch. A TOTP code works once; a recovery code is burnt.
func (s *Store) Login2FA(challenge, code string) (name string, epoch int, err error) {
	c, ok := s.openChallenge(challenge)
	if !ok {
		return "", 0, ErrBadChalleng
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.refresh()
	i := s.find(c.User)
	if i < 0 || s.accounts[i].Epoch != c.Epoch || s.accounts[i].Disabled {
		return "", 0, ErrBadChalleng
	}
	if !s.accounts[i].TOTPEnabled {
		s.touch(i)
		return c.User, c.Epoch, nil
	}
	if err := s.checkSecondFactor(i, code); err != nil {
		return "", 0, err
	}
	s.touch(i)
	return c.User, c.Epoch, nil
}

// checkSecondFactor verifies a TOTP or recovery code and records its use. Caller holds s.mu.
func (s *Store) checkSecondFactor(i int, code string) error {
	a := &s.accounts[i]
	code = strings.TrimSpace(code)
	if step, ok := totpMatch(a.TOTPSecret, code, s.now()); ok {
		if step <= a.TOTPLastStep {
			return ErrBad2FA // replay of a code already used
		}
		a.TOTPLastStep = step
		_ = s.save()
		return nil
	}
	norm := normalizeRecovery(code)
	if norm != "" {
		h := sha256.Sum256([]byte(norm))
		for j := range a.Recovery {
			if !a.Recovery[j].Used && subtle.ConstantTimeCompare(a.Recovery[j].Hash, h[:]) == 1 {
				a.Recovery[j].Used = true
				_ = s.save()
				return nil
			}
		}
	}
	return ErrBad2FA
}

// ---- enrolling ----

// SetupTOTP creates a pending secret and returns it with the otpauth URI for the authenticator app.
// It changes nothing until EnableTOTP proves the app has it.
func (s *Store) SetupTOTP(name, issuer string) (secret, uri string, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.refresh()
	i := s.find(name)
	if i < 0 {
		return "", "", ErrNoAccount
	}
	if s.accounts[i].TOTPEnabled {
		return "", "", ErrAlready2FA
	}
	raw := make([]byte, 20)
	if _, err := rand.Read(raw); err != nil {
		return "", "", err
	}
	s.accounts[i].TOTPSecret = raw
	if err := s.save(); err != nil {
		return "", "", err
	}
	secret = b32.EncodeToString(raw)
	return secret, TOTPURI(issuer, name, secret), nil
}

// EnableTOTP turns two-factor on after a code from the app, and returns the recovery codes (shown once).
func (s *Store) EnableTOTP(name, code string) (recovery []string, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.refresh()
	i := s.find(name)
	if i < 0 {
		return nil, ErrNoAccount
	}
	a := &s.accounts[i]
	if a.TOTPEnabled {
		return nil, ErrAlready2FA
	}
	if len(a.TOTPSecret) == 0 {
		return nil, ErrNo2FA
	}
	step, ok := totpMatch(a.TOTPSecret, strings.TrimSpace(code), s.now())
	if !ok {
		return nil, ErrBad2FA
	}
	a.TOTPEnabled, a.TOTPLastStep = true, step
	codes, stored, err := newRecoveryCodes()
	if err != nil {
		return nil, err
	}
	a.Recovery = stored
	a.Epoch++ // other sessions must now pass the second factor again
	return codes, s.save()
}

// DisableTOTP turns two-factor off after the password and a valid code.
func (s *Store) DisableTOTP(name, pw, code string) error {
	if _, err := s.Verify(name, pw); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.refresh()
	i := s.find(name)
	if i < 0 {
		return ErrNoAccount
	}
	if !s.accounts[i].TOTPEnabled {
		return ErrNo2FA
	}
	if err := s.checkSecondFactor(i, code); err != nil {
		return err
	}
	s.clearTOTP(i)
	return s.save()
}

// ResetTOTP is the administrator's way out for someone who lost the device.
func (s *Store) ResetTOTP(name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.refresh()
	i := s.find(name)
	if i < 0 {
		return ErrNoAccount
	}
	s.clearTOTP(i)
	return s.save()
}

func (s *Store) clearTOTP(i int) {
	a := &s.accounts[i]
	a.TOTPEnabled, a.TOTPSecret, a.TOTPLastStep, a.Recovery = false, nil, 0, nil
	a.Epoch++
}

// NewRecoveryCodes replaces the recovery codes after the password and a valid code.
func (s *Store) NewRecoveryCodes(name, pw, code string) ([]string, error) {
	if _, err := s.Verify(name, pw); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.refresh()
	i := s.find(name)
	if i < 0 {
		return nil, ErrNoAccount
	}
	if !s.accounts[i].TOTPEnabled {
		return nil, ErrNo2FA
	}
	if err := s.checkSecondFactor(i, code); err != nil {
		return nil, err
	}
	codes, stored, err := newRecoveryCodes()
	if err != nil {
		return nil, err
	}
	s.accounts[i].Recovery = stored
	return codes, s.save()
}

// ---- recovery codes ----

const recoveryCount = 10

func newRecoveryCodes() (shown []string, stored []recoveryCode, err error) {
	const alphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"
	for i := 0; i < recoveryCount; i++ {
		raw := make([]byte, 10)
		if _, err := rand.Read(raw); err != nil {
			return nil, nil, err
		}
		var b strings.Builder
		for j, c := range raw {
			if j == 5 {
				b.WriteByte('-')
			}
			b.WriteByte(alphabet[int(c)%len(alphabet)])
		}
		code := b.String()
		h := sha256.Sum256([]byte(normalizeRecovery(code)))
		shown = append(shown, code)
		stored = append(stored, recoveryCode{Hash: h[:]})
	}
	return shown, stored, nil
}

// normalizeRecovery accepts the code in any case, with or without the dash; "" when it cannot be one.
func normalizeRecovery(code string) string {
	code = strings.ToUpper(strings.ReplaceAll(strings.ReplaceAll(code, "-", ""), " ", ""))
	if len(code) != 10 {
		return ""
	}
	return code
}

// ---- TOTP (RFC 6238: HMAC-SHA1, 30 s steps, 6 digits) ----

var b32 = base32.StdEncoding.WithPadding(base32.NoPadding)

const totpPeriod = 30

func totpCode(secret []byte, step int64) string {
	var msg [8]byte
	binary.BigEndian.PutUint64(msg[:], uint64(step))
	m := hmac.New(sha1.New, secret)
	m.Write(msg[:])
	sum := m.Sum(nil)
	off := sum[len(sum)-1] & 0x0f
	n := binary.BigEndian.Uint32(sum[off:off+4]) & 0x7fffffff
	return fmt.Sprintf("%06d", n%1_000_000)
}

// totpMatch accepts the current step and one either side (clock drift) and returns the step that matched.
func totpMatch(secret []byte, code string, now time.Time) (int64, bool) {
	code = strings.ReplaceAll(code, " ", "")
	if len(secret) == 0 || len(code) != 6 {
		return 0, false
	}
	cur := now.Unix() / totpPeriod
	for _, d := range []int64{0, -1, 1} {
		if subtle.ConstantTimeCompare([]byte(totpCode(secret, cur+d)), []byte(code)) == 1 {
			return cur + d, true
		}
	}
	return 0, false
}

// TOTPURI is the otpauth:// address authenticator apps read from the QR code.
func TOTPURI(issuer, account, secret string) string {
	label := url.PathEscape(issuer + ":" + account)
	q := url.Values{"secret": {secret}, "issuer": {issuer}, "algorithm": {"SHA1"}, "digits": {"6"}, "period": {"30"}}
	return "otpauth://totp/" + label + "?" + q.Encode()
}

// TOTPCode computes the code an authenticator app would show for a base32 secret at a given time.
// The agent itself never needs it; tests and tools do.
func TOTPCode(secret string, at time.Time) (string, error) {
	raw, err := b32.DecodeString(strings.ToUpper(strings.ReplaceAll(secret, " ", "")))
	if err != nil {
		return "", err
	}
	return totpCode(raw, at.Unix()/totpPeriod), nil
}
