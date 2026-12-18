package iptv

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"nodo/agent/internal/module"
)

func TestStandingPaysTheOldestChargesFirst(t *testing.T) {
	moves := []Movement{
		{Kind: MoveCharge, Amount: 10000, At: 1},
		{Kind: MoveCharge, Amount: 10000, At: 2},
		{Kind: MovePayment, Amount: 15000, At: 3},
		{Kind: MoveAdjust, Amount: -1000, At: 4},
	}
	balance, unpaid := standing(moves)
	if balance != 4000 || len(unpaid) != 1 || unpaid[0].At != 2 || unpaid[0].Amount != 4000 {
		t.Fatalf("balance %d, unpaid %+v", balance, unpaid)
	}
	if b, u := standing(append(moves, Movement{Kind: MovePayment, Amount: 5000, At: 5})); b != -1000 || len(u) != 0 {
		t.Fatalf("a credit: %d %+v", b, u)
	}
}

// billingAPI serves the module's admin routes with nobody to check, as the API does for an operator.
func billingAPI(t *testing.T, m *Module) func(method, path string, body any) (int, Billing) {
	mux := http.NewServeMux()
	pass := func(h http.HandlerFunc) http.HandlerFunc { return h }
	m.Routes(module.Router{Mux: mux, Auth: pass, Operator: pass, Admin: pass, Support: pass})
	return func(method, path string, body any) (int, Billing) {
		t.Helper()
		var buf bytes.Buffer
		if body != nil {
			_ = json.NewEncoder(&buf).Encode(body)
		}
		req := httptest.NewRequest(method, path, &buf)
		req = req.WithContext(module.WithActor(req.Context(), "sara"))
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, req)
		var b Billing
		_ = json.Unmarshal(w.Body.Bytes(), &b)
		return w.Code, b
	}
}

func TestASubscriberGoesOverdueThenCutAndBackWhenItPays(t *testing.T) {
	m, _ := newModule(t)
	m.haltOutbox()
	sub := seed(t, m, 1)
	loc := time.Local
	now := time.Date(2027, 1, 10, 9, 0, 0, 0, loc)
	m.store.now = func() time.Time { return now }
	if _, err := m.store.SetPackagePrice(sub.PackageID, 15000); err != nil {
		t.Fatal(err)
	}
	call := billingAPI(t, m)
	base := "/api/v1/iptv/subscribers/" + itoa(int(sub.ID))

	// Cycle day 15, 5 days of grace: nothing is charged before the 15th.
	code, b := call(http.MethodPut, base+"/billing", map[string]int{"day": 15, "grace": 5})
	if code != http.StatusOK || !b.Enabled || b.Balance != 0 || b.Status != BillUpToDate || b.Price != 15000 {
		t.Fatalf("%d %+v", code, b)
	}
	if want := time.Date(2027, 1, 15, 0, 0, 0, 0, loc).Unix(); b.NextAt != want {
		t.Fatalf("next charge %d, want %d", b.NextAt, want)
	}

	// The 15th: charged, overdue while the grace lasts; the TV reminds and the channels go on.
	now = time.Date(2027, 1, 15, 8, 0, 0, 0, loc)
	m.billAll()
	got, _ := m.store.Subscriber(sub.ID)
	b, _ = m.store.BillingOf(got)
	if b.Balance != 15000 || b.Status != BillOverdue || !got.Overdue || got.State != StateActive {
		t.Fatalf("after the cycle day: %+v %+v", b, got)
	}
	m.billAll() // the same cycle is never charged twice
	if b, _ = m.store.BillingOf(got); b.Balance != 15000 {
		t.Fatalf("charged twice: %d", b.Balance)
	}
	st := m.statement(t.Context(), got)
	if st.Screen != ScreenReminder || st.Balance != "150.00" || st.Currency != "GTQ" || len(st.Invoices) != 1 || st.Invoices[0].DueDate != "2027-01-15" {
		t.Fatalf("statement %+v", st)
	}

	// Grace over: Nodo cuts the subscriber.
	now = time.Date(2027, 1, 20, 0, 0, 1, 0, loc)
	m.billAll()
	got, _ = m.store.Subscriber(sub.ID)
	b, _ = m.store.BillingOf(got)
	if got.State != StateCut || got.Overdue || !b.AutoCut || b.Status != BillCut || m.store.CanWatch(got) {
		t.Fatalf("after the grace days: %+v %+v", b, got)
	}

	// A part payment does not bring it back; the rest does, at once.
	if code, b = call(http.MethodPost, base+"/movements", Movement{Kind: MovePayment, Amount: 5000, Method: "efectivo"}); code != http.StatusCreated || b.Balance != 10000 || b.Status != BillCut {
		t.Fatalf("part payment: %d %+v", code, b)
	}
	if code, b = call(http.MethodPost, base+"/movements", Movement{Kind: MovePayment, Amount: 10000, Method: "deposito", Note: "boleta 1234"}); code != http.StatusCreated || b.Balance != 0 || b.Status != BillUpToDate || b.AutoCut {
		t.Fatalf("payment: %d %+v", code, b)
	}
	got, _ = m.store.Subscriber(sub.ID)
	if got.State != StateActive || got.Overdue {
		t.Fatalf("not back after paying: %+v", got)
	}
	if b.Movements[0].Actor != "sara" || b.Movements[0].Method != "deposito" || b.Movements[0].Note != "boleta 1234" {
		t.Fatalf("payment line %+v", b.Movements[0])
	}

	// A cut made by hand stays, even with nothing owed.
	got.State = StateCut
	if _, err := m.store.UpdateSubscriber(got); err != nil {
		t.Fatal(err)
	}
	m.billAll()
	if again, _ := m.store.Subscriber(sub.ID); again.State != StateCut {
		t.Fatal("billing lifted a cut made by hand")
	}

	// The month's collections: one charge, two payments by different means, nothing owed now.
	from, to, ok := monthBounds("2027-01", now)
	if !ok {
		t.Fatal("month not parsed")
	}
	rep, err := m.store.Report(from, to)
	if err != nil {
		t.Fatal(err)
	}
	if rep.From != "2027-01-01" || rep.To != "2027-01-31" || rep.Charged != 15000 || rep.Paid != 15000 || rep.ByMethod["efectivo"] != 5000 ||
		rep.ByMethod["deposito"] != 10000 || rep.Billed != 1 || rep.Owed != 0 || len(rep.Lines) != 3 || rep.Lines[0].Username != sub.Username {
		t.Fatalf("report %+v", rep)
	}
	if from, to, _ = monthBounds("2026-12", now); true {
		if rep, _ = m.store.Report(from, to); len(rep.Lines) != 0 || rep.Charged != 0 {
			t.Fatalf("a month with nothing: %+v", rep)
		}
	}
	if _, _, ok := monthBounds("enero", now); ok {
		t.Fatal("a bad month was accepted")
	}

	// Bad input.
	if code, _ := call(http.MethodPost, base+"/movements", Movement{Kind: MovePayment, Amount: 0}); code != http.StatusBadRequest {
		t.Fatalf("zero payment: %d", code)
	}
	if code, _ := call(http.MethodPost, base+"/movements", Movement{Kind: MoveAdjust, Amount: -500}); code != http.StatusBadRequest {
		t.Fatalf("adjustment without a reason: %d", code)
	}
	if code, _ := call(http.MethodPut, base+"/billing", map[string]int{"day": 31}); code != http.StatusBadRequest {
		t.Fatalf("day 31: %d", code)
	}
}

func TestStoppingBillingLiftsNodosCut(t *testing.T) {
	m, _ := newModule(t)
	m.haltOutbox()
	sub := seed(t, m, 1)
	now := time.Date(2027, 3, 1, 12, 0, 0, 0, time.Local)
	m.store.now = func() time.Time { return now }
	_, _ = m.store.SetPackagePrice(sub.PackageID, 9900)
	call := billingAPI(t, m)
	base := "/api/v1/iptv/subscribers/" + itoa(int(sub.ID))
	if code, _ := call(http.MethodPut, base+"/billing", map[string]int{"day": 1, "grace": 0}); code != http.StatusOK {
		t.Fatal(code)
	}
	got, _ := m.store.Subscriber(sub.ID)
	if got.State != StateCut {
		t.Fatalf("no grace: cut at once, got %s", got.State)
	}
	if code, b := call(http.MethodPut, base+"/billing", map[string]int{"day": 0}); code != http.StatusOK || b.Enabled || b.Balance != 9900 {
		t.Fatalf("%d %+v", code, b)
	}
	if got, _ = m.store.Subscriber(sub.ID); got.State != StateActive || got.Overdue {
		t.Fatalf("still cut after stopping billing: %+v", got)
	}
}
