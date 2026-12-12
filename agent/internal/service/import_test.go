package service

import (
	"errors"
	"testing"

	"nodo/agent/internal/media"
)

func importService(t *testing.T, id string, number int, enabled bool) Service {
	s := testService(freePort(t), freePort(t), freePort(t))
	s.ID, s.Name, s.Number, s.Enabled = id, id, number, enabled
	return s
}

func TestImportReplacesInOneStepAndSwapsNumbers(t *testing.T) {
	m, st := newManager(t)
	a, b, gone := importService(t, "a", 101, false), importService(t, "b", 102, false), importService(t, "gone", 103, true)
	for _, s := range []Service{a, b, gone} {
		if _, err := m.Create(s); err != nil {
			t.Fatal(err)
		}
	}
	// a and b swap numbers (impossible one by one), gone disappears, new starts.
	a.Number, b.Number = 102, 101
	fresh := importService(t, "new", 104, true)
	plan, err := m.ApplyImport([]Service{a, b, fresh}, true, media.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Created) != 1 || len(plan.Updated) != 2 || len(plan.Removed) != 1 || plan.Removed[0] != "gone" {
		t.Fatalf("plan %+v", plan)
	}
	if len(st.last) != 3 || m.Exists("gone") {
		t.Fatalf("persisted %d", len(st.last))
	}
	if v, _ := m.Get("new"); v.Status.State != "running" {
		t.Fatalf("new service state %q", v.Status.State)
	}
	if v, _ := m.Get("a"); v.Service.Number != 102 {
		t.Fatalf("a number %d", v.Service.Number)
	}
}

func TestImportWithABadEntryChangesNothing(t *testing.T) {
	m, st := newManager(t)
	a := importService(t, "a", 101, false)
	if _, err := m.Create(a); err != nil {
		t.Fatal(err)
	}
	bad := importService(t, "bad", 102, false)
	bad.Inputs[0].URL = "nope"
	renamed := a
	renamed.Name = "other"
	if _, err := m.ApplyImport([]Service{renamed, bad}, false, media.Config{}); err == nil {
		t.Fatal("a bad service was accepted")
	}
	dup := importService(t, "dup", 101, false) // same number as a
	if _, err := m.ApplyImport([]Service{dup}, false, media.Config{}); err == nil {
		t.Fatal("a repeated channel number was accepted")
	}
	st.fail = errors.New("disk full")
	if _, err := m.ApplyImport([]Service{importService(t, "c", 105, false)}, false, media.Config{}); err == nil || m.Exists("c") {
		t.Fatal("a failed save must not change the node")
	}
	if v, _ := m.Get("a"); v.Service.Name != "a" {
		t.Fatalf("a was changed: %q", v.Service.Name)
	}
}
