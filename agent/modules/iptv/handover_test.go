package iptv

import (
	"errors"
	"testing"
)

func TestTheOperatorHandsALineToAResellerAndBack(t *testing.T) {
	m, _ := newModule(t)
	line := seed(t, m, 1)
	if _, err := m.store.PutReseller(Reseller{Username: "pedro", MaxLines: 1}); err != nil {
		t.Fatal(err)
	}
	if _, err := m.store.PutReseller(Reseller{Username: "luis", Disabled: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := m.store.TopUp("pedro", 7, "", "sara"); err != nil {
		t.Fatal(err)
	}

	v, err := m.store.HandOver(line.ID, "pedro", "sara")
	if err != nil || v.Owner != "pedro" {
		t.Fatalf("hand over: %v %q", err, v.Owner)
	}
	r, _ := m.store.Reseller("pedro")
	if r.Credits != 7 || r.Lines != 1 {
		t.Fatalf("no credits move, the line counts: %+v", r)
	}
	moves, _ := m.store.ResellerMoves("pedro", 10)
	if len(moves) == 0 || moves[0].Reason != MoveHandOver || moves[0].Delta != 0 || moves[0].Actor != "sara" {
		t.Fatalf("the reseller's history shows it: %+v", moves)
	}

	// A disabled reseller, an unknown one and a full one are refused; nothing changes.
	if _, err := m.store.HandOver(line.ID, "luis", "sara"); !errors.Is(err, ErrResellerOff) {
		t.Fatalf("disabled reseller: %v", err)
	}
	if _, err := m.store.HandOver(line.ID, "nadie", "sara"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown reseller: %v", err)
	}
	other, err := m.store.CreateSubscriber(Subscriber{Username: "otra", Password: "clave-otra", Kind: KindHome, State: StateActive, Screens: 1}, true)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.store.HandOver(other.ID, "pedro", "sara"); !errors.Is(err, ErrLineCap) {
		t.Fatalf("over the cap: %v", err)
	}
	if v, _ := m.store.Subscriber(line.ID); v.Owner != "pedro" {
		t.Fatalf("a refused hand-over keeps the owner: %q", v.Owner)
	}

	// Back to the operator.
	if v, err := m.store.HandOver(line.ID, "", "sara"); err != nil || v.Owner != "" {
		t.Fatalf("back to the operator: %v %q", err, v.Owner)
	}
	if r, _ := m.store.Reseller("pedro"); r.Lines != 0 {
		t.Fatalf("the reseller lost the line: %+v", r)
	}
}

func TestTheOperatorFiltersSubscribersByWhoHoldsThem(t *testing.T) {
	m, _ := newModule(t)
	own := seed(t, m, 1)
	if _, err := m.store.PutReseller(Reseller{Username: "pedro"}); err != nil {
		t.Fatal(err)
	}
	sold, err := m.store.CreateSubscriber(Subscriber{Username: "de-pedro", Password: "clave-de-pedro", Kind: KindHome, State: StateActive, Screens: 1}, true)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.store.HandOver(sold.ID, "pedro", "sara"); err != nil {
		t.Fatal(err)
	}
	for holder, want := range map[string]int64{"pedro": sold.ID, HolderResellers: sold.ID, HolderOperator: own.ID} {
		v, err := m.store.Subscribers(SubscriberFilter{Holder: holder})
		if err != nil || len(v) != 1 || v[0].ID != want {
			t.Errorf("%s: %v %+v", holder, err, v)
		}
	}
	if v, _ := m.store.Subscribers(SubscriberFilter{}); len(v) != 2 {
		t.Errorf("all: %d", len(v))
	}
}
