package iptv

import (
	"errors"
	"testing"
	"time"
)

func TestAResellerSellsByMonthsUpToADateOrWithoutAnEnd(t *testing.T) {
	m, _ := newModule(t)
	base := seed(t, m, 1).PackageID
	full, err := m.store.PutPackage(Package{Name: "Completo", Screens: 3})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.store.PutReseller(Reseller{Username: "pedro", Packages: []ResellerPackage{{ID: base, Credits: 2}, {ID: full.ID, Credits: 5, Forever: 40}}}); err != nil {
		t.Fatal(err)
	}
	if _, err := m.store.TopUp("pedro", 100, "", "sara"); err != nil {
		t.Fatal(err)
	}
	now := m.store.now()
	credits := func() int64 { r, _ := m.store.Reseller("pedro"); return r.Credits }

	// Any number of months up to 36.
	a, err := m.store.Sell("pedro", Sale{Username: "dos-anios", Password: "clave-segura-1", PackageID: base, Term: Term{Months: 24}})
	if err != nil || a.ExpiresAt != now.AddDate(0, 24, 0).Unix() || credits() != 52 {
		t.Fatalf("24 months: %v %+v %d", err, a, credits())
	}
	// Up to a date: every month begun is charged, and the line ends on that date.
	until := now.AddDate(0, 1, 10).Unix()
	b, err := m.store.Sell("pedro", Sale{Username: "hasta-fecha", Password: "clave-segura-2", PackageID: base, Term: Term{Until: until}})
	if err != nil || b.ExpiresAt != until || credits() != 48 {
		t.Fatalf("up to a date: %v %+v %d", err, b, credits())
	}
	if _, err := m.store.Sell("pedro", Sale{Username: "fecha-vieja", Password: "clave-segura-3", PackageID: base, Term: Term{Until: now.Add(-time.Hour).Unix()}}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("a date already past: %v", err)
	}
	// Without an end: only a package the operator priced that way.
	if _, err := m.store.Sell("pedro", Sale{Username: "sin-fin-1", Password: "clave-segura-4", PackageID: base, Term: Term{Forever: true}}); !errors.Is(err, ErrNoForever) {
		t.Fatalf("not offered: %v", err)
	}
	c, err := m.store.Sell("pedro", Sale{Username: "sin-fin-2", Password: "clave-segura-5", PackageID: full.ID, Term: Term{Forever: true}})
	if err != nil || c.ExpiresAt != 0 || credits() != 8 {
		t.Fatalf("for good: %v %+v %d", err, c, credits())
	}
	if _, err := m.store.Extend("pedro", c.ID, Term{Months: 1}, 0); !errors.Is(err, ErrForeverLine) {
		t.Fatalf("renewing a line that never ends: %v", err)
	}
	// Renewing onto a dearer package charges that package, plus the difference for the two months begun still left.
	if _, err := m.store.Extend("pedro", b.ID, Term{Months: 1}, full.ID); !errors.Is(err, ErrNoCredits) {
		t.Fatalf("11 credits with 8: %v", err)
	}
	if _, err := m.store.TopUp("pedro", 6, "", "sara"); err != nil {
		t.Fatal(err)
	}
	moved, err := m.store.Extend("pedro", b.ID, Term{Months: 1}, full.ID)
	if err != nil || moved.PackageID != full.ID || moved.ExpiresAt != time.Unix(until, 0).AddDate(0, 1, 0).Unix() || credits() != 3 {
		t.Fatalf("renewing onto another package: %v %+v %d", err, moved, credits())
	}
	moves, _ := m.store.ResellerMoves("pedro", 10)
	if moves[0].Line != "hasta-fecha · 1 mes + cambio de paquete" || moves[2].Line != "sin-fin-2 · sin vencimiento" || moves[4].Line != "dos-anios · 24 meses" {
		t.Fatalf("history: %+v", moves)
	}
}
