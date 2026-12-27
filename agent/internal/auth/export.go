package auth

import (
	"crypto/rand"
	"errors"
	"fmt"
	"sort"
	"strings"
)

// AccountExport is an account as it travels in a configuration file. Without secrets only the name, role and state
// are present; with them the password hash (never the password) and the two-factor data are too, so the node that
// imports the file accepts the same logins.
type AccountExport struct {
	Name     string `json:"name"`
	Role     string `json:"role"`
	Disabled bool   `json:"disabled,omitempty"`
	Created  int64  `json:"created,omitempty"`

	Salt         []byte           `json:"salt,omitempty"`
	Iterations   int              `json:"iterations,omitempty"`
	Hash         []byte           `json:"hash,omitempty"`
	TOTPSecret   []byte           `json:"totpSecret,omitempty"`
	TOTPEnabled  bool             `json:"totpEnabled,omitempty"`
	RecoveryCode []RecoveryExport `json:"recovery,omitempty"`
}

// RecoveryExport is a hashed two-factor recovery code.
type RecoveryExport struct {
	Hash []byte `json:"hash"`
	Used bool   `json:"used,omitempty"`
}

// AccountPlan says what importing accounts does.
type AccountPlan struct {
	Created, Updated, Skipped, Removed []string
	// Warnings never carry secrets.
	Warnings []string
}

// ExportAccounts lists the accounts. The sessions are not exported: they are signed with this node's own secret.
func (s *Store) ExportAccounts(secrets bool) []AccountExport {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.refresh()
	out := make([]AccountExport, 0, len(s.accounts))
	for _, a := range s.accounts {
		e := AccountExport{Name: a.Name, Role: a.role(), Disabled: a.Disabled, Created: a.Created}
		if secrets {
			e.Salt, e.Iterations, e.Hash = a.Salt, a.Iterations, a.Hash
			e.TOTPSecret, e.TOTPEnabled = a.TOTPSecret, a.TOTPEnabled
			for _, c := range a.Recovery {
				e.RecoveryCode = append(e.RecoveryCode, RecoveryExport(c))
			}
		}
		out = append(out, e)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

func (e AccountExport) hasPassword() bool { return len(e.Hash) > 0 }

func (e AccountExport) validate() error {
	if !validUsername(e.Name) {
		return fmt.Errorf("account %q: %w", e.Name, ErrBadUsername)
	}
	if !ValidRole(e.Role) && !strings.HasPrefix(e.Role, CustomPrefix) {
		return fmt.Errorf("account %q: %w", e.Name, ErrBadRole)
	}
	if !e.hasPassword() {
		return nil
	}
	if len(e.Salt) < 8 || len(e.Salt) > 64 || e.Iterations < 1 || e.Iterations > 5_000_000 || len(e.Hash) != 32 {
		return fmt.Errorf("account %q: the password data is not valid", e.Name)
	}
	if e.TOTPEnabled && len(e.TOTPSecret) == 0 {
		return fmt.Errorf("account %q: two-factor is on but has no secret", e.Name)
	}
	if len(e.RecoveryCode) > 32 {
		return fmt.Errorf("account %q: too many recovery codes", e.Name)
	}
	for _, c := range e.RecoveryCode {
		if len(c.Hash) != 32 {
			return fmt.Errorf("account %q: a recovery code is not valid", e.Name)
		}
	}
	return nil
}

// ImportAccounts adds or updates accounts from a configuration file; with replace the other accounts are removed.
// actor is the account making the request: it is never changed or removed (it would end the caller's own session).
// An account without password data in the file is created with a password nobody knows (so nobody can log in as it)
// and an existing account without it is left as it is; either way the administrator sets the password with
// `nodo-agent passwd`.
// The result must keep at least one enabled administrator or nothing is changed. With dryRun nothing is written.
func (s *Store) ImportAccounts(list []AccountExport, replace bool, actor string, dryRun bool) (AccountPlan, error) {
	plan, err := s.importAccounts(list, replace, actor, dryRun)
	if err == nil && !dryRun {
		s.told(plan.Removed...)
	}
	return plan, err
}

func (s *Store) importAccounts(list []AccountExport, replace bool, actor string, dryRun bool) (AccountPlan, error) {
	var plan AccountPlan
	seen := map[string]bool{}
	for _, e := range list {
		if err := e.validate(); err != nil {
			return plan, err
		}
		if seen[e.Name] {
			return plan, fmt.Errorf("account %q is repeated", e.Name)
		}
		seen[e.Name] = true
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.refresh()
	// A custom role must exist on this Nodo: roles are not part of the account export.
	for _, e := range list {
		if !s.assignable(e.Role) {
			return plan, fmt.Errorf("account %q: %w", e.Name, ErrBadRole)
		}
	}

	next := make([]account, 0, len(s.accounts)+len(list))
	index := map[string]int{}
	for _, a := range s.accounts {
		if replace && !seen[a.Name] && a.Name != actor {
			plan.Removed = append(plan.Removed, a.Name)
			continue
		}
		index[a.Name] = len(next)
		next = append(next, a)
	}
	for _, e := range list {
		i, exists := index[e.Name]
		switch {
		case exists && e.Name == actor:
			plan.Skipped = append(plan.Skipped, e.Name)
			plan.Warnings = append(plan.Warnings, fmt.Sprintf("account %q is the one making this request and was not changed", e.Name))
		case exists && !e.hasPassword():
			plan.Skipped = append(plan.Skipped, e.Name)
		case exists:
			a := next[i]
			fillAccount(&a, e)
			a.Epoch = next[i].Epoch + 1 // the sessions of the old password end
			next[i] = a
			plan.Updated = append(plan.Updated, e.Name)
		default:
			a := account{Name: e.Name}
			if e.hasPassword() {
				fillAccount(&a, e)
			} else {
				// Nobody knows the password of this random hash: the account cannot be used until one is set.
				salt, hash := make([]byte, 16), make([]byte, 32)
				if _, err := rand.Read(salt); err != nil {
					return plan, err
				}
				if _, err := rand.Read(hash); err != nil {
					return plan, err
				}
				a.Salt, a.Hash, a.Iterations = salt, hash, 1
				a.Role, a.Disabled, a.Created = e.Role, e.Disabled, s.now().Unix()
				plan.Warnings = append(plan.Warnings, fmt.Sprintf("account %q has no password in the file: nobody can log in with it until you set one (nodo-agent passwd, or reset it from Users)", e.Name))
			}
			index[e.Name] = len(next)
			next = append(next, a)
			plan.Created = append(plan.Created, e.Name)
		}
	}
	admins := 0
	for _, a := range next {
		if a.role() == RoleAdmin && !a.Disabled {
			admins++
		}
	}
	if admins == 0 {
		return plan, errors.New("the accounts of the file would leave no enabled administrator")
	}
	if dryRun || len(plan.Created)+len(plan.Updated)+len(plan.Removed) == 0 {
		return plan, nil
	}
	prev := s.accounts
	s.accounts = next
	if err := s.save(); err != nil {
		s.accounts = prev
		return plan, err
	}
	return plan, nil
}

func fillAccount(a *account, e AccountExport) {
	a.Salt, a.Iterations, a.Hash = e.Salt, e.Iterations, e.Hash
	a.Role, a.Disabled, a.Created = e.Role, e.Disabled, e.Created
	a.TOTPSecret, a.TOTPEnabled, a.TOTPLastStep = e.TOTPSecret, e.TOTPEnabled, 0
	a.Recovery = nil
	for _, c := range e.RecoveryCode {
		a.Recovery = append(a.Recovery, recoveryCode(c))
	}
}
