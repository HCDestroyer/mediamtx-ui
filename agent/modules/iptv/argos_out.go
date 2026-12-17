package iptv

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Nodo → Argos (contract §4.2): what Nodo owns and Argos keeps a copy of — the devices of each subscriber and its
// first login. The calls go through a queue kept in the database, so a notice survives Argos being down and Nodo
// restarting: each is signed like Argos's own calls (X-Webhook-* v1), carries an Idempotency-Key so a repeat never
// duplicates anything, and is retried at 1 min, 5 min, 30 min, 2 h and 12 h (§3). Notices of one subscriber go in
// order: a later one waits while an earlier one is retried. A notice Argos refuses (a 4xx that a retry cannot fix)
// stops and shows in the panel, where the operator can send it again once the cause is fixed.

var outboxMigration = `CREATE TABLE argos_outbox (
	id INTEGER PRIMARY KEY,
	key TEXT NOT NULL UNIQUE,
	path TEXT NOT NULL,
	body TEXT NOT NULL,
	what TEXT NOT NULL DEFAULT '',
	created INTEGER NOT NULL,
	attempts INTEGER NOT NULL DEFAULT 0,
	next_at INTEGER NOT NULL,
	done_at INTEGER NOT NULL DEFAULT 0,
	failed INTEGER NOT NULL DEFAULT 0,
	last_error TEXT NOT NULL DEFAULT ''
);
CREATE INDEX argos_outbox_due ON argos_outbox(done_at, failed, next_at);`

// retryAfter are the waits after each failed attempt; after the last one the notice is given up (failed).
var retryAfter = []time.Duration{time.Minute, 5 * time.Minute, 30 * time.Minute, 2 * time.Hour, 12 * time.Hour}

// OutNotice is a call to Argos in the queue.
type OutNotice struct {
	ID        int64  `json:"id"`
	Path      string `json:"path"`
	What      string `json:"what"` // for people: "equipo 12 habilitado"
	Created   int64  `json:"created"`
	Attempts  int    `json:"attempts"`
	NextAt    int64  `json:"nextAt,omitempty"`
	DoneAt    int64  `json:"doneAt,omitempty"`
	Failed    bool   `json:"failed"`
	LastError string `json:"lastError,omitempty"`
	key       string
	body      []byte
}

// Enqueue adds a call to Argos, due now.
func (s *Store) Enqueue(path, what string, body []byte) error {
	b := make([]byte, 12)
	_, _ = rand.Read(b)
	now := s.now().Unix()
	_, err := s.db.Exec(`INSERT INTO argos_outbox (key, path, body, what, created, next_at) VALUES (?, ?, ?, ?, ?, ?)`,
		"nodo-"+hex.EncodeToString(b), path, string(body), clean(what, 120), now, now)
	return err
}

// dueNotices are the calls to make now, oldest first, leaving out any that has an earlier one of the same subscriber
// still on its way.
func (s *Store) dueNotices(limit int) ([]OutNotice, error) {
	rows, err := s.db.Query(`SELECT o.id, o.key, o.path, o.body, o.what, o.created, o.attempts, o.next_at FROM argos_outbox o
		WHERE o.done_at = 0 AND o.failed = 0 AND o.next_at <= ?
		AND NOT EXISTS (SELECT 1 FROM argos_outbox e WHERE e.path = o.path AND e.id < o.id AND e.done_at = 0 AND e.failed = 0)
		ORDER BY o.id LIMIT ?`, s.now().Unix(), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []OutNotice
	for rows.Next() {
		var n OutNotice
		var body string
		if err := rows.Scan(&n.ID, &n.key, &n.Path, &body, &n.What, &n.Created, &n.Attempts, &n.NextAt); err != nil {
			return nil, err
		}
		n.body = []byte(body)
		out = append(out, n)
	}
	return out, rows.Err()
}

func (s *Store) noticeSent(id int64) {
	_, _ = s.db.Exec(`UPDATE argos_outbox SET done_at = ?, attempts = attempts + 1, last_error = '' WHERE id = ?`, s.now().Unix(), id)
}

// noticeFailed records a failed attempt: it is retried later, or given up when final or out of retries.
func (s *Store) noticeFailed(n OutNotice, msg string, final bool, wait time.Duration) {
	attempts := n.Attempts + 1
	if final || attempts > len(retryAfter) {
		_, _ = s.db.Exec(`UPDATE argos_outbox SET attempts = ?, failed = 1, last_error = ? WHERE id = ?`, attempts, clean(msg, 300), n.ID)
		return
	}
	if w := retryAfter[attempts-1]; w > wait {
		wait = w
	}
	_, _ = s.db.Exec(`UPDATE argos_outbox SET attempts = ?, next_at = ?, last_error = ? WHERE id = ?`,
		attempts, s.now().Add(wait).Unix(), clean(msg, 300), n.ID)
}

// OutboxView is the queue as the panel shows it.
type OutboxView struct {
	Pending int         `json:"pending"`
	Failed  int         `json:"failed"`
	SentDay int         `json:"sentDay"` // in the last 24 hours
	Items   []OutNotice `json:"items"`   // the ones not sent, then the last sent
}

// Outbox summarizes the queue and drops what was sent more than 30 days ago.
func (s *Store) Outbox() (OutboxView, error) {
	now := s.now()
	_, _ = s.db.Exec(`DELETE FROM argos_outbox WHERE done_at > 0 AND done_at < ?`, now.Add(-30*24*time.Hour).Unix())
	v := OutboxView{Items: []OutNotice{}}
	err := s.db.QueryRow(`SELECT COALESCE(SUM(done_at = 0 AND failed = 0), 0), COALESCE(SUM(failed = 1), 0),
		COALESCE(SUM(done_at >= ?), 0) FROM argos_outbox`, now.Add(-24*time.Hour).Unix()).Scan(&v.Pending, &v.Failed, &v.SentDay)
	if err != nil {
		return v, err
	}
	rows, err := s.db.Query(`SELECT id, path, what, created, attempts, next_at, done_at, failed, last_error FROM argos_outbox
		ORDER BY done_at > 0, id DESC LIMIT 50`)
	if err != nil {
		return v, err
	}
	defer rows.Close()
	for rows.Next() {
		var n OutNotice
		var failed int
		if err := rows.Scan(&n.ID, &n.Path, &n.What, &n.Created, &n.Attempts, &n.NextAt, &n.DoneAt, &failed, &n.LastError); err != nil {
			return v, err
		}
		n.Failed = failed == 1
		if n.DoneAt > 0 || n.Failed {
			n.NextAt = 0
		}
		v.Items = append(v.Items, n)
	}
	return v, rows.Err()
}

// RetryFailed puts the notices given up back in the queue, due now.
func (s *Store) RetryFailed() (int, error) {
	res, err := s.db.Exec(`UPDATE argos_outbox SET failed = 0, attempts = 0, next_at = ? WHERE failed = 1`, s.now().Unix())
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	return int(n), nil
}

// ---- what is reported ----

// Device actions, as the contract names them.
const (
	ActEnabled    = "habilitado"
	ActConfigured = "configurado"
	ActRevoked    = "revocado"
)

type deviceReport struct {
	EquipoID   int64   `json:"equipo_id"`
	MAC        *string `json:"mac"`
	Serie      *string `json:"serie"`
	Modo       string  `json:"modo"`
	Tipo       string  `json:"tipo,omitempty"`
	Accion     string  `json:"accion"`
	OcurridoEn string  `json:"ocurrido_en"`
	ClienteID  string  `json:"cliente_id,omitempty"`
	EmpresaID  string  `json:"empresa_id,omitempty"`
}

func nullable2(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// argosConnected tells whether Nodo has where and how to call Argos.
func (m *Module) argosConnected() bool {
	a := m.config().Argos
	return a.URL != "" && a.OutToken != "" && a.OutSecret != ""
}

// deviceEvent reports a device of a subscriber linked to Argos; the store calls it after each change.
func (m *Module) deviceEvent(d Device, action string) {
	if d.SubscriberID == 0 || !m.argosConnected() {
		return
	}
	sub, err := m.store.Subscriber(d.SubscriberID)
	if err != nil || !sub.Linked() {
		return
	}
	company := sub.ArgosCompany
	if company == "" {
		company = m.config().Argos.CompanyID
	}
	body, _ := json.Marshal(deviceReport{EquipoID: d.ID, MAC: nullable2(d.MAC), Serie: nullable2(d.Serial), Modo: d.Mode, Tipo: d.Kind,
		Accion: action, OcurridoEn: m.store.now().UTC().Format(time.RFC3339), ClienteID: sub.ArgosClient, EmpresaID: company})
	path := "/iptv/abonados/" + url.PathEscape(sub.ArgosService) + "/equipos"
	if err := m.store.Enqueue(path, fmt.Sprintf("equipo %d %s (%s)", d.ID, action, sub.Username), body); err != nil {
		m.log.Error("queue a device notice for Argos", "error", err)
		return
	}
	m.kickOutbox()
}

// reportFirstLogin tells Argos when a linked subscriber logs in for the first time ever (idempotent on its side).
func (m *Module) reportFirstLogin(sub Subscriber) { m.reportFirstLoginAt(sub, m.store.now()) }

func (m *Module) reportFirstLoginAt(sub Subscriber, at time.Time) {
	if !sub.Linked() || !m.argosConnected() {
		return
	}
	company := sub.ArgosCompany
	if company == "" {
		company = m.config().Argos.CompanyID
	}
	body, _ := json.Marshal(map[string]string{"ocurrido_en": at.UTC().Format(time.RFC3339), "cliente_id": sub.ArgosClient, "empresa_id": company})
	path := "/iptv/abonados/" + url.PathEscape(sub.ArgosService) + "/primer-ingreso"
	if err := m.store.Enqueue(path, "primer ingreso ("+sub.Username+")", body); err == nil {
		m.kickOutbox()
	}
}

// requestNewPassword asks Argos for a new TV password for a linked subscriber (§4.2): Argos makes it and sends it
// to Nodo through §4.1, so the password never goes the other way.
func (m *Module) requestNewPassword(sub Subscriber, by string) error {
	if !sub.Linked() {
		return fmt.Errorf("%w: only a subscriber of Argos gets its password from Argos", ErrInvalid)
	}
	if !m.argosConnected() {
		return fmt.Errorf("%w: Nodo does not know how to call Argos yet (URL, outgoing token and secret)", ErrInvalid)
	}
	company := sub.ArgosCompany
	if company == "" {
		company = m.config().Argos.CompanyID
	}
	body, _ := json.Marshal(map[string]string{"solicitado_en": m.store.now().UTC().Format(time.RFC3339), "solicitado_por": by,
		"cliente_id": sub.ArgosClient, "empresa_id": company})
	path := "/iptv/abonados/" + url.PathEscape(sub.ArgosService) + "/restablecer-credenciales"
	if err := m.store.Enqueue(path, "contraseña nueva ("+sub.Username+")", body); err != nil {
		return err
	}
	m.kickOutbox()
	return nil
}

// ---- the sender ----

// haltOutbox stops the sender and waits for it to end.
func (m *Module) haltOutbox() {
	if m.stopOutbox != nil {
		m.stopOutbox()
		<-m.outboxDone
		m.stopOutbox = nil
	}
}

func (m *Module) kickOutbox() {
	select {
	case m.outboxKick <- struct{}{}:
	default:
	}
}

// runOutbox sends the queue until ctx ends: at once when something is queued, and every 30 s for the retries.
func (m *Module) runOutbox(ctx context.Context) {
	tick := time.NewTicker(30 * time.Second)
	defer tick.Stop()
	for {
		m.sendDue(ctx)
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		case <-m.outboxKick:
		}
	}
}

var argosHTTP = &http.Client{Timeout: 15 * time.Second}

// sendDue makes the calls that are due now.
func (m *Module) sendDue(ctx context.Context) {
	if !m.argosConnected() {
		return
	}
	m.sendMu.Lock()
	defer m.sendMu.Unlock()
	for round := 0; round < 10; round++ {
		due, err := m.store.dueNotices(20)
		if err != nil || len(due) == 0 {
			return
		}
		for _, n := range due {
			if ctx.Err() != nil {
				return
			}
			m.send(ctx, n)
		}
	}
}

// callArgos makes one signed call to Argos and returns its status, headers and body (at most 64 KiB).
func (m *Module) callArgos(ctx context.Context, method, path, key string, body []byte) (int, http.Header, []byte, error) {
	a := m.config().Argos
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(a.URL, "/")+path, bytes.NewReader(body))
	if err != nil {
		return 0, nil, nil, err
	}
	ts := strconv.FormatInt(time.Now().Unix(), 10)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+a.OutToken)
	if a.CompanyID != "" {
		req.Header.Set("X-Empresa-Id", a.CompanyID)
	}
	if key != "" {
		req.Header.Set("Idempotency-Key", key)
		req.Header.Set("X-Webhook-Id", key)
	}
	req.Header.Set("X-Webhook-Timestamp", ts)
	req.Header.Set("X-Webhook-Signature", Sign(a.OutSecret, ts, body))
	resp, err := argosHTTP.Do(req)
	if err != nil {
		return 0, nil, nil, err
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	return resp.StatusCode, resp.Header, data, nil
}

func (m *Module) send(ctx context.Context, n OutNotice) {
	status, header, detail, err := m.callArgos(ctx, http.MethodPost, n.Path, n.key, n.body)
	if err != nil {
		if ctx.Err() == nil {
			m.store.noticeFailed(n, "Argos no responde: "+err.Error(), false, 0)
		}
		return
	}
	switch c := status; {
	case c >= 200 && c < 300:
		m.store.noticeSent(n.ID)
	case c == http.StatusTooManyRequests || c == http.StatusRequestTimeout || c >= 500:
		wait := time.Duration(0)
		if s, err := strconv.Atoi(header.Get("Retry-After")); err == nil && s > 0 {
			wait = time.Duration(s) * time.Second
		}
		m.store.noticeFailed(n, fmt.Sprintf("HTTP %d %s", c, problemDetail(detail)), false, wait)
	default:
		// Argos refused it (a 4xx): retrying the same call cannot help until someone fixes the cause.
		m.log.Warn("Argos refused a notice", "path", n.Path, "status", c, "detail", problemDetail(detail))
		m.store.noticeFailed(n, fmt.Sprintf("HTTP %d %s", c, problemDetail(detail)), true, 0)
	}
}

// problemDetail picks the useful part of an RFC 9457 answer.
func problemDetail(body []byte) string {
	var p struct {
		Code   string `json:"code"`
		Title  string `json:"title"`
		Detail string `json:"detail"`
	}
	if json.Unmarshal(body, &p) == nil && (p.Detail != "" || p.Code != "" || p.Title != "") {
		return strings.TrimSpace(strings.Join([]string{p.Code, p.Detail}, " "))
	}
	return strings.TrimSpace(string(body))
}
