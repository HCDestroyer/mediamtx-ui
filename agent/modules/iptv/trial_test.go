package iptv

import (
	"errors"
	"testing"
	"time"
)

func TestAResellerOpensFreeTrialLinesUpToItsDailyLimit(t *testing.T) {
	m, _ := newModule(t)
	pkg := seed(t, m, 1).PackageID
	if _, err := m.store.PutReseller(Reseller{Username: "pedro", TrialsPerDay: 2, Packages: []ResellerPackage{{ID: pkg, Credits: 3}}}); err != nil {
		t.Fatal(err)
	}
	if _, err := m.store.TopUp("pedro", 3, "", "sara"); err != nil {
		t.Fatal(err)
	}
	now := m.store.now()
	v, err := m.store.Trial("pedro", Sale{Username: "prueba1", Password: "clave-prueba-1", PackageID: pkg})
	if err != nil {
		t.Fatal(err)
	}
	if v.Owner != "pedro" || v.ExpiresAt < now.Add(23*time.Hour).Unix() || v.ExpiresAt > now.Add(25*time.Hour).Unix() {
		t.Fatalf("a 24-hour line of the reseller: %+v", v)
	}
	r, _ := m.store.Reseller("pedro")
	if r.Credits != 3 || r.TrialsUsed != 1 || r.Lines != 1 {
		t.Fatalf("free, counted: %+v", r)
	}

	// A package it does not sell is refused, and so is the third trial of the day.
	if _, err := m.store.Trial("pedro", Sale{Username: "prueba2", Password: "clave-prueba-2", PackageID: pkg + 99}); !errors.Is(err, ErrNotForSale) {
		t.Fatalf("not for sale: %v", err)
	}
	if _, err := m.store.Trial("pedro", Sale{Username: "prueba2", Password: "clave-prueba-2", PackageID: pkg}); err != nil {
		t.Fatal(err)
	}
	if _, err := m.store.Trial("pedro", Sale{Username: "prueba3", Password: "clave-prueba-3", PackageID: pkg}); !errors.Is(err, ErrTrialCap) {
		t.Fatalf("over the daily trials: %v", err)
	}

	// Renewing a trial pays for it and makes it a normal line.
	paid, err := m.store.Extend("pedro", v.ID, Term{Months: 1}, 0)
	if err != nil || paid.ExpiresAt <= v.ExpiresAt {
		t.Fatalf("renewing a trial: %v %+v", err, paid)
	}
	if r, _ := m.store.Reseller("pedro"); r.Credits != 0 {
		t.Fatalf("renewing pays: %+v", r)
	}

	// A reseller without trials cannot open one.
	if _, err := m.store.PutReseller(Reseller{Username: "luis", Packages: []ResellerPackage{{ID: pkg, Credits: 1}}}); err != nil {
		t.Fatal(err)
	}
	if _, err := m.store.Trial("luis", Sale{Username: "prueba4", Password: "clave-prueba-4", PackageID: pkg}); !errors.Is(err, ErrTrialCap) {
		t.Fatalf("no trials: %v", err)
	}
}

func TestAnEndedTrialIsRemovedDaysLaterUnlessRenewed(t *testing.T) {
	m, _ := newModule(t)
	pkg := seed(t, m, 1).PackageID
	now := time.Now()
	m.store.now = func() time.Time { return now }
	if _, err := m.store.PutReseller(Reseller{Username: "pedro", MaxLines: 2, TrialsPerDay: 5, Packages: []ResellerPackage{{ID: pkg, Credits: 1}}}); err != nil {
		t.Fatal(err)
	}
	if _, err := m.store.TopUp("pedro", 1, "", "sara"); err != nil {
		t.Fatal(err)
	}
	dead, err := m.store.Trial("pedro", Sale{Username: "prueba-muerta", Password: "clave-prueba-1", PackageID: pkg})
	if err != nil || !dead.Trial {
		t.Fatalf("trial: %v %+v", err, dead)
	}
	kept, err := m.store.Trial("pedro", Sale{Username: "prueba-vendida", Password: "clave-prueba-2", PackageID: pkg})
	if err != nil {
		t.Fatal(err)
	}
	if kept, err = m.store.Extend("pedro", kept.ID, Term{Months: 1}, 0); err != nil || kept.Trial {
		t.Fatalf("renewing ends the trial: %v %+v", err, kept)
	}

	// Two days after it ended the reseller can still renew it.
	now = now.Add(trialHours*time.Hour + 2*24*time.Hour)
	if gone, _ := m.store.EndedTrials(); len(gone) != 0 {
		t.Fatalf("removed too soon: %+v", gone)
	}
	// After trialKeep it goes, and frees the reseller's cap.
	now = now.Add(2 * 24 * time.Hour)
	m.removeEndedTrials()
	if _, err := m.store.Subscriber(dead.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("the ended trial stays: %v", err)
	}
	if _, err := m.store.Subscriber(kept.ID); err != nil {
		t.Fatalf("the renewed line went: %v", err)
	}
	r, _ := m.store.Reseller("pedro")
	if r.Lines != 1 || r.TrialsUsed != 0 {
		t.Fatalf("cap freed: %+v", r)
	}
	moves, _ := m.store.ResellerMoves("pedro", 1)
	if len(moves) != 1 || moves[0].Reason != MoveTrialGone || moves[0].Line != "prueba-muerta" {
		t.Fatalf("the reseller sees why: %+v", moves)
	}
}
