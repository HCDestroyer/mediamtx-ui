package auth

import (
	"slices"
	"testing"
	"time"
)

func TestWhatWaitsForADeletedAccountIsTold(t *testing.T) {
	s, _ := open(t)
	t.Cleanup(func() { _ = s.Close() })
	now := time.Unix(1_700_000_000, 0)
	s.now = func() time.Time { now = now.Add(time.Minute); return now }
	if s.Chief() != "" || s.Has("jefe") {
		t.Fatal("nobody is here yet")
	}
	_ = s.Create("jefe", "correct horse")
	_ = s.Add("ana", "correct horse", RoleOperator)
	_ = s.Add("beto", "correct horse", RoleAdmin)
	var gone []string
	s.OnRemove(func(name string) {
		gone = append(gone, name)
		if s.Has(name) { // it may ask the store: it is not locked
			t.Errorf("%s is still here", name)
		}
	})
	if s.Chief() != "jefe" || !s.Has("ana") {
		t.Fatalf("chief %q", s.Chief())
	}
	if err := s.Remove("nadie"); err == nil || len(gone) != 0 {
		t.Fatalf("%v %v", err, gone)
	}
	if err := s.Remove("ana"); err != nil {
		t.Fatal(err)
	}
	off := true
	if err := s.Update("jefe", nil, &off); err != nil || s.Chief() != "beto" || !s.Has("jefe") {
		t.Fatalf("%v, chief %q", err, s.Chief())
	}
	file := []AccountExport{{Name: "beto", Role: RoleAdmin}}
	if _, err := s.ImportAccounts(file, true, "beto", true); err != nil || len(gone) != 1 {
		t.Fatalf("a rehearsal told: %v %v", err, gone)
	}
	if _, err := s.ImportAccounts(file, true, "beto", false); err != nil || !slices.Equal(gone, []string{"ana", "jefe"}) {
		t.Fatalf("%v %v", err, gone)
	}
}
