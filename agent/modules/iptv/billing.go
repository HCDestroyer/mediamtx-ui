package iptv

// Billing for the subscribers only Nodo has (plan §4.10); Argos bills the linked ones and Nodo only applies their
// state.
//
// A package has a price per cycle; a subscriber Nodo bills has a cycle day (1 to 28) and grace days. On the cycle day
// Nodo charges the package's price; payments (cash, deposit, transfer, registered at the front desk) and adjustments
// go to the same ledger, and the balance is what is still owed. Payments cover the oldest charges first, so the
// oldest charge not fully paid sets the due date:
//
//   - al día: nothing owed;
//   - moroso: a charge is due and the grace days have not passed: the channels go on and the TV reminds;
//   - corte: the grace days passed: Nodo cuts the subscriber (the server stops giving channels and the TV shows the
//     payment screen). A payment that covers the balance brings the subscriber back at once.
//
// Nodo only brings back a subscriber it cut itself: a cut made by hand stays until someone lifts it.

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"nodo/agent/internal/audit"
	"nodo/agent/internal/httpx"
	"nodo/agent/internal/module"
)

const (
	MoveCharge  = "cargo"
	MovePayment = "pago"
	MoveAdjust  = "ajuste"

	BillUpToDate = "al_dia"
	BillOverdue  = "moroso"
	BillCut      = "corte"

	maxGraceDays  = 60
	maxAmount     = 100_000_000 // cents: a million in the currency, far above any bill
	billingEvery  = 10 * time.Minute
	maxBackCycles = 36 // cycles charged at most when the agent was off for long
)

var payMethods = map[string]bool{"efectivo": true, "deposito": true, "transferencia": true, "tarjeta": true, "otro": true}

// Movement is a line of a subscriber's ledger. Amount is in cents: a charge or a payment is positive, an adjustment
// adds to the balance when positive and takes from it when negative.
type Movement struct {
	ID     int64  `json:"id"`
	Kind   string `json:"kind"`
	Amount int64  `json:"amount"`
	Period string `json:"period,omitempty"` // a charge: the cycle, YYYY-MM
	Method string `json:"method,omitempty"` // a payment: efectivo, deposito, transferencia, tarjeta, otro
	Note   string `json:"note,omitempty"`
	At     int64  `json:"at"`
	Actor  string `json:"actor,omitempty"` // who registered it; empty for Nodo's own charges
}

// Billing is a subscriber's billing as the panel shows it.
type Billing struct {
	Enabled bool   `json:"enabled"`
	Day     int    `json:"day,omitempty"`
	Grace   int    `json:"grace,omitempty"`
	Since   int64  `json:"since,omitempty"`
	Price   int64  `json:"price"`   // the package's price per cycle, in cents
	Balance int64  `json:"balance"` // owed (positive) or in favor (negative), in cents
	Status  string `json:"status"`
	DueAt   int64  `json:"dueAt,omitempty"`        // the oldest charge not fully paid
	CutAt   int64  `json:"cutAt,omitempty"`        // when the grace days of that charge end
	NextAt  int64  `json:"nextChargeAt,omitempty"` // the next cycle day
	AutoCut bool   `json:"autoCut,omitempty"`      // Nodo cut the subscriber for not paying
	// Movements are the latest lines, newest first.
	Movements []Movement `json:"movements"`
	// unpaid are the charges still owed, oldest first, with what is left of each.
	unpaid []Movement
}

type billingRow struct {
	Subscriber int64
	Day, Grace int
	Since      int64
	AutoCut    bool
}

// cycleDate is the cycle day of a month, at midnight in the agent's time zone.
func cycleDate(year int, month time.Month, day int, loc *time.Location) time.Time {
	return time.Date(year, month, day, 0, 0, 0, 0, loc)
}

func midnight(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, t.Location())
}

// standing works out the balance and the charges still owed from the ledger in order: payments and credits cover
// the oldest debts first.
func standing(moves []Movement) (balance int64, unpaid []Movement) {
	var pool int64
	var debts []Movement
	for _, mv := range moves {
		if mv.Kind == MoveCharge || (mv.Kind == MoveAdjust && mv.Amount > 0) {
			debts = append(debts, mv)
			balance += mv.Amount
			continue
		}
		amount := mv.Amount
		if amount < 0 {
			amount = -amount
		}
		pool += amount
		balance -= amount
	}
	for _, d := range debts {
		if pool >= d.Amount {
			pool -= d.Amount
			continue
		}
		d.Amount -= pool
		pool = 0
		unpaid = append(unpaid, d)
	}
	return balance, unpaid
}

// statusAt is the billing status at now.
func statusAt(balance int64, unpaid []Movement, grace int, now time.Time) (status string, dueAt, cutAt int64) {
	if balance <= 0 || len(unpaid) == 0 {
		return BillUpToDate, 0, 0
	}
	due := time.Unix(unpaid[0].At, 0).In(now.Location())
	cut := due.AddDate(0, 0, grace)
	if now.Before(cut) {
		return BillOverdue, due.Unix(), cut.Unix()
	}
	return BillCut, due.Unix(), cut.Unix()
}

// ---- store ----

func (s *Store) billingRow(id int64) (billingRow, bool, error) {
	var b billingRow
	var auto int
	err := s.db.QueryRow(`SELECT subscriber_id, day, grace, since, auto_cut FROM billing WHERE subscriber_id = ?`, id).
		Scan(&b.Subscriber, &b.Day, &b.Grace, &b.Since, &auto)
	if errors.Is(err, sql.ErrNoRows) {
		return b, false, nil
	}
	b.AutoCut = auto == 1
	return b, err == nil, err
}

func (s *Store) billingRows() ([]billingRow, error) {
	rows, err := s.db.Query(`SELECT subscriber_id, day, grace, since, auto_cut FROM billing ORDER BY subscriber_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []billingRow
	for rows.Next() {
		var b billingRow
		var auto int
		if err := rows.Scan(&b.Subscriber, &b.Day, &b.Grace, &b.Since, &auto); err != nil {
			return nil, err
		}
		b.AutoCut = auto == 1
		out = append(out, b)
	}
	return out, rows.Err()
}

func (s *Store) movements(id int64) ([]Movement, error) {
	rows, err := s.db.Query(`SELECT id, kind, amount, period, method, note, at, actor FROM ledger WHERE subscriber_id = ? ORDER BY at, id`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Movement{}
	for rows.Next() {
		var mv Movement
		if err := rows.Scan(&mv.ID, &mv.Kind, &mv.Amount, &mv.Period, &mv.Method, &mv.Note, &mv.At, &mv.Actor); err != nil {
			return nil, err
		}
		out = append(out, mv)
	}
	return out, rows.Err()
}

// BillingOf is the subscriber's billing now.
func (s *Store) BillingOf(sub Subscriber) (Billing, error) {
	row, enabled, err := s.billingRow(sub.ID)
	if err != nil {
		return Billing{}, err
	}
	b := Billing{Enabled: enabled, Day: row.Day, Grace: row.Grace, Since: row.Since, AutoCut: row.AutoCut, Status: BillUpToDate, Movements: []Movement{}}
	if sub.PackageID != 0 {
		if p, err := s.Package(sub.PackageID); err == nil {
			b.Price = p.Price
		}
	}
	moves, err := s.movements(sub.ID)
	if err != nil {
		return b, err
	}
	b.Balance, b.unpaid = standing(moves)
	now := s.now()
	if enabled {
		b.Status, b.DueAt, b.CutAt = statusAt(b.Balance, b.unpaid, b.Grace, now)
		next := cycleDate(now.Year(), now.Month(), b.Day, now.Location())
		if !next.After(now) {
			next = next.AddDate(0, 1, 0)
		}
		b.NextAt = next.Unix()
	}
	for i := len(moves) - 1; i >= 0 && len(b.Movements) < 200; i-- {
		b.Movements = append(b.Movements, moves[i])
	}
	return b, nil
}

// SetBilling turns Nodo's billing on for a subscriber (day 1 to 28) or off (day 0); the ledger is kept. Turning it
// on charges from today: a cycle day that already passed this month is charged next month.
func (s *Store) SetBilling(id int64, day, grace int) error {
	if day == 0 {
		_, err := s.exec(`DELETE FROM billing WHERE subscriber_id = ?`, id)
		return err
	}
	if day < 1 || day > 28 {
		return fmt.Errorf("%w: the cycle day must be 1 to 28", ErrInvalid)
	}
	if grace < 0 || grace > maxGraceDays {
		return fmt.Errorf("%w: grace days must be 0 to %d", ErrInvalid, maxGraceDays)
	}
	_, err := s.exec(`INSERT INTO billing(subscriber_id, day, grace, since) VALUES(?, ?, ?, ?)
		ON CONFLICT(subscriber_id) DO UPDATE SET day = excluded.day, grace = excluded.grace`, id, day, grace, s.now().Unix())
	if err != nil && strings.Contains(err.Error(), "FOREIGN KEY") {
		return ErrNotFound
	}
	return err
}

// SetPackagePrice sets a package's price per cycle, in cents.
func (s *Store) SetPackagePrice(id, price int64) (Package, error) {
	if price < 0 || price > maxAmount {
		return Package{}, fmt.Errorf("%w: the price is out of range", ErrInvalid)
	}
	res, err := s.exec(`UPDATE packages SET price = ? WHERE id = ?`, price, id)
	if err != nil {
		return Package{}, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return Package{}, ErrNotFound
	}
	return s.Package(id)
}

// AddMovement registers a payment or an adjustment.
func (s *Store) AddMovement(id int64, mv Movement) (Movement, error) {
	mv.Note, mv.Actor = clean(mv.Note, 200), clean(mv.Actor, 64)
	switch mv.Kind {
	case MovePayment:
		if mv.Amount <= 0 || mv.Amount > maxAmount {
			return mv, fmt.Errorf("%w: the amount must be more than zero", ErrInvalid)
		}
		if mv.Method == "" {
			mv.Method = "efectivo"
		}
		if !payMethods[mv.Method] {
			return mv, fmt.Errorf("%w: unknown payment method", ErrInvalid)
		}
	case MoveAdjust:
		if mv.Amount == 0 || mv.Amount > maxAmount || mv.Amount < -maxAmount {
			return mv, fmt.Errorf("%w: the adjustment needs an amount", ErrInvalid)
		}
		if mv.Note == "" {
			return mv, fmt.Errorf("%w: say why in the note", ErrInvalid)
		}
		mv.Method = ""
	default:
		return mv, fmt.Errorf("%w: a movement is a payment or an adjustment", ErrInvalid)
	}
	mv.At, mv.Period = s.now().Unix(), ""
	res, err := s.exec(`INSERT INTO ledger(subscriber_id, kind, amount, method, note, at, actor) VALUES(?, ?, ?, ?, ?, ?, ?)`,
		id, mv.Kind, mv.Amount, mv.Method, mv.Note, mv.At, mv.Actor)
	if err != nil {
		if strings.Contains(err.Error(), "FOREIGN KEY") {
			return mv, ErrNotFound
		}
		return mv, err
	}
	mv.ID, _ = res.LastInsertId()
	return mv, nil
}

// chargeCycles adds the charges of the cycles due by now that the ledger does not have yet; it reports how many.
func (s *Store) chargeCycles(row billingRow, price int64, now time.Time) (int, error) {
	if price <= 0 {
		return 0, nil
	}
	since := midnight(time.Unix(row.Since, 0).In(now.Location()))
	start := cycleDate(since.Year(), since.Month(), row.Day, now.Location())
	if start.Before(since) {
		start = start.AddDate(0, 1, 0)
	}
	if back := cycleDate(now.Year(), now.Month(), row.Day, now.Location()).AddDate(0, -maxBackCycles, 0); start.Before(back) {
		start = back
	}
	added := 0
	for at := start; !at.After(now); at = at.AddDate(0, 1, 0) {
		res, err := s.exec(`INSERT OR IGNORE INTO ledger(subscriber_id, kind, amount, period, at) VALUES(?, ?, ?, ?, ?)`,
			row.Subscriber, MoveCharge, price, at.Format("2006-01"), at.Unix())
		if err != nil {
			return added, err
		}
		if n, _ := res.RowsAffected(); n > 0 {
			added++
		}
	}
	return added, nil
}

// setBillingState applies what billing decided: the state, the reminder and whether Nodo made the cut.
func (s *Store) setBillingState(id int64, state string, overdue, autoCut bool) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`UPDATE subscribers SET paused = CASE WHEN state = ? THEN paused ELSE 0 END, state = ?, overdue = ?, updated = ? WHERE id = ?`, state, state, b2i(overdue), s.now().Unix(), id); err != nil {
		return err
	}
	if _, err := tx.Exec(`UPDATE billing SET auto_cut = ? WHERE subscriber_id = ?`, b2i(autoCut), id); err != nil {
		return err
	}
	return s.commit(tx)
}

// ---- module ----

// runBilling charges the cycles and moves subscribers between al día, moroso and corte, at start and every
// billingEvery, until ctx ends.
func (m *Module) runBilling(ctx context.Context) {
	t := time.NewTicker(billingEvery)
	defer t.Stop()
	for {
		m.billAll()
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func (m *Module) billAll() {
	m.removeEndedTrials()
	m.billAllSubscribers()
}

// removeEndedTrials drops the resellers' trial lines that ended days ago without being renewed.
func (m *Module) removeEndedTrials() {
	gone, err := m.store.EndedTrials()
	if err != nil {
		m.log.Warn("trial lines", "err", err)
	}
	for _, v := range gone {
		m.screens.kick(v.ID)
		m.record("iptv.reseller.trial_removed", "trial line ended without being renewed: "+v.Username, "reseller "+v.Owner)
	}
}

func (m *Module) billAllSubscribers() {
	rows, err := m.store.billingRows()
	if err != nil {
		m.log.Warn("billing", "err", err)
		return
	}
	for _, row := range rows {
		if _, err := m.billOne(row.Subscriber); err != nil && !errors.Is(err, ErrNotFound) {
			m.log.Warn("billing", "subscriber", row.Subscriber, "err", err)
		}
	}
}

// billOne charges what is due for one subscriber and applies the result. A linked subscriber, one waiting to be
// installed and one gone are left alone.
func (m *Module) billOne(id int64) (Billing, error) {
	sub, err := m.store.Subscriber(id)
	if err != nil {
		return Billing{}, err
	}
	row, enabled, err := m.store.billingRow(id)
	if err != nil {
		return Billing{}, err
	}
	if enabled && !sub.Linked() && sub.State != StatePending && sub.State != StateGone {
		price := int64(0)
		if sub.PackageID != 0 {
			if p, err := m.store.Package(sub.PackageID); err == nil {
				price = p.Price
			}
		}
		if _, err := m.store.chargeCycles(row, price, m.store.now()); err != nil {
			return Billing{}, err
		}
	}
	b, err := m.store.BillingOf(sub)
	if err != nil || !enabled || sub.Linked() {
		return b, err
	}
	state, autoCut := sub.State, b.AutoCut
	switch {
	case b.Status == BillCut && sub.State == StateActive:
		state, autoCut = StateCut, true
	case b.Status != BillCut && sub.State == StateCut && b.AutoCut:
		state, autoCut = StateActive, false
	case sub.State != StateCut:
		autoCut = false
	}
	overdue := b.Status == BillOverdue && state == StateActive
	if state == sub.State && overdue == sub.Overdue && autoCut == b.AutoCut {
		return b, nil
	}
	if err := m.store.setBillingState(id, state, overdue, autoCut); err != nil {
		return b, err
	}
	b.AutoCut = autoCut
	if state != sub.State {
		if state == StateCut {
			m.screens.kick(id)
			m.record("iptv.billing.cut", "cut for not paying: "+sub.Username, money(b.Balance))
		} else {
			m.record("iptv.billing.restored", "back after paying: "+sub.Username, money(b.Balance))
		}
	}
	return b, nil
}

// record writes a change Nodo made by itself to the agent's history.
func (m *Module) record(action, msg string, detail ...string) {
	m.audit.Add(audit.Entry{Kind: audit.KindChange, Actor: "nodo", Action: action, Message: msg, Detail: detail})
}

// money writes cents as "150.00".
func money(cents int64) string {
	sign := ""
	if cents < 0 {
		sign, cents = "-", -cents
	}
	return fmt.Sprintf("%s%d.%02d", sign, cents/100, cents%100)
}

// billingStatement fills the TV's statement for a subscriber Nodo bills: the balance and the charges still owed.
func (m *Module) billingStatement(st Statement, sub Subscriber) Statement {
	b, err := m.store.BillingOf(sub)
	if err != nil || !b.Enabled {
		return st
	}
	st.Currency = m.config().Payment.Currency
	if st.Currency == "" {
		st.Currency = "GTQ"
	}
	if b.Balance > 0 {
		st.Balance = money(b.Balance)
	}
	loc := m.store.now().Location()
	for _, c := range b.unpaid {
		number := c.Period
		if number == "" {
			number = c.Note
		}
		st.Invoices = append(st.Invoices, Invoice{Number: number, Total: money(c.Amount), DueDate: time.Unix(c.At, 0).In(loc).Format("2006-01-02")})
	}
	return st
}

// ---- admin API ----

func (m *Module) billedSubscriber(w http.ResponseWriter, r *http.Request) (Subscriber, bool) {
	id, ok := pathID(w, r)
	if !ok {
		return Subscriber{}, false
	}
	sub, err := m.store.Subscriber(id)
	if err != nil {
		fail(w, err)
		return Subscriber{}, false
	}
	return sub, true
}

// getBilling answers GET /api/v1/iptv/subscribers/{id}/billing.
func (m *Module) getBilling(w http.ResponseWriter, r *http.Request) {
	sub, ok := m.billedSubscriber(w, r)
	if !ok {
		return
	}
	b, err := m.store.BillingOf(sub)
	if err != nil {
		fail(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, b)
}

// putBilling answers PUT /api/v1/iptv/subscribers/{id}/billing: {"day": 1..28 or 0 to stop, "grace": days}.
func (m *Module) putBilling(w http.ResponseWriter, r *http.Request) {
	sub, ok := m.billedSubscriber(w, r)
	if !ok {
		return
	}
	var in struct {
		Day   int `json:"day"`
		Grace int `json:"grace"`
	}
	if !httpx.DecodeBodyMax(w, r, &in, 1<<10) {
		return
	}
	if sub.Linked() {
		httpx.WriteError(w, http.StatusConflict, "Argos bills this subscriber")
		return
	}
	if in.Day == 0 {
		// Stopping billing lifts a cut Nodo made for not paying; the reminder goes too.
		if row, on, err := m.store.billingRow(sub.ID); err == nil && on {
			state := sub.State
			if row.AutoCut && state == StateCut {
				state = StateActive
			}
			if err := m.store.setBillingState(sub.ID, state, false, false); err != nil {
				fail(w, err)
				return
			}
		}
	}
	if err := m.store.SetBilling(sub.ID, in.Day, in.Grace); err != nil {
		fail(w, err)
		return
	}
	b, err := m.billOne(sub.ID)
	if err != nil {
		fail(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, b)
}

// addMovement answers POST /api/v1/iptv/subscribers/{id}/movements: a payment {"kind":"pago","amount":cents,
// "method":…, "note":…} or an adjustment {"kind":"ajuste","amount":±cents,"note":why}. It answers the billing
// after it, with the subscriber back on when the payment covers what was owed.
func (m *Module) addMovement(w http.ResponseWriter, r *http.Request) {
	sub, ok := m.billedSubscriber(w, r)
	if !ok {
		return
	}
	var in Movement
	if !httpx.DecodeBodyMax(w, r, &in, 1<<12) {
		return
	}
	if sub.Linked() {
		httpx.WriteError(w, http.StatusConflict, "Argos bills this subscriber: register the payment there")
		return
	}
	in.Actor = module.Actor(r.Context())
	if _, err := m.store.AddMovement(sub.ID, in); err != nil {
		fail(w, err)
		return
	}
	b, err := m.billOne(sub.ID)
	if err != nil {
		fail(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, b)
}

// putPackagePrice answers PUT /api/v1/iptv/packages/{id}/price: {"price": cents per cycle}.
func (m *Module) putPackagePrice(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var in struct {
		Price int64 `json:"price"`
	}
	if !httpx.DecodeBodyMax(w, r, &in, 1<<10) {
		return
	}
	p, err := m.store.SetPackagePrice(id, in.Price)
	if err != nil {
		fail(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, p)
}
