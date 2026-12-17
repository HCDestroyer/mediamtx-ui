package iptv

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

// Reconciliation from Nodo (contract §8): Nodo reads the services with IPTV from Argos
// (GET /iptv/abonados?empresa=&cursor=&limit=&actualizado_desde=) and applies what has a newer version, the same as
// if Argos had called §4.1. Every 15 minutes it reads only what changed since the last good sweep; once a day, and
// with the panel's "Conciliar ahora", it reads everything, which also finds subscribers linked in Nodo that Argos
// no longer lists. Differences Nodo cannot settle are only reported: Nodo never creates a subscriber without the
// credentials from Argos, and never cuts one because Argos did not list it. When Argos does not answer, every
// subscriber keeps its last state.

var syncMigration = `CREATE TABLE argos_sync (
	id INTEGER PRIMARY KEY CHECK (id = 1),
	since TEXT NOT NULL DEFAULT '',
	last_full INTEGER NOT NULL DEFAULT 0,
	report TEXT NOT NULL DEFAULT '{}'
);
INSERT INTO argos_sync (id) VALUES (1);`

const (
	syncEvery  = 15 * time.Minute
	fullEvery  = 24 * time.Hour
	syncPage   = 200
	syncMaxPag = 500
	keepListed = 50 // services listed per kind of difference
)

// SyncReport is the outcome of the last sweep, as the panel shows it.
type SyncReport struct {
	Started  int64  `json:"started,omitempty"`
	Finished int64  `json:"finished,omitempty"`
	Full     bool   `json:"full"`
	Read     int    `json:"read"`
	Applied  int    `json:"applied"`
	Error    string `json:"error,omitempty"`
	// Unknown are services Argos lists that no subscriber of Nodo is linked to (Argos must send them with credentials).
	Unknown []string `json:"unknown"`
	// Missing are subscribers linked in Nodo that Argos did not list in a full sweep; they keep working.
	Missing []string `json:"missing"`
	// Problems are services Nodo could not apply, with why.
	Problems []string `json:"problems"`
}

type argosPage struct {
	Items      []intSubscriber `json:"items"`
	Data       []intSubscriber `json:"data"`
	NextCursor string          `json:"next_cursor"`
	Siguiente  string          `json:"siguiente_cursor"`
}

func (s *Store) syncState() (since string, lastFull int64, report SyncReport, err error) {
	var raw string
	err = s.db.QueryRow(`SELECT since, last_full, report FROM argos_sync WHERE id = 1`).Scan(&since, &lastFull, &raw)
	if errors.Is(err, sql.ErrNoRows) {
		err = nil
	}
	_ = json.Unmarshal([]byte(raw), &report)
	return since, lastFull, report, err
}

func (s *Store) saveSync(since string, full bool, r SyncReport) {
	data, _ := json.Marshal(r)
	if since != "" {
		_, _ = s.db.Exec(`UPDATE argos_sync SET since = ? WHERE id = 1`, since)
	}
	if full && r.Error == "" {
		_, _ = s.db.Exec(`UPDATE argos_sync SET last_full = ? WHERE id = 1`, r.Started)
	}
	_, _ = s.db.Exec(`UPDATE argos_sync SET report = ? WHERE id = 1`, string(data))
}

// Reconcile makes one sweep; full reads every service, otherwise only those changed since the last good sweep.
func (m *Module) Reconcile(ctx context.Context, full bool) SyncReport {
	m.syncMu.Lock()
	defer m.syncMu.Unlock()
	start := m.store.now()
	r := SyncReport{Started: start.Unix(), Full: full, Unknown: []string{}, Missing: []string{}, Problems: []string{}}
	if !m.argosConnected() {
		r.Error = "Nodo does not know how to call Argos yet (URL, outgoing token and secret)"
		r.Finished = r.Started
		m.store.saveSync("", false, r)
		return r
	}
	since, _, _, err := m.store.syncState()
	if err != nil {
		r.Error = err.Error()
		return r
	}
	if since == "" {
		full = true
		r.Full = true
	}
	seen := map[string]bool{}
	cursor := ""
	for page := 0; page < syncMaxPag; page++ {
		q := url.Values{"limit": {strconv.Itoa(syncPage)}}
		if c := m.config().Argos.CompanyID; c != "" {
			q.Set("empresa", c)
		}
		if cursor != "" {
			q.Set("cursor", cursor)
		}
		if !full {
			q.Set("actualizado_desde", since)
		}
		callCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
		status, _, data, err := m.callArgos(callCtx, http.MethodGet, "/iptv/abonados?"+q.Encode(), "", nil)
		cancel()
		if err != nil || status != http.StatusOK {
			r.Error = fmt.Sprintf("Argos did not answer page %d: HTTP %d %v %s", page+1, status, errOrEmpty(err), problemDetail(data))
			break
		}
		var p argosPage
		dec := json.NewDecoder(bytes.NewReader(data))
		if err := dec.Decode(&p); err != nil {
			r.Error = fmt.Sprintf("page %d is not a list of services: %v", page+1, err)
			break
		}
		items := p.Items
		if len(items) == 0 {
			items = p.Data
		}
		for _, in := range items {
			r.Read++
			seen[in.ServicioID] = true
			m.reconcileOne(in, &r)
		}
		if cursor = p.NextCursor; cursor == "" {
			cursor = p.Siguiente
		}
		if cursor == "" {
			break
		}
	}
	if full && r.Error == "" {
		linked, err := m.store.linkedServices()
		if err == nil {
			for svc, user := range linked {
				if !seen[svc] {
					note(&r.Missing, svc+" ("+user+")")
				}
			}
		}
	}
	r.Finished = m.store.now().Unix()
	next := ""
	if r.Error == "" {
		next = start.Add(-5 * time.Minute).UTC().Format(time.RFC3339) // overlap: clocks of Nodo and Argos differ a little
	}
	m.store.saveSync(next, full, r)
	if r.Error != "" {
		m.log.Warn("Argos reconciliation stopped", "error", r.Error, "applied", r.Applied)
	} else if r.Applied > 0 || len(r.Unknown) > 0 || len(r.Missing) > 0 || len(r.Problems) > 0 {
		m.log.Info("Argos reconciliation", "read", r.Read, "applied", r.Applied, "unknown", len(r.Unknown), "missing", len(r.Missing), "problems", len(r.Problems))
	}
	return r
}

func errOrEmpty(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

func note(list *[]string, s string) {
	if len(*list) < keepListed {
		*list = append(*list, s)
	}
}

// reconcileOne applies one service from Argos when its version is newer than what Nodo applied.
func (m *Module) reconcileOne(in intSubscriber, r *SyncReport) {
	if in.ServicioID == "" {
		return
	}
	cur, err := m.store.SubscriberByArgos(in.ServicioID)
	if errors.Is(err, ErrNotFound) {
		note(&r.Unknown, in.ServicioID)
		return
	}
	if err != nil {
		note(&r.Problems, in.ServicioID+": "+err.Error())
		return
	}
	if in.Version <= cur.Version {
		return
	}
	if !validState(in.Estado) {
		note(&r.Problems, fmt.Sprintf("%s: unknown estado %q", in.ServicioID, in.Estado))
		return
	}
	pkg, err := m.store.PackageByArgosPlan(in.PlanID)
	if err != nil {
		note(&r.Problems, fmt.Sprintf("%s: plan %s not synchronized to Nodo", in.ServicioID, in.PlanID))
		return
	}
	next := cur
	next.Name, next.Contact, next.Zone, next.State, next.Overdue = in.Nombre, in.Contacto, in.Zona, in.Estado, in.AvisoMora
	next.PackageID, next.ArgosClient, next.ArgosCompany, next.Version = pkg.ID, in.ClienteID, in.EmpresaID, in.Version
	v, err := m.store.UpdateSubscriber(next)
	if errors.Is(err, ErrStaleUpdate) {
		return
	}
	if err != nil {
		note(&r.Problems, in.ServicioID+": "+err.Error())
		return
	}
	r.Applied++
	if !m.store.CanWatch(v) {
		m.screens.kick(v.ID)
	}
}

// linkedServices maps each linked service to its subscriber's user.
func (s *Store) linkedServices() (map[string]string, error) {
	rows, err := s.db.Query(`SELECT argos_service, username FROM subscribers WHERE argos_service IS NOT NULL AND argos_service != ''`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var svc, user string
		if err := rows.Scan(&svc, &user); err != nil {
			return nil, err
		}
		out[svc] = user
	}
	return out, rows.Err()
}

// runSync sweeps every 15 minutes, a full sweep once a day, until ctx ends.
func (m *Module) runSync(ctx context.Context) {
	wait := time.Minute // let the node settle after a start
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		wait = syncEvery
		if !m.argosConnected() {
			continue
		}
		_, lastFull, _, _ := m.store.syncState()
		m.Reconcile(ctx, m.store.now().Sub(time.Unix(lastFull, 0)) >= fullEvery)
	}
}
