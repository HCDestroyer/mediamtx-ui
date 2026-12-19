package iptv

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"nodo/agent/internal/httpx"
	"nodo/agent/internal/module"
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

const maxSaleMonths = 12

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
		if p.Credits < 0 || p.Credits > 1_000_000 {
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
func (r Reseller) price(pkg int64, months int) (int64, error) {
	if months < 1 || months > maxSaleMonths {
		return 0, fmt.Errorf("%w: the months must be 1 to %d", ErrInvalid, maxSaleMonths)
	}
	for _, p := range r.Packages {
		if p.ID == pkg {
			return p.Credits * int64(months), nil
		}
	}
	return 0, ErrNotForSale
}

// addMonths extends an expiry by whole months, from now when it already passed.
func addMonths(now time.Time, expires int64, months int) int64 {
	from := now
	if expires > now.Unix() {
		from = time.Unix(expires, 0)
	}
	return from.AddDate(0, months, 0).Unix()
}

// Sale is what a reseller sends to sell a line.
type Sale struct {
	Username  string `json:"username"`
	Password  string `json:"password"`
	Name      string `json:"name"`
	Contact   string `json:"contact"`
	Note      string `json:"note"`
	PackageID int64  `json:"packageId"`
	Months    int    `json:"months"`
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
	cost, err := r.price(in.PackageID, in.Months)
	if err != nil {
		return Subscriber{}, err
	}
	now := s.now()
	v := Subscriber{Username: in.Username, Password: in.Password, Name: in.Name, Contact: in.Contact, Note: in.Note,
		Kind: KindHome, State: StateActive, PackageID: in.PackageID, ExpiresAt: addMonths(now, 0, in.Months), Owner: reseller}
	if v, err = s.createSubscriberTx(tx, v, true); err != nil {
		return v, err
	}
	if _, err := move(tx, now.Unix(), reseller, -cost, MoveSale, fmt.Sprintf("%s · %d mes(es)", v.Username, in.Months), reseller); err != nil {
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
	if _, err := r.price(in.PackageID, 1); err != nil {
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

// Extend adds months to a reseller's line and pays for them; the package stays the line's.
func (s *Store) Extend(reseller string, id int64, months int) (Subscriber, error) {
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
	cost, err := r.price(pkg, months)
	if err != nil {
		return Subscriber{}, err
	}
	now := s.now()
	if _, err := tx.Exec(`UPDATE subscribers SET expires_at = ?, state = CASE WHEN state = 'baja' THEN state ELSE 'activo' END, trial = 0, updated = ? WHERE id = ?`,
		addMonths(now, expires, months), now.Unix(), id); err != nil {
		return Subscriber{}, err
	}
	if _, err := move(tx, now.Unix(), reseller, -cost, MoveExtend, fmt.Sprintf("%s · %d mes(es)", user, months), reseller); err != nil {
		return Subscriber{}, err
	}
	if err := s.commit(tx); err != nil {
		return Subscriber{}, err
	}
	return s.Subscriber(id)
}

// ---- HTTP ----

func (m *Module) resellerRoutes(mux *http.ServeMux, op, res func(http.HandlerFunc) http.HandlerFunc) {
	mux.HandleFunc("GET /api/v1/iptv/resellers", op(m.listResellers))
	mux.HandleFunc("PUT /api/v1/iptv/resellers/{user}", op(m.putReseller))
	mux.HandleFunc("DELETE /api/v1/iptv/resellers/{user}", op(m.deleteReseller))
	mux.HandleFunc("POST /api/v1/iptv/resellers/{user}/credits", op(m.topUp))
	mux.HandleFunc("GET /api/v1/iptv/resellers/{user}/moves", op(m.resellerMoves))
	mux.HandleFunc("PUT /api/v1/iptv/subscribers/{id}/owner", op(m.handOver))
	if res == nil {
		return
	}
	// The reseller's own: it is the caller, never a parameter.
	mux.HandleFunc("GET /api/v1/iptv/reseller", res(m.resellerMe))
	mux.HandleFunc("GET /api/v1/iptv/reseller/moves", res(m.myMoves))
	mux.HandleFunc("GET /api/v1/iptv/reseller/lines", res(m.myLines))
	mux.HandleFunc("POST /api/v1/iptv/reseller/lines", res(m.sellLine))
	mux.HandleFunc("POST /api/v1/iptv/reseller/trials", res(m.trialLine))
	mux.HandleFunc("PUT /api/v1/iptv/reseller/lines/{id}", res(m.editMyLine))
	mux.HandleFunc("POST /api/v1/iptv/reseller/lines/{id}/extend", res(m.extendLine))
	mux.HandleFunc("POST /api/v1/iptv/reseller/lines/{id}/password", res(m.myLinePassword))
	mux.HandleFunc("DELETE /api/v1/iptv/reseller/lines/{id}", res(m.deleteMyLine))
	mux.HandleFunc("GET /api/v1/iptv/reseller/lines/{id}/lists", res(m.myLineLists))
}

func resellerFail(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, ErrNoCredits), errors.Is(err, ErrLineCap), errors.Is(err, ErrResellerOff), errors.Is(err, ErrTrialCap):
		httpx.WriteError(w, http.StatusConflict, err.Error())
	case errors.Is(err, ErrNotForSale):
		httpx.WriteError(w, http.StatusBadRequest, err.Error())
	default:
		fail(w, err)
	}
}

func (m *Module) listResellers(w http.ResponseWriter, _ *http.Request) {
	v, err := m.store.Resellers()
	if err != nil {
		fail(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, v)
}

func (m *Module) putReseller(w http.ResponseWriter, r *http.Request) {
	var in Reseller
	if !httpx.DecodeBodyMax(w, r, &in, 1<<16) {
		return
	}
	in.Username = r.PathValue("user")
	v, err := m.store.PutReseller(in)
	if err != nil {
		fail(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, v)
}

func (m *Module) deleteReseller(w http.ResponseWriter, r *http.Request) {
	if err := m.store.DeleteReseller(r.PathValue("user")); err != nil {
		fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (m *Module) topUp(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Credits int64  `json:"credits"`
		Note    string `json:"note"`
	}
	if !httpx.DecodeBodyMax(w, r, &in, 1<<12) {
		return
	}
	v, err := m.store.TopUp(r.PathValue("user"), in.Credits, in.Note, module.Actor(r.Context()))
	if err != nil {
		fail(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, v)
}

func (m *Module) resellerMoves(w http.ResponseWriter, r *http.Request) {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	v, err := m.store.ResellerMoves(r.PathValue("user"), limit)
	if err != nil {
		fail(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, v)
}

// myLine is a line as its reseller sees it: no Argos, devices or network data.
type myLine struct {
	ID        int64  `json:"id"`
	Username  string `json:"username"`
	Name      string `json:"name,omitempty"`
	Contact   string `json:"contact,omitempty"`
	Note      string `json:"note,omitempty"`
	State     string `json:"state"`
	PackageID int64  `json:"packageId,omitempty"`
	ExpiresAt int64  `json:"expiresAt,omitempty"`
	Created   int64  `json:"created"`
	LastSeen  int64  `json:"lastSeen,omitempty"`
	Trial     bool   `json:"trial"` // always sent, so the panel tells "not a trial" from an older agent
}

func toMyLine(v Subscriber) myLine {
	return myLine{ID: v.ID, Username: v.Username, Name: v.Name, Contact: v.Contact, Note: v.Note, State: v.State,
		PackageID: v.PackageID, ExpiresAt: v.ExpiresAt, Created: v.Created, LastSeen: v.LastSeen, Trial: v.Trial}
}

// mine returns the caller's line {id}, or answers 404 when it is not the caller's.
func (m *Module) mine(w http.ResponseWriter, r *http.Request) (Subscriber, bool) {
	id, ok := pathID(w, r)
	if !ok {
		return Subscriber{}, false
	}
	v, err := m.store.Subscriber(id)
	if err == nil && (id == 0 || v.Owner == "" || v.Owner != module.Actor(r.Context())) {
		err = ErrNotFound
	}
	if err != nil {
		fail(w, err)
		return Subscriber{}, false
	}
	return v, true
}

func (m *Module) resellerMe(w http.ResponseWriter, r *http.Request) {
	me, err := m.store.Reseller(module.Actor(r.Context()))
	if err != nil {
		fail(w, err)
		return
	}
	type pkg struct {
		ID      int64  `json:"id"`
		Name    string `json:"name"`
		Credits int64  `json:"credits"`
		Screens int    `json:"screens,omitempty"`
	}
	out := struct {
		Name     string `json:"name,omitempty"`
		Credits  int64  `json:"credits"`
		MaxLines int    `json:"maxLines"`
		Lines    int    `json:"lines"`
		Disabled bool   `json:"disabled"`
		Packages []pkg  `json:"packages"`
		Trials   int    `json:"trialsPerDay"`
		Used     int    `json:"trialsUsed"`
	}{Name: me.Name, Credits: me.Credits, MaxLines: me.MaxLines, Lines: me.Lines, Disabled: me.Disabled, Packages: []pkg{},
		Trials: me.TrialsPerDay, Used: me.TrialsUsed}
	for _, p := range me.Packages {
		if full, err := m.store.Package(p.ID); err == nil {
			out.Packages = append(out.Packages, pkg{ID: p.ID, Name: full.Name, Credits: p.Credits, Screens: full.Screens})
		}
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

func (m *Module) myMoves(w http.ResponseWriter, r *http.Request) {
	v, err := m.store.ResellerMoves(module.Actor(r.Context()), 200)
	if err != nil {
		fail(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, v)
}

func (m *Module) myLines(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	subs, err := m.store.Subscribers(SubscriberFilter{Query: q.Get("q"), State: q.Get("state"), Owner: module.Actor(r.Context()), Limit: 5000})
	if err != nil {
		fail(w, err)
		return
	}
	out := make([]myLine, 0, len(subs))
	for _, v := range subs {
		out = append(out, toMyLine(v))
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

func (m *Module) sellLine(w http.ResponseWriter, r *http.Request) {
	var in Sale
	if !httpx.DecodeBodyMax(w, r, &in, 1<<14) {
		return
	}
	v, err := m.store.Sell(module.Actor(r.Context()), in)
	if err != nil {
		resellerFail(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, toMyLine(v))
}

func (m *Module) trialLine(w http.ResponseWriter, r *http.Request) {
	var in Sale
	if !httpx.DecodeBodyMax(w, r, &in, 1<<14) {
		return
	}
	v, err := m.store.Trial(module.Actor(r.Context()), in)
	if err != nil {
		resellerFail(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, toMyLine(v))
}

func (m *Module) extendLine(w http.ResponseWriter, r *http.Request) {
	cur, ok := m.mine(w, r)
	if !ok {
		return
	}
	var in struct {
		Months int `json:"months"`
	}
	if !httpx.DecodeBodyMax(w, r, &in, 1<<10) {
		return
	}
	v, err := m.store.Extend(module.Actor(r.Context()), cur.ID, in.Months)
	if err != nil {
		resellerFail(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, toMyLine(v))
}

// editMyLine changes the name, contact, note and whether the line is on (activo) or paused (corte).
func (m *Module) editMyLine(w http.ResponseWriter, r *http.Request) {
	cur, ok := m.mine(w, r)
	if !ok {
		return
	}
	var in struct {
		Name    string `json:"name"`
		Contact string `json:"contact"`
		Note    string `json:"note"`
		State   string `json:"state"`
	}
	if !httpx.DecodeBodyMax(w, r, &in, 1<<12) {
		return
	}
	if in.State != StateActive && in.State != StateCut {
		httpx.WriteError(w, http.StatusBadRequest, "the state must be activo or corte")
		return
	}
	cur.Name, cur.Contact, cur.Note, cur.State = in.Name, in.Contact, in.Note, in.State
	v, err := m.store.UpdateSubscriber(cur)
	if err != nil {
		fail(w, err)
		return
	}
	if !m.store.CanWatch(v) {
		m.screens.kick(v.ID)
	}
	httpx.WriteJSON(w, http.StatusOK, toMyLine(v))
}

func (m *Module) myLinePassword(w http.ResponseWriter, r *http.Request) {
	cur, ok := m.mine(w, r)
	if !ok {
		return
	}
	var in struct {
		Password string `json:"password"`
	}
	if !httpx.DecodeBodyMax(w, r, &in, 1<<12) {
		return
	}
	if !validPassword(in.Password) {
		httpx.WriteError(w, http.StatusBadRequest, "the password must be 8 to 64 printable characters without spaces")
		return
	}
	// Not strict about the user: a line migrated from another panel keeps its user, whatever its format.
	if err := m.store.SetPassword(cur.ID, cur.Username, in.Password, false); err != nil {
		fail(w, err)
		return
	}
	m.screens.kick(cur.ID)
	w.WriteHeader(http.StatusNoContent)
}

func (m *Module) deleteMyLine(w http.ResponseWriter, r *http.Request) {
	cur, ok := m.mine(w, r)
	if !ok {
		return
	}
	if err := m.store.DeleteSubscriber(cur.ID); err != nil {
		fail(w, err)
		return
	}
	m.screens.kick(cur.ID)
	w.WriteHeader(http.StatusNoContent)
}

// myLineLists gives the reseller the links of its line (M3U and the player's server, user and password).
func (m *Module) myLineLists(w http.ResponseWriter, r *http.Request) {
	cur, ok := m.mine(w, r)
	if !ok {
		return
	}
	key, err := m.store.ListKey(cur.ID, false)
	if err != nil {
		fail(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, m.listLinks(r, cur, key))
}

// HandOver gives a line to a reseller, or back to the operator with owner "". It moves no credits: it is a change of
// hands, not a sale. The reseller must be on and below its cap; a line linked to Argos stays the operator's. Both the
// reseller who loses the line and the one who gets it see it in their history.
func (s *Store) HandOver(id int64, owner, actor string) (Subscriber, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return Subscriber{}, err
	}
	defer tx.Rollback()
	var user, was string
	var argos sql.NullString
	if err := tx.QueryRow(`SELECT username, owner, argos_service FROM subscribers WHERE id = ?`, id).Scan(&user, &was, &argos); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return Subscriber{}, ErrNotFound
		}
		return Subscriber{}, err
	}
	if owner == was {
		return s.Subscriber(id)
	}
	if owner != "" {
		if argos.Valid && argos.String != "" {
			return Subscriber{}, ErrLinkedLine
		}
		r, err := s.resellerIn(tx, owner)
		if err != nil {
			return Subscriber{}, err
		}
		if r.Disabled {
			return Subscriber{}, ErrResellerOff
		}
		if r.MaxLines > 0 && r.Lines >= r.MaxLines {
			return Subscriber{}, ErrLineCap
		}
	}
	now := s.now().Unix()
	if _, err := tx.Exec(`UPDATE subscribers SET owner = ?, trial = 0, updated = ? WHERE id = ?`, owner, now, id); err != nil {
		return Subscriber{}, err
	}
	if was != "" {
		if _, err := move(tx, now, was, 0, MoveHandOver, user+" → "+nameOr(owner, "operador"), actor); err != nil && !errors.Is(err, ErrNotFound) {
			return Subscriber{}, err
		}
	}
	if owner != "" {
		if _, err := move(tx, now, owner, 0, MoveHandOver, nameOr(was, "operador")+" → "+user, actor); err != nil {
			return Subscriber{}, err
		}
	}
	if err := s.commit(tx); err != nil {
		return Subscriber{}, err
	}
	return s.Subscriber(id)
}

func nameOr(s, def string) string {
	if s == "" {
		return def
	}
	return s
}

// handOver handles PUT /api/v1/iptv/subscribers/{id}/owner {"owner": "reseller" or ""}.
func (m *Module) handOver(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var body struct {
		Owner string `json:"owner"`
	}
	if !httpx.DecodeBodyMax(w, r, &body, 1<<10) {
		return
	}
	v, err := m.store.HandOver(id, strings.TrimSpace(body.Owner), module.Actor(r.Context()))
	switch {
	case errors.Is(err, ErrLineCap), errors.Is(err, ErrResellerOff), errors.Is(err, ErrLinkedLine):
		httpx.WriteError(w, http.StatusConflict, err.Error())
		return
	case err != nil:
		fail(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, v)
}
