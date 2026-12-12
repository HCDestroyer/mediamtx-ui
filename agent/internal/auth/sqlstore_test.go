package auth

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func writeUsersJSON(t *testing.T, dir string, accounts []account) {
	t.Helper()
	raw, _ := json.Marshal(usersDoc{Version: 1, Accounts: accounts})
	if err := os.WriteFile(filepath.Join(dir, usersFile), raw, 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestFreshDirectoryCreatesPrivateDatabase(t *testing.T) {
	s, dir := open(t)
	if s.HasAccounts() {
		t.Fatal("accounts in a fresh dir")
	}
	_ = s.Create("admin", "correct horse")
	for _, suffix := range []string{"", "-wal", "-shm"} {
		info, err := os.Stat(filepath.Join(dir, dbFile+suffix))
		if err != nil {
			if suffix == "" {
				t.Fatal(err)
			}
			continue
		}
		if info.Mode().Perm() != 0o600 {
			t.Errorf("%s mode %v", dbFile+suffix, info.Mode().Perm())
		}
	}
	if _, err := os.Stat(filepath.Join(dir, usersFile)); err == nil {
		t.Error("users.json must not be created any more")
	}
}

func TestMigrationFromUsersJSON(t *testing.T) {
	dir := t.TempDir()
	hashed, _ := hashPassword("admin", "correct horse")
	hashed.Role, hashed.Created, hashed.LastLogin = "admin", 100, 200
	hashed.TOTPSecret, hashed.TOTPEnabled, hashed.TOTPLastStep = []byte("0123456789abcdefghij"), true, 55
	hashed.Recovery = []recoveryCode{{Hash: []byte("h1")}, {Hash: []byte("h2"), Used: true}}
	op, _ := hashPassword("ops", "operator pass")
	op.Role, op.Disabled = "operator", true
	old, _ := hashPassword("legacy", "legacy password") // created before roles existed: empty role
	writeUsersJSON(t, dir, []account{hashed, op, old})
	exp := time.Now().Add(time.Hour).Unix()
	rev, _ := json.Marshal(map[string]int64{"live": exp, "dead": 1})
	_ = os.WriteFile(filepath.Join(dir, revokedFile), rev, 0o600)
	before, _ := os.ReadFile(filepath.Join(dir, usersFile))

	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Verify("admin", "correct horse"); err != nil { // Verify checks the password only
		t.Fatalf("verify: %v", err)
	}
	if _, err := s.Verify("legacy", "legacy password"); err != nil {
		t.Fatalf("hash no longer verifies: %v", err)
	}
	got := s.accounts
	if len(got) != 3 || got[0].Name != "admin" || got[1].Name != "ops" || got[2].Name != "legacy" {
		t.Fatalf("order/contents: %+v", got)
	}
	a := got[0]
	if a.Role != "admin" || a.Created != 100 || !a.TOTPEnabled || a.TOTPLastStep != 55 || string(a.TOTPSecret) != "0123456789abcdefghij" ||
		len(a.Recovery) != 2 || !a.Recovery[1].Used || string(a.Recovery[0].Hash) != "h1" {
		t.Fatalf("admin: %+v", a)
	}
	if !got[1].Disabled || got[1].Role != "operator" {
		t.Fatalf("ops: %+v", got[1])
	}
	if s.Role("legacy") != "admin" {
		t.Fatalf("legacy role: %q", s.Role("legacy"))
	}
	if s.revoked["live"] != exp || s.revoked["dead"] != 0 {
		t.Fatalf("revoked: %v", s.revoked)
	}
	after, err := os.ReadFile(filepath.Join(dir, usersFile))
	if err != nil || string(after) != string(before) {
		t.Fatal("users.json must stay untouched as a backup")
	}
	if _, err := os.Stat(filepath.Join(dir, revokedFile)); err != nil {
		t.Fatal("revoked.json must stay")
	}
}

func TestMigrationRunsOnceAndNeverReimports(t *testing.T) {
	dir := t.TempDir()
	a, _ := hashPassword("admin", "correct horse")
	a.Role = "admin"
	writeUsersJSON(t, dir, []account{a})
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	s.Close()
	// Remove every account, then reopen: the stale users.json must not bring the account back.
	s, _ = Open(dir)
	if err := s.Remove("admin"); err == nil {
		t.Log("removed")
	}
	s.mu.Lock()
	s.accounts = nil
	_ = s.save()
	s.mu.Unlock()
	s.Close()
	s, err = Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if s.HasAccounts() {
		t.Fatal("stale users.json was imported again")
	}
	// Edits made to users.json after the migration are ignored too.
	writeUsersJSON(t, dir, []account{a, a})
	s.refresh()
	if s.HasAccounts() {
		t.Fatal("users.json is only a backup after the migration")
	}
}

func TestCorruptUsersJSONFailsOpenAndChangesNothing(t *testing.T) {
	dir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir, usersFile), []byte("{not json"), 0o600)
	if _, err := Open(dir); err == nil || !strings.Contains(err.Error(), "users.json") {
		t.Fatalf("got %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, dbFile)); err == nil {
		t.Fatal("the database must not be created when users.json is corrupt")
	}
	raw, _ := os.ReadFile(filepath.Join(dir, usersFile))
	if string(raw) != "{not json" {
		t.Fatal("users.json modified")
	}
}

func TestSecondProcessChangeIsSeenByRefresh(t *testing.T) {
	s, dir := open(t)
	_ = s.Create("admin", "correct horse")
	epoch, _ := s.Verify("admin", "correct horse")
	token, _ := s.Issue("admin", epoch)
	if _, ok := s.Check(token); !ok {
		t.Fatal("token rejected")
	}
	// The `passwd` command opens its own Store on the same directory.
	other, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	if err := other.Set("admin", "brand new password"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Verify("admin", "brand new password"); err != nil {
		t.Fatalf("running agent did not see the new password: %v", err)
	}
	if _, ok := s.Check(token); ok {
		t.Fatal("old sessions must end after a password change by another process")
	}
	// And the reverse direction: a new account added by the agent shows up in the other store.
	if err := s.Add("ops", "operator pass", "operator"); err != nil {
		t.Fatal(err)
	}
	if _, ok := other.Get("ops"); !ok {
		t.Fatal("second store did not see the new account")
	}
}

func TestFailedTransactionKeepsPreviousState(t *testing.T) {
	s, dir := open(t)
	_ = s.Create("admin", "correct horse")
	_ = s.Add("ops", "operator pass", "operator")
	tx, err := s.db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	if err := writeAccounts(tx, []account{{Name: "only"}}); err != nil {
		t.Fatal(err)
	}
	_ = tx.Rollback() // as if the process died before COMMIT
	s.Close()
	again, _ := Open(dir)
	if len(again.Users()) != 2 {
		t.Fatalf("partial write visible: %v", again.Users())
	}
	// A save that fails half way (bad row) must not apply the earlier rows.
	again.mu.Lock()
	again.accounts[0].Role = "viewer"
	again.accounts = append(again.accounts, account{Name: "x", Recovery: []recoveryCode{{Hash: nil}}})
	_, _ = again.db.Exec(`CREATE TRIGGER boom BEFORE INSERT ON accounts WHEN NEW.name = 'x' BEGIN SELECT RAISE(ABORT, 'boom'); END`)
	err = again.save()
	again.mu.Unlock()
	if err == nil {
		t.Fatal("expected failure")
	}
	again.Close()
	third, _ := Open(dir)
	if third.Role("admin") != "admin" || len(third.Users()) != 2 {
		t.Fatal("failed save left a half-written set")
	}
}

func TestRevokedSessionsSurviveReopenAndExpire(t *testing.T) {
	s, dir := open(t)
	_ = s.Create("admin", "correct horse")
	epoch, _ := s.Verify("admin", "correct horse")
	token, _ := s.Issue("admin", epoch)
	s.Revoke(token)
	if _, ok := s.Check(token); ok {
		t.Fatal("revoked token accepted")
	}
	s.Close()
	again, _ := Open(dir)
	if _, ok := again.Check(token); ok {
		t.Fatal("revocation lost after reopening")
	}
	again.Close()
	later, _ := Open(dir)
	later.now = func() time.Time { return time.Now().Add(SessionTTL + time.Minute) }
	if err := later.reload(); err != nil {
		t.Fatal(err)
	}
	if len(later.revoked) != 0 {
		t.Fatalf("expired revocations kept: %v", later.revoked)
	}
}

func TestConcurrentUse(t *testing.T) {
	s, dir := open(t)
	_ = s.Create("admin", "correct horse")
	other, _ := Open(dir) // a second process: reads while the agent writes (writers are serialised per process)
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			other.Users()
			name := fmt.Sprintf("user%d", i)
			st := s
			if err := st.Add(name, "operator pass", "operator"); err != nil {
				t.Errorf("add %s: %v", name, err)
				return
			}
			for j := 0; j < 5; j++ {
				epoch, err := st.Verify(name, "operator pass")
				if err != nil {
					t.Errorf("verify %s: %v", name, err)
					return
				}
				tok, _ := st.Issue(name, epoch)
				if _, ok := st.Check(tok); !ok {
					t.Errorf("check %s", name)
				}
				st.Revoke(tok)
			}
		}(i)
	}
	for i := 0; i < 20; i++ {
		other.Users() // concurrent reads through the other connection
	}
	wg.Wait()
	s.refresh()
	if n := len(s.Users()); n != 9 {
		t.Fatalf("accounts: %d", n)
	}
}
