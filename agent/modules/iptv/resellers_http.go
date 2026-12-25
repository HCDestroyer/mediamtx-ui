// Resellers over HTTP: the operator's management and the reseller's own lines.
package iptv

import (
	"database/sql"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"nodo/agent/internal/httpx"
	"nodo/agent/internal/module"
)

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
	mux.HandleFunc("GET /api/v1/iptv/reseller/lines/{id}/screens", res(m.myLineScreens))
	mux.HandleFunc("POST /api/v1/iptv/reseller/lines/{id}/screens", res(m.activateScreen))
	mux.HandleFunc("DELETE /api/v1/iptv/reseller/lines/{id}/screens/{device}", res(m.removeScreen))
}

func resellerFail(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, ErrNoCredits), errors.Is(err, ErrLineCap), errors.Is(err, ErrResellerOff), errors.Is(err, ErrTrialCap), errors.Is(err, ErrOperatorLine):
		httpx.WriteError(w, http.StatusConflict, err.Error())
	case errors.Is(err, ErrNotForSale), errors.Is(err, ErrNoForever), errors.Is(err, ErrForeverLine):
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

// mineToChange is mine for a change: a reseller that is switched off only looks, and a line that Argos bills is the
// operator's.
func (m *Module) mineToChange(w http.ResponseWriter, r *http.Request) (Subscriber, bool) {
	v, ok := m.mine(w, r)
	if !ok {
		return v, false
	}
	me, err := m.store.Reseller(module.Actor(r.Context()))
	switch {
	case err != nil:
	case me.Disabled:
		err = ErrResellerOff
	case v.Linked():
		err = ErrOperatorLine
	}
	if err != nil {
		resellerFail(w, err)
		return v, false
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
		Forever int64  `json:"forever,omitempty"`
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
			out.Packages = append(out.Packages, pkg{ID: p.ID, Name: full.Name, Credits: p.Credits, Forever: p.Forever, Screens: full.Screens})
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
	cur, ok := m.mineToChange(w, r)
	if !ok {
		return
	}
	var in struct {
		Term
		PackageID int64 `json:"packageId"`
	}
	if !httpx.DecodeBodyMax(w, r, &in, 1<<10) {
		return
	}
	v, err := m.store.Extend(module.Actor(r.Context()), cur.ID, in.Term, in.PackageID)
	if err != nil {
		resellerFail(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, toMyLine(v))
}

// editMyLine changes the name, contact, note and whether the line is on (activo) or paused (corte).
func (m *Module) editMyLine(w http.ResponseWriter, r *http.Request) {
	cur, ok := m.mineToChange(w, r)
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
	// It pauses and resumes what it paused itself; a line the operator cut or cancelled stays so.
	if in.State != cur.State && !(cur.State == StateActive || cur.State == StateCut && cur.Paused) {
		resellerFail(w, ErrOperatorLine)
		return
	}
	pausing := cur.State == StateActive && in.State == StateCut
	cur.Name, cur.Contact, cur.Note, cur.State = in.Name, in.Contact, in.Note, in.State
	v, err := m.store.UpdateSubscriber(cur)
	if err == nil && pausing {
		err = m.store.PauseLine(v.ID)
	}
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
	cur, ok := m.mineToChange(w, r)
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
	cur, ok := m.mineToChange(w, r)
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
