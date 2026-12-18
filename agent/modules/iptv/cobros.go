package iptv

// The month's collections for the subscribers Nodo bills: what was charged, what came in and by which means, and
// what is still owed. It is what the front desk closes each month and what the accountant takes away as a
// spreadsheet. Nodo issues no tax invoices (decision 7): Argos does, for the subscribers it bills.

import (
	"net/http"
	"time"

	"nodo/agent/internal/httpx"
)

// ReportLine is a ledger line with the subscriber it belongs to.
type ReportLine struct {
	Movement
	Subscriber int64  `json:"subscriberId"`
	Username   string `json:"username"`
	Name       string `json:"name,omitempty"`
}

// Report sums a period of the ledger. Amounts are in cents.
type Report struct {
	From     string           `json:"from"` // first day, YYYY-MM-DD
	To       string           `json:"to"`   // last day, YYYY-MM-DD
	Currency string           `json:"currency"`
	Charged  int64            `json:"charged"`
	Paid     int64            `json:"paid"`
	Adjusted int64            `json:"adjusted"` // net: positive adds to what is owed
	ByMethod map[string]int64 `json:"byMethod"`
	// Now, whatever the period: subscribers Nodo bills, how many owe, and the sum of what they owe.
	Billed  int          `json:"billed"`
	Overdue int          `json:"overdue"`
	Cut     int          `json:"cut"`
	Owed    int64        `json:"owed"`
	Lines   []ReportLine `json:"lines"`
}

// monthBounds parses YYYY-MM (empty: this month) into its first day and the first day of the next month.
func monthBounds(month string, now time.Time) (time.Time, time.Time, bool) {
	start := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, now.Location())
	if month != "" {
		t, err := time.ParseInLocation("2006-01", month, now.Location())
		if err != nil {
			return time.Time{}, time.Time{}, false
		}
		start = t
	}
	return start, start.AddDate(0, 1, 0), true
}

// Report is the ledger between from (included) and to (excluded), with the standing of every billed subscriber now.
func (s *Store) Report(from, to time.Time) (Report, error) {
	rep := Report{From: from.Format("2006-01-02"), To: to.AddDate(0, 0, -1).Format("2006-01-02"), ByMethod: map[string]int64{}, Lines: []ReportLine{}}
	rows, err := s.db.Query(`SELECT l.id, l.subscriber_id, COALESCE(s.username, ''), COALESCE(s.name, ''), l.kind, l.amount, l.period, l.method, l.note, l.at, l.actor
		FROM ledger l LEFT JOIN subscribers s ON s.id = l.subscriber_id
		WHERE l.at >= ? AND l.at < ? ORDER BY l.at, l.id`, from.Unix(), to.Unix())
	if err != nil {
		return rep, err
	}
	defer rows.Close()
	for rows.Next() {
		var ln ReportLine
		if err := rows.Scan(&ln.ID, &ln.Subscriber, &ln.Username, &ln.Name, &ln.Kind, &ln.Amount, &ln.Period, &ln.Method, &ln.Note, &ln.At, &ln.Actor); err != nil {
			return rep, err
		}
		switch ln.Kind {
		case MoveCharge:
			rep.Charged += ln.Amount
		case MovePayment:
			rep.Paid += ln.Amount
			rep.ByMethod[ln.Method] += ln.Amount
		case MoveAdjust:
			rep.Adjusted += ln.Amount
		}
		rep.Lines = append(rep.Lines, ln)
	}
	if err := rows.Err(); err != nil {
		return rep, err
	}
	billed, err := s.billingRows()
	if err != nil {
		return rep, err
	}
	now := s.now()
	for _, b := range billed {
		moves, err := s.movements(b.Subscriber)
		if err != nil {
			return rep, err
		}
		balance, unpaid := standing(moves)
		rep.Billed++
		if balance > 0 {
			rep.Owed += balance
		}
		switch status, _, _ := statusAt(balance, unpaid, b.Grace, now); status {
		case BillOverdue:
			rep.Overdue++
		case BillCut:
			rep.Cut++
		}
	}
	return rep, nil
}

// getReport answers GET /api/v1/iptv/billing/report?month=YYYY-MM.
func (m *Module) getReport(w http.ResponseWriter, r *http.Request) {
	from, to, ok := monthBounds(r.URL.Query().Get("month"), m.store.now())
	if !ok {
		httpx.WriteError(w, http.StatusBadRequest, "month must be YYYY-MM")
		return
	}
	rep, err := m.store.Report(from, to)
	if err != nil {
		fail(w, err)
		return
	}
	rep.Currency = m.config().Payment.Currency
	if rep.Currency == "" {
		rep.Currency = "GTQ"
	}
	httpx.WriteJSON(w, http.StatusOK, rep)
}
