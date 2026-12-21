package dvb

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
)

func TestFileSaveLoadRoundTripAndMissingFile(t *testing.T) {
	dir := t.TempDir()
	f := OpenFile(dir)
	if got, err := f.Load(); err != nil || got != nil {
		t.Fatalf("a missing file means none yet: %v %v", got, err)
	}
	in := []Adapter{sat(11880, "V"), sat(12000, "H")}
	in[1].ID = "sat2"
	if err := f.Save(in); err != nil {
		t.Fatal(err)
	}
	got, err := f.Load()
	if err != nil || len(got) != 2 || got[0].ID != "sat1" || got[1].ID != "sat2" {
		t.Fatalf("%+v %v", got, err)
	}
	if left, _ := filepath.Glob(filepath.Join(dir, "dvb-*.tmp")); len(left) != 0 {
		t.Fatalf("temporary files left: %v", left)
	}
}

func TestFileLoadRejectsDamagedJSONAndSaveNeedsAFolder(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "dvb.json"), []byte("{broken"), 0o600)
	if _, err := OpenFile(dir).Load(); err == nil {
		t.Error("damaged JSON was accepted")
	}
	if err := OpenFile(filepath.Join(dir, "missing")).Save(nil); err == nil {
		t.Error("saving into a missing folder succeeded")
	}
}

func quietRegistry(persist func([]Adapter) error) *Registry {
	return NewRegistry(context.Background(), func(Adapter) (Device, error) { return nil, errors.New("no card") },
		slog.New(slog.NewTextHandler(io.Discard, nil)), persist)
}

func TestRestoreSkipsInvalidAdaptersAndHasFindsTheRest(t *testing.T) {
	r := quietRegistry(nil)
	bad := sat(11880, "V")
	bad.ID = "bad id!"
	r.Restore([]Adapter{sat(11880, "V"), bad})
	if !r.Has("sat1") || r.Has("bad id!") || r.Has("nope") {
		t.Fatalf("restored: %+v", r.List())
	}
}

func TestUpdateReplacesAndPersistsOrRollsBack(t *testing.T) {
	var saved []Adapter
	fail := false
	r := quietRegistry(func(l []Adapter) error {
		if fail {
			return errors.New("disk full")
		}
		saved = l
		return nil
	})
	if _, err := r.Create(sat(11880, "V")); err != nil {
		t.Fatal(err)
	}
	next := sat(12000, "H")
	v, err := r.Update(next)
	if err != nil || v.Adapter.Tune.FreqMHz != 12000 || len(saved) != 1 || saved[0].Tune.FreqMHz != 12000 {
		t.Fatalf("update: %+v %v saved=%+v", v, err, saved)
	}
	fail = true
	if _, err := r.Update(sat(13000, "V")); err == nil {
		t.Fatal("a failed save must fail the update")
	}
	if got := r.List()[0].Adapter.Tune.FreqMHz; got != 12000 {
		t.Fatalf("the failed update was kept: %d", got)
	}
	missing := sat(11880, "V")
	missing.ID = "other"
	if _, err := r.Update(missing); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown adapter: %v", err)
	}
	bad := sat(11880, "V")
	bad.Tune.System = "nope"
	if _, err := r.Update(bad); err == nil {
		t.Fatal("an invalid adapter was accepted")
	}
}

func TestCreateRollsBackWhenSavingFailsAndRefusesDuplicates(t *testing.T) {
	fail := true
	r := quietRegistry(func([]Adapter) error {
		if fail {
			return errors.New("disk full")
		}
		return nil
	})
	if _, err := r.Create(sat(11880, "V")); err == nil || r.Has("sat1") {
		t.Fatalf("a failed save must not leave the adapter: %v", err)
	}
	fail = false
	if _, err := r.Create(sat(11880, "V")); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Create(sat(11880, "V")); !errors.Is(err, ErrExists) {
		t.Fatalf("duplicate: %v", err)
	}
}
