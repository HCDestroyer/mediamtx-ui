package iptv

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

// Resellers sell lines on the operator's behalf. A reseller is a panel account with the reseller role; here it has
// its credits, the packages it may sell and what each month of them costs, and a cap on its lines. Every line it
// sells carries it as owner, and it sees and changes only those. Selling or extending a line pays with credits; the
// operator adds credits by hand (the reseller pays the operator outside Nodo). Removing a line gives nothing back.

const resellerTables = `ALTER TABLE subscribers ADD COLUMN owner TEXT NOT NULL DEFAULT '';
	CREATE INDEX subscribers_owner ON subscribers(owner);
	CREATE TABLE resellers (
		username TEXT PRIMARY KEY,
		name TEXT NOT NULL DEFAULT '',
		credits INTEGER NOT NULL DEFAULT 0,
		max_lines INTEGER NOT NULL DEFAULT 0,
		packages TEXT NOT NULL DEFAULT '[]',
		disabled INTEGER NOT NULL DEFAULT 0,
		note TEXT NOT NULL DEFAULT '',
		created INTEGER NOT NULL
	);
	CREATE TABLE reseller_moves (
		id INTEGER PRIMARY KEY,
		username TEXT NOT NULL,
		at INTEGER NOT NULL,
		delta INTEGER NOT NULL,
		balance INTEGER NOT NULL,
		reason TEXT NOT NULL,
		line TEXT NOT NULL DEFAULT '',
		actor TEXT NOT NULL DEFAULT ''
	);
	CREATE INDEX reseller_moves_user ON reseller_moves(username, id);`

// resellerTrialsColumn is how many free 24-hour trial lines a reseller may open in any 24 hours (0: none).
const resellerTrialsColumn = `ALTER TABLE resellers ADD COLUMN trials_per_day INTEGER NOT NULL DEFAULT 0;`

// subscriberTrialColumn marks a reseller's trial line until it is renewed (or handed over by the operator).
const subscriberTrialColumn = `ALTER TABLE subscribers ADD COLUMN trial INTEGER NOT NULL DEFAULT 0;`

// subscriberPausedColumn tells the cut a reseller made on its own line from the operator's: only the first is the
// reseller's to undo. The cuts of resellers' lines from before cannot be told apart and stay theirs.
const subscriberPausedColumn = `ALTER TABLE subscribers ADD COLUMN paused INTEGER NOT NULL DEFAULT 0;
	UPDATE subscribers SET paused = 1 WHERE owner != '' AND state = 'corte';`

// trialHours is how long a trial line works; renewing it turns it into a paid line.
const trialHours = 24

// trialKeep is how long an ended trial line waits for its reseller to renew it before Nodo removes it, so dead trials
// do not fill the reseller's cap of lines.
const trialKeep = 3 * 24 * time.Hour

// Reasons of a credit movement.
const (
	MoveTopUp     = "recarga" // the operator adds (or takes away) credits
	MoveSale      = "venta"   // a new line
	MoveExtend    = "renovacion"
	MoveHandOver  = "traspaso"       // the operator gives a line to a reseller or takes it back: no credits move
	MoveTrial     = "prueba"         // a free trial line: no credits move, counts against the reseller's daily trials
	MoveTrialGone = "prueba_vencida" // Nodo removed a trial line that ended without being renewed
)

var (
	ErrNoCredits   = errors.New("not enough credits")
	ErrLineCap     = errors.New("the reseller reached its limit of lines")
	ErrNotForSale  = errors.New("that package is not for sale to this reseller")
	ErrResellerOff = errors.New("the reseller is disabled")
	ErrLinkedLine  = errors.New("a line linked to Argos stays the operator's")
	ErrTrialCap    = errors.New("the reseller used up its trial lines for today")
)

// ResellerPackage is a package a reseller may sell and what one month of it costs in credits.
type ResellerPackage struct {
	ID      int64 `json:"id"`
	Credits int64 `json:"credits"`
	// Forever is the one-time price of a line of this package that never ends; 0 does not offer it.
	Forever int64 `json:"forever,omitempty"`
}

// Reseller is the operator's view of a reseller.
type Reseller struct {
	Username string `json:"username"`
	Name     string `json:"name,omitempty"`
	Credits  int64  `json:"credits"`
	MaxLines int    `json:"maxLines"` // 0: no limit
	// TrialsPerDay is how many free 24-hour lines it may open in any 24 hours; 0: none.
	TrialsPerDay int               `json:"trialsPerDay"`
	TrialsUsed   int               `json:"trialsUsed"` // trial lines opened in the last 24 hours
	Packages     []ResellerPackage `json:"packages"`
	Disabled     bool              `json:"disabled"`
	Note         string            `json:"note,omitempty"`
	Created      int64             `json:"created"`
	Lines        int               `json:"lines"` // lines it has now (not counting removed ones)
}

// ResellerMove is one line of a reseller's credit history.
type ResellerMove struct {
	ID      int64  `json:"id"`
	At      int64  `json:"at"`
	Delta   int64  `json:"delta"`
	Balance int64  `json:"balance"`
	Reason  string `json:"reason"`
	Line    string `json:"line,omitempty"`
	Actor   string `json:"actor,omitempty"`
}

const resellerCols = `username, name, credits, max_lines, packages, disabled, note, created,
	(SELECT COUNT(*) FROM subscribers WHERE owner = resellers.username AND state != 'baja'), trials_per_day,
	(SELECT COUNT(*) FROM reseller_moves m WHERE m.username = resellers.username AND m.reason = 'prueba' AND m.at > ?)`

func scanReseller(sc interface{ Scan(...any) error }) (Reseller, error) {
	var r Reseller
	var pk string
	var off int
	err := sc.Scan(&r.Username, &r.Name, &r.Credits, &r.MaxLines, &pk, &off, &r.Note, &r.Created, &r.Lines, &r.TrialsPerDay, &r.TrialsUsed)
	r.Disabled = off == 1
	r.Packages = []ResellerPackage{}
	_ = json.Unmarshal([]byte(pk), &r.Packages)
	return r, err
}

// Resellers lists the resellers by user.
func (s *Store) Resellers() ([]Reseller, error) {
	rows, err := s.db.Query(`SELECT `+resellerCols+` FROM resellers ORDER BY username`, s.trialsSince())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Reseller{}
	for rows.Next() {
		r, err := scanReseller(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// Reseller returns one reseller.
func (s *Store) Reseller(username string) (Reseller, error) {
	return s.resellerIn(s.db, username)
}

// trialsSince is the start of the rolling window the daily trials are counted in.
func (s *Store) trialsSince() int64 {
	return s.now().Add(-trialHours * time.Hour).Unix()
}

type queryRower interface {
	QueryRow(string, ...any) *sql.Row
}

func (s *Store) resellerIn(q queryRower, username string) (Reseller, error) {
	r, err := scanReseller(q.QueryRow(`SELECT `+resellerCols+` FROM resellers WHERE username = ?`, s.trialsSince(), username))
	if errors.Is(err, sql.ErrNoRows) {
		return r, ErrNotFound
	}
	return r, err
}

// PutReseller creates or changes a reseller (not its credits, which only move with a reason).
func (s *Store) PutReseller(r Reseller) (Reseller, error) {
	r.Username = strings.ToLower(strings.TrimSpace(r.Username))
	if r.Username == "" || len(r.Username) > 64 {
		return r, fmt.Errorf("%w: the reseller needs the user of its panel account", ErrInvalid)
	}
	r.Name, r.Note = clean(r.Name, 120), clean(r.Note, 500)
	if r.MaxLines < 0 || r.MaxLines > 100000 {
		return r, fmt.Errorf("%w: the limit of lines must be 0 to 100000", ErrInvalid)
	}
	if r.TrialsPerDay < 0 || r.TrialsPerDay > 100 {
		return r, fmt.Errorf("%w: the trial lines per day must be 0 to 100", ErrInvalid)
	}
	seen := map[int64]bool{}
	pkgs := []ResellerPackage{}
	for _, p := range r.Packages {
		if seen[p.ID] {
			continue
		}
		if p.Credits < 0 || p.Credits > 1_000_000 || p.Forever < 0 || p.Forever > 1_000_000 {
			return r, fmt.Errorf("%w: the price of a package must be 0 to 1000000 credits", ErrInvalid)
		}
		if _, err := s.Package(p.ID); err != nil {
			return r, fmt.Errorf("%w: package %d does not exist", ErrInvalid, p.ID)
		}
		seen[p.ID] = true
		pkgs = append(pkgs, p)
	}
	pk, _ := json.Marshal(pkgs)
	_, err := s.exec(`INSERT INTO resellers(username, name, max_lines, packages, disabled, note, created, trials_per_day) VALUES(?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(username) DO UPDATE SET name = excluded.name, max_lines = excluded.max_lines, packages = excluded.packages,
		disabled = excluded.disabled, note = excluded.note, trials_per_day = excluded.trials_per_day`,
		r.Username, r.Name, r.MaxLines, string(pk), b2i(r.Disabled), r.Note, s.now().Unix(), r.TrialsPerDay)
	if err != nil {
		return r, err
	}
	return s.Reseller(r.Username)
}

// DeleteReseller removes a reseller; its lines stay, as the operator's.
func (s *Store) DeleteReseller(username string) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	res, err := tx.Exec(`DELETE FROM resellers WHERE username = ?`, username)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	if _, err := tx.Exec(`UPDATE subscribers SET owner = '' WHERE owner = ?`, username); err != nil {
		return err
	}
	return s.commit(tx)
}

// move changes the credits of a reseller inside tx and writes the history line; it refuses to go below zero when
// the reseller pays (delta < 0 for a sale), never for the operator's own corrections.
func move(tx *sql.Tx, now int64, username string, delta int64, reason, line, actor string) (int64, error) {
	var bal int64
	if err := tx.QueryRow(`SELECT credits FROM resellers WHERE username = ?`, username).Scan(&bal); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return 0, ErrNotFound
		}
		return 0, err
	}
	bal += delta
	if bal < 0 && delta < 0 && reason != MoveTopUp {
		return 0, ErrNoCredits
	}
	if _, err := tx.Exec(`UPDATE resellers SET credits = ? WHERE username = ?`, bal, username); err != nil {
		return 0, err
	}
	if _, err := tx.Exec(`INSERT INTO reseller_moves(username, at, delta, balance, reason, line, actor) VALUES(?, ?, ?, ?, ?, ?, ?)`,
		username, now, delta, bal, reason, line, actor); err != nil {
		return 0, err
	}
	return bal, nil
}

// TopUp adds credits to a reseller (negative takes them away), as the operator records a payment or a correction.
func (s *Store) TopUp(username string, delta int64, note, actor string) (Reseller, error) {
	if delta == 0 || delta > 10_000_000 || delta < -10_000_000 {
		return Reseller{}, fmt.Errorf("%w: the credits must be a number other than 0", ErrInvalid)
	}
	tx, err := s.db.Begin()
	if err != nil {
		return Reseller{}, err
	}
	defer tx.Rollback()
	if _, err := move(tx, s.now().Unix(), username, delta, MoveTopUp, clean(note, 120), actor); err != nil {
		return Reseller{}, err
	}
	if err := s.commit(tx); err != nil {
		return Reseller{}, err
	}
	return s.Reseller(username)
}

// ResellerMoves lists the credit history of a reseller, newest first.
func (s *Store) ResellerMoves(username string, limit int) ([]ResellerMove, error) {
	if limit <= 0 || limit > 1000 {
		limit = 200
	}
	rows, err := s.db.Query(`SELECT id, at, delta, balance, reason, line, actor FROM reseller_moves WHERE username = ? ORDER BY id DESC LIMIT ?`, username, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ResellerMove{}
	for rows.Next() {
		var m ResellerMove
		if err := rows.Scan(&m.ID, &m.At, &m.Delta, &m.Balance, &m.Reason, &m.Line, &m.Actor); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// price is what months of a package cost the reseller; ErrNotForSale when it may not sell it.
// Sale is what a reseller sends to sell a line.
type Sale struct {
	Username  string `json:"username"`
	Password  string `json:"password"`
	Name      string `json:"name"`
	Contact   string `json:"contact"`
	Note      string `json:"note"`
	PackageID int64  `json:"packageId"`
	Term
}

// Sell creates a line for a reseller and pays for it, in one transaction.
func (s *Store) Sell(reseller string, in Sale) (Subscriber, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return Subscriber{}, err
	}
	defer tx.Rollback()
	r, err := s.resellerIn(tx, reseller)
	if err != nil {
		return Subscriber{}, err
	}
	if r.Disabled {
		return Subscriber{}, ErrResellerOff
	}
	if r.MaxLines > 0 && r.Lines >= r.MaxLines {
		return Subscriber{}, ErrLineCap
	}
	now := s.now()
	cost, ends, label, err := r.charge(in.PackageID, now, 0, in.Term)
	if err != nil {
		return Subscriber{}, err
	}
	v := Subscriber{Username: in.Username, Password: in.Password, Name: in.Name, Contact: in.Contact, Note: in.Note,
		Kind: KindHome, State: StateActive, PackageID: in.PackageID, ExpiresAt: ends, Owner: reseller}
	if v, err = s.createSubscriberTx(tx, v, true); err != nil {
		return v, err
	}
	if _, err := move(tx, now.Unix(), reseller, -cost, MoveSale, v.Username+" · "+label, reseller); err != nil {
		return v, err
	}
	if err := s.commit(tx); err != nil {
		return v, err
	}
	return s.Subscriber(v.ID)
}

// Trial opens a free line for trialHours, for a reseller with trials left today. It must be a package the reseller
// sells and it counts against its cap of lines; renewing it later (Extend) turns it into a paid line.
func (s *Store) Trial(reseller string, in Sale) (Subscriber, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return Subscriber{}, err
	}
	defer tx.Rollback()
	r, err := s.resellerIn(tx, reseller)
	if err != nil {
		return Subscriber{}, err
	}
	if r.Disabled {
		return Subscriber{}, ErrResellerOff
	}
	if r.TrialsUsed >= r.TrialsPerDay {
		return Subscriber{}, ErrTrialCap
	}
	if r.MaxLines > 0 && r.Lines >= r.MaxLines {
		return Subscriber{}, ErrLineCap
	}
	if _, _, _, err := r.charge(in.PackageID, s.now(), 0, Term{Months: 1}); err != nil {
		return Subscriber{}, err
	}
	now := s.now()
	v := Subscriber{Username: in.Username, Password: in.Password, Name: in.Name, Contact: in.Contact, Note: in.Note,
		Kind: KindHome, State: StateActive, PackageID: in.PackageID, ExpiresAt: now.Add(trialHours * time.Hour).Unix(), Owner: reseller}
	if v, err = s.createSubscriberTx(tx, v, true); err != nil {
		return v, err
	}
	if _, err := tx.Exec(`UPDATE subscribers SET trial = 1 WHERE id = ?`, v.ID); err != nil {
		return v, err
	}
	if _, err := move(tx, now.Unix(), reseller, 0, MoveTrial, fmt.Sprintf("%s · %d h", v.Username, trialHours), reseller); err != nil {
		return v, err
	}
	if err := s.commit(tx); err != nil {
		return v, err
	}
	return s.Subscriber(v.ID)
}

// EndedTrials removes the trial lines that ended more than trialKeep ago without being renewed, and writes the
// removal to their reseller's history. It returns the users removed.
func (s *Store) EndedTrials() ([]Subscriber, error) {
	rows, err := s.db.Query(`SELECT `+subscriberCols+` FROM subscribers WHERE trial = 1 AND expires_at > 0 AND expires_at < ?`,
		s.now().Add(-trialKeep).Unix())
	if err != nil {
		return nil, err
	}
	var ended []Subscriber
	for rows.Next() {
		v, err := scanSubscriber(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		ended = append(ended, v)
	}
	rows.Close()
	var gone []Subscriber
	for _, v := range ended {
		tx, err := s.db.Begin()
		if err != nil {
			return gone, err
		}
		res, err := tx.Exec(`DELETE FROM subscribers WHERE id = ? AND trial = 1`, v.ID)
		if err == nil {
			if n, _ := res.RowsAffected(); n == 1 && v.Owner != "" {
				if _, err = move(tx, s.now().Unix(), v.Owner, 0, MoveTrialGone, v.Username, "nodo"); errors.Is(err, ErrNotFound) {
					err = nil // its reseller was removed
				}
			}
		}
		if err == nil {
			err = s.commit(tx)
		}
		tx.Rollback()
		if err != nil {
			return gone, err
		}
		gone = append(gone, v)
	}
	return gone, nil
}

// Extend renews a line of the reseller for a term, optionally moving it to another of the packages it sells (the
// term is charged at that package's price, and so is the difference for the time still left when it costs more). A trial becomes
// a paid line. A line the operator cut or cancelled, or that Argos bills, is not the reseller's to renew.
func (s *Store) Extend(reseller string, id int64, t Term, newPkg int64) (Subscriber, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return Subscriber{}, err
	}
	defer tx.Rollback()
	r, err := s.resellerIn(tx, reseller)
	if err != nil {
		return Subscriber{}, err
	}
	if r.Disabled {
		return Subscriber{}, ErrResellerOff
	}
	var user, owner string
	var pkg, expires int64
	err = tx.QueryRow(`SELECT username, owner, COALESCE(package_id, 0), expires_at FROM subscribers WHERE id = ?`, id).Scan(&user, &owner, &pkg, &expires)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && owner != reseller) {
		return Subscriber{}, ErrNotFound
	}
	if err != nil {
		return Subscriber{}, err
	}
	var trial, paused int
	var state, service string
	if err := tx.QueryRow(`SELECT trial, paused, state, COALESCE(argos_service, '') FROM subscribers WHERE id = ?`, id).Scan(&trial, &paused, &state, &service); err != nil {
		return Subscriber{}, err
	}
	if service != "" || state == StateGone || state == StateCut && paused == 0 {
		return Subscriber{}, ErrOperatorLine
	}
	if expires == 0 && trial == 0 {
		return Subscriber{}, ErrForeverLine
	}
	now, old := s.now(), pkg
	if newPkg > 0 {
		pkg = newPkg
	}
	cost, ends, label, err := r.charge(pkg, now, expires, t)
	if err != nil {
		return Subscriber{}, err
	}
	if trial == 0 && !t.Forever {
		if extra := r.upgrade(old, pkg, now, expires); extra > 0 {
			cost += extra
			label += " + cambio de paquete"
		}
	}
	if _, err := tx.Exec(`UPDATE subscribers SET expires_at = ?, package_id = ?, state = 'activo', paused = 0, trial = 0, updated = ? WHERE id = ?`,
		ends, pkg, now.Unix(), id); err != nil {
		return Subscriber{}, err
	}
	if _, err := move(tx, now.Unix(), reseller, -cost, MoveExtend, user+" · "+label, reseller); err != nil {
		return Subscriber{}, err
	}
	if err := s.commit(tx); err != nil {
		return Subscriber{}, err
	}
	return s.Subscriber(id)
}
