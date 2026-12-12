package auth

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func TestAccountsTravelWithTheirPasswordAndTwoFactor(t *testing.T) {
	Iterations = 1000
	a, _ := Open(t.TempDir())
	_ = a.Create("root", "correct horse")
	secret, _, err := a.SetupTOTP("root", "Nodo")
	if err != nil {
		t.Fatal(err)
	}
	code, _ := TOTPCode(secret, time.Now())
	recovery, err := a.EnableTOTP("root", code)
	if err != nil || len(recovery) == 0 {
		t.Fatalf("2fa: %v", err)
	}
	b, _ := Open(t.TempDir())
	exported := a.ExportAccounts(true)
	if _, err := b.ImportAccounts(exported, true, "", false); err != nil {
		t.Fatal(err)
	}
	if _, challenge, err := b.Login("root", "correct horse"); !errors.Is(err, ErrNeeds2FA) || challenge == "" {
		t.Fatalf("the copy must ask for the second factor: %q %v", challenge, err)
	}
	if got := b.ExportAccounts(true); len(got) != 1 || len(got[0].RecoveryCode) != len(recovery) {
		t.Fatalf("recovery codes lost: %+v", got)
	}
	// Without secrets the file holds no hash at all.
	for _, e := range a.ExportAccounts(false) {
		if len(e.Hash) != 0 || len(e.Salt) != 0 || len(e.TOTPSecret) != 0 || len(e.RecoveryCode) != 0 {
			t.Fatalf("secret in %+v", e)
		}
	}
}

func TestImportNeverTouchesTheCallerOrTheLastAdministrator(t *testing.T) {
	Iterations = 1000
	a, _ := Open(t.TempDir())
	_ = a.Create("root", "correct horse")
	_ = a.Add("vera", "viewer password!", RoleViewer)
	file := []AccountExport{{Name: "root", Role: RoleViewer, Disabled: true}, {Name: "nuevo", Role: RoleAdmin}}
	plan, err := a.ImportAccounts(file, true, "root", false)
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Skipped) != 1 || len(plan.Removed) != 1 || plan.Removed[0] != "vera" || len(plan.Created) != 1 {
		t.Fatalf("plan %+v", plan)
	}
	if u, _ := a.Get("root"); u.Role != RoleAdmin || u.Disabled {
		t.Fatalf("the caller was changed: %+v", u)
	}
	// A file that leaves no enabled administrator is refused and nothing changes.
	if _, err := a.ImportAccounts([]AccountExport{{Name: "solo", Role: RoleViewer}}, true, "", false); err == nil || !strings.Contains(err.Error(), "administrator") {
		t.Fatalf("err = %v", err)
	}
	if _, ok := a.Get("root"); !ok {
		t.Fatal("root was removed")
	}
	// Bad data is refused before anything is written.
	if _, err := a.ImportAccounts([]AccountExport{{Name: "x", Role: "boss"}}, false, "", false); err == nil {
		t.Fatal("bad role accepted")
	}
	if _, err := a.ImportAccounts([]AccountExport{{Name: "x", Role: RoleAdmin, Hash: []byte{1}, Salt: []byte("12345678"), Iterations: 1000}}, false, "", false); err == nil {
		t.Fatal("bad hash accepted")
	}
}
