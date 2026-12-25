package iptv

import (
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"nodo/agent/internal/httpx"
)

// Messages on the screen (plan §4.11): a live event ("Hoy 20:00, en vivo" with "Ver ahora"), the operator's banner, a
// reminder, or a notice at switch-on. The operator writes them in the panel and says to whom and when; the TV shows
// one at a time, never over the channel number while zapping, never in kids mode unless the message is for kids, and
// always closes with OK or Back. Each device keeps to the message's maximum a day; the counts come back to the panel.

// Message kinds.
const (
	MsgEvent    = "evento"       // a live event on a channel: "Ver ahora", and a notice when it begins
	MsgBanner   = "banner"       // a line at the bottom that hides by itself
	MsgReminder = "recordatorio" // a card in the middle: maintenance, payment, notices
	MsgNotice   = "anuncio"      // full screen once, at switch-on
)

// Where a banner or a reminder shows on the screen: a side, a corner or the middle. Empty is the kind's own place
// (a banner at the bottom, a reminder in the middle).
var msgPositions = map[string]bool{
	"arriba-izquierda": true, "arriba": true, "arriba-derecha": true,
	"izquierda": true, "centro": true, "derecha": true,
	"abajo-izquierda": true, "abajo": true, "abajo-derecha": true,
}

// MsgSecondsMax is the longest a banner stays up by itself.
const MsgSecondsMax = 600

// Message targets: everybody, or the subscribers of a package, a zone, a state or one subscriber.
const (
	TargetAll        = "todos"
	TargetPackage    = "paquete"
	TargetZone       = "zona"
	TargetState      = "estado" // activo, moroso, corte
	TargetSubscriber = "abonado"
)

// Message is one message and how it went.
type Message struct {
	ID    int64  `json:"id"`
	Kind  string `json:"kind"`
	Title string `json:"title"`
	Text  string `json:"text,omitempty"`
	// Channel is the service of a live event, where "Ver ahora" goes.
	Channel string `json:"channel,omitempty"`
	// EventAt is when the live event begins (unix seconds).
	EventAt int64 `json:"eventAt,omitempty"`
	// Starts and Ends bound when the message is shown (unix seconds, 0: no bound).
	Starts int64 `json:"starts,omitempty"`
	Ends   int64 `json:"ends,omitempty"`
	// From and To are the hours of the day it is shown ("08:00", "22:00"); empty: all day.
	From string `json:"from,omitempty"`
	To   string `json:"to,omitempty"`
	// MaxPerDay is how many times a day a device shows it (0: once a day).
	MaxPerDay   int    `json:"maxPerDay,omitempty"`
	Target      string `json:"target"`
	TargetValue string `json:"targetValue,omitempty"`
	// Kids lets the message show in kids mode too.
	Kids bool `json:"kids,omitempty"`
	// Seconds is how long a banner stays on the screen before it hides (0: the TV's own, 10 s).
	Seconds int `json:"seconds,omitempty"`
	// Position is where a banner or a reminder shows (msgPositions); empty: the kind's own place.
	Position string `json:"position,omitempty"`
	// Once shows the message a single time on each device: at once on the TVs that are on, and on the others the next
	// time they start, until it ends (Ends) or is turned off. The server keeps which devices saw it.
	Once bool `json:"once,omitempty"`
	// Image is the hash of its picture, if it has one (uploaded apart: PUT /messages/{id}/image).
	Image   string `json:"image,omitempty"`
	Active  bool   `json:"active"`
	Created int64  `json:"created"`
	Updated int64  `json:"updated"`
	// How it went: times shown, closed, and "Ver ahora" pressed.
	Shown   int64 `json:"shown"`
	Closed  int64 `json:"closed"`
	Watched int64 `json:"watched"`
	// Reach is how many devices saw a single-time message.
	Reach int64 `json:"reach,omitempty"`
}

const messagesTable = `CREATE TABLE messages (
	id INTEGER PRIMARY KEY,
	kind TEXT NOT NULL,
	title TEXT NOT NULL,
	text TEXT NOT NULL DEFAULT '',
	channel TEXT NOT NULL DEFAULT '',
	event_at INTEGER NOT NULL DEFAULT 0,
	starts INTEGER NOT NULL DEFAULT 0,
	ends INTEGER NOT NULL DEFAULT 0,
	hour_from TEXT NOT NULL DEFAULT '',
	hour_to TEXT NOT NULL DEFAULT '',
	max_per_day INTEGER NOT NULL DEFAULT 0,
	target TEXT NOT NULL DEFAULT 'todos',
	target_value TEXT NOT NULL DEFAULT '',
	kids INTEGER NOT NULL DEFAULT 0,
	active INTEGER NOT NULL DEFAULT 1,
	created INTEGER NOT NULL,
	updated INTEGER NOT NULL,
	shown INTEGER NOT NULL DEFAULT 0,
	closed INTEGER NOT NULL DEFAULT 0,
	watched INTEGER NOT NULL DEFAULT 0
);`

// messageSeq hands out message ids that are never used twice: the TVs count by id how often each message showed,
// and a new message that took the id of a deleted one would inherit its counts and stay hidden.
const messageSeqTable = `CREATE TABLE message_seq (n INTEGER NOT NULL);
	INSERT INTO message_seq SELECT COALESCE(MAX(id), 0) FROM messages;`

const messagesPlaceColumns = `ALTER TABLE messages ADD COLUMN seconds INTEGER NOT NULL DEFAULT 0;
	ALTER TABLE messages ADD COLUMN position TEXT NOT NULL DEFAULT '';`

// messageOnceTables keeps the single-time messages and which device saw each, so a box that is reset or reinstalled
// does not show it again.
const messageOnceTables = `ALTER TABLE messages ADD COLUMN once INTEGER NOT NULL DEFAULT 0;
	CREATE TABLE message_seen (
		message_id INTEGER NOT NULL,
		device_id INTEGER NOT NULL,
		at INTEGER NOT NULL,
		PRIMARY KEY (message_id, device_id)
	) WITHOUT ROWID;
	CREATE INDEX message_seen_device ON message_seen(device_id);`

const messageCols = `id, kind, title, text, channel, event_at, starts, ends, hour_from, hour_to, max_per_day, target, target_value,
	kids, active, created, updated, shown, closed, watched, seconds, position,
	COALESCE((SELECT hash FROM message_images i WHERE i.message_id = messages.id), ''), once,
	(SELECT COUNT(*) FROM message_seen s WHERE s.message_id = messages.id)`

func scanMessage(row interface{ Scan(...any) error }) (Message, error) {
	var m Message
	var kids, active, once int
	err := row.Scan(&m.ID, &m.Kind, &m.Title, &m.Text, &m.Channel, &m.EventAt, &m.Starts, &m.Ends, &m.From, &m.To, &m.MaxPerDay,
		&m.Target, &m.TargetValue, &kids, &active, &m.Created, &m.Updated, &m.Shown, &m.Closed, &m.Watched, &m.Seconds, &m.Position, &m.Image,
		&once, &m.Reach)
	m.Kids, m.Active, m.Once = kids == 1, active == 1, once == 1
	return m, err
}

// Messages lists every message, the newest first.
func (s *Store) Messages() ([]Message, error) {
	rows, err := s.db.Query(`SELECT ` + messageCols + ` FROM messages ORDER BY created DESC, id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Message{}
	for rows.Next() {
		m, err := scanMessage(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func validHour(h string) bool {
	if h == "" {
		return true
	}
	t, err := time.Parse("15:04", h)
	return err == nil && t.Format("15:04") == h
}

// PutMessage creates (ID 0) or changes a message; its counts are kept.
func (s *Store) PutMessage(m Message) (Message, error) {
	m.Title, m.Text = clean(m.Title, 120), clean(m.Text, 600)
	m.Channel, m.TargetValue = clean(m.Channel, 128), clean(m.TargetValue, 128)
	switch {
	case m.Kind != MsgEvent && m.Kind != MsgBanner && m.Kind != MsgReminder && m.Kind != MsgNotice:
		return m, fmt.Errorf("%w: unknown message kind %q", ErrInvalid, m.Kind)
	case m.Title == "":
		return m, fmt.Errorf("%w: the message needs a title", ErrInvalid)
	case m.Kind == MsgEvent && (m.Channel == "" || m.EventAt == 0):
		return m, fmt.Errorf("%w: a live event needs its channel and when it begins", ErrInvalid)
	case m.Ends != 0 && m.Starts != 0 && m.Ends <= m.Starts:
		return m, fmt.Errorf("%w: the message ends before it starts", ErrInvalid)
	case !validHour(m.From) || !validHour(m.To) || (m.From == "") != (m.To == ""):
		return m, fmt.Errorf("%w: the hours are HH:MM, both or none", ErrInvalid)
	case m.MaxPerDay < 0 || m.MaxPerDay > 24:
		return m, fmt.Errorf("%w: at most 24 times a day", ErrInvalid)
	case m.Seconds < 0 || m.Seconds > MsgSecondsMax || (m.Seconds > 0 && m.Seconds < 3):
		return m, fmt.Errorf("%w: a banner stays 3 to %d seconds", ErrInvalid, MsgSecondsMax)
	case m.Position != "" && !msgPositions[m.Position]:
		return m, fmt.Errorf("%w: unknown position %q", ErrInvalid, m.Position)
	}
	// Only a banner hides by itself, and only a banner or a reminder takes a place on the screen.
	if m.Kind != MsgBanner {
		m.Seconds = 0
	}
	if m.Kind != MsgBanner && m.Kind != MsgReminder {
		m.Position = ""
	}
	if m.Target == "" {
		m.Target = TargetAll
	}
	switch m.Target {
	case TargetAll:
		m.TargetValue = ""
	case TargetPackage, TargetZone, TargetSubscriber:
		if m.TargetValue == "" {
			return m, fmt.Errorf("%w: say which %s", ErrInvalid, m.Target)
		}
	case TargetState:
		if m.TargetValue != "activo" && m.TargetValue != "moroso" && m.TargetValue != "corte" {
			return m, fmt.Errorf("%w: the state is activo, moroso or corte", ErrInvalid)
		}
	default:
		return m, fmt.Errorf("%w: unknown target %q", ErrInvalid, m.Target)
	}
	if m.Kind != MsgEvent {
		m.Channel, m.EventAt = "", 0
	}
	if m.Once {
		m.MaxPerDay = 1
	}
	now := s.now().Unix()
	m.Updated = now
	if m.ID == 0 {
		m.Created = now
		tx, err := s.db.Begin()
		if err != nil {
			return m, err
		}
		defer tx.Rollback()
		if err := tx.QueryRow(`UPDATE message_seq SET n = n + 1 RETURNING n`).Scan(&m.ID); err != nil {
			return m, err
		}
		if _, err := tx.Exec(`INSERT INTO messages (id, kind, title, text, channel, event_at, starts, ends, hour_from, hour_to, max_per_day,
			target, target_value, kids, active, created, updated, seconds, position, once) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			m.ID, m.Kind, m.Title, m.Text, m.Channel, m.EventAt, m.Starts, m.Ends, m.From, m.To, m.MaxPerDay, m.Target, m.TargetValue,
			b2i(m.Kids), b2i(m.Active), m.Created, m.Updated, m.Seconds, m.Position, b2i(m.Once)); err != nil {
			return m, err
		}
		return m, s.commit(tx)
	}
	res, err := s.exec(`UPDATE messages SET kind = ?, title = ?, text = ?, channel = ?, event_at = ?, starts = ?, ends = ?,
		hour_from = ?, hour_to = ?, max_per_day = ?, target = ?, target_value = ?, kids = ?, active = ?, updated = ?, seconds = ?, position = ?,
		once = ? WHERE id = ?`,
		m.Kind, m.Title, m.Text, m.Channel, m.EventAt, m.Starts, m.Ends, m.From, m.To, m.MaxPerDay, m.Target, m.TargetValue,
		b2i(m.Kids), b2i(m.Active), m.Updated, m.Seconds, m.Position, b2i(m.Once), m.ID)
	if err != nil {
		return m, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return m, ErrNotFound
	}
	return s.Message(m.ID)
}

// Message returns one message.
func (s *Store) Message(id int64) (Message, error) {
	m, err := scanMessage(s.db.QueryRow(`SELECT `+messageCols+` FROM messages WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return m, ErrNotFound
	}
	return m, err
}

// DeleteMessage removes a message.
func (s *Store) DeleteMessage(id int64) error {
	res, err := s.exec(`DELETE FROM messages WHERE id = ?`, id)
	if err != nil {
		return err
	}
	_, _ = s.db.Exec(`DELETE FROM message_seen WHERE message_id = ?`, id)
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// MarkSeen records that a device showed a single-time message; it is not offered to that device again.
func (s *Store) MarkSeen(msgID, deviceID int64) error {
	res, err := s.db.Exec(`INSERT OR IGNORE INTO message_seen(message_id, device_id, at)
		SELECT id, ?, ? FROM messages WHERE id = ? AND once = 1`, deviceID, s.now().Unix(), msgID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n > 0 {
		s.gen.Add(1)
	}
	return nil
}

// SeenBy lists the single-time messages a device has already shown.
func (s *Store) SeenBy(deviceID int64) (map[int64]bool, error) {
	rows, err := s.db.Query(`SELECT message_id FROM message_seen WHERE device_id = ?`, deviceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]bool{}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out[id] = true
	}
	return out, rows.Err()
}

// CountMessage adds one to a message's counts: shown, closed or watched.
func (s *Store) CountMessage(id int64, what string) error {
	col := map[string]string{"visto": "shown", "cerrado": "closed", "ver": "watched"}[what]
	if col == "" {
		return fmt.Errorf("%w: the action is visto, cerrado or ver", ErrInvalid)
	}
	res, err := s.db.Exec(`UPDATE messages SET `+col+` = `+col+` + 1 WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// subscriberState is the state a message targets: corte, moroso (overdue but still watching) or activo.
func subscriberState(sub Subscriber) string {
	switch {
	case sub.State == StateCut:
		return StateCut
	case sub.Overdue:
		return BillOverdue
	case sub.State == StateActive:
		return StateActive
	}
	return sub.State
}

// For reports whether the message is meant for the subscriber.
func (msg Message) For(sub Subscriber) bool {
	switch msg.Target {
	case TargetAll:
		return true
	case TargetPackage:
		return strconv.FormatInt(sub.PackageID, 10) == msg.TargetValue
	case TargetZone:
		return strings.EqualFold(strings.TrimSpace(sub.Zone), msg.TargetValue)
	case TargetState:
		return subscriberState(sub) == msg.TargetValue
	case TargetSubscriber:
		return strconv.FormatInt(sub.ID, 10) == msg.TargetValue || sub.Username == msg.TargetValue
	}
	return false
}

// LiveAt reports whether the message is on at that moment: active, between its dates and inside its hours. A live
// event shows from its start date until it has begun an hour ago.
func (msg Message) LiveAt(t time.Time) bool {
	u := t.Unix()
	if !msg.Active || (msg.Starts != 0 && u < msg.Starts) || (msg.Ends != 0 && u >= msg.Ends) {
		return false
	}
	if msg.Kind == MsgEvent && u > msg.EventAt+3600 {
		return false
	}
	if msg.From != "" {
		now := t.Format("15:04")
		if msg.From <= msg.To {
			return now >= msg.From && now < msg.To
		}
		return now >= msg.From || now < msg.To // over midnight
	}
	return true
}

// ---- the panel ----

func (m *Module) messageRoutes(mux *http.ServeMux, op, sup func(http.HandlerFunc) http.HandlerFunc) {
	mux.HandleFunc("GET /api/v1/iptv/messages", sup(m.listMessages))
	mux.HandleFunc("POST /api/v1/iptv/messages", op(m.putMessage))
	mux.HandleFunc("PUT /api/v1/iptv/messages/{id}", op(m.putMessage))
	mux.HandleFunc("GET /api/v1/iptv/messages/{id}/image", sup(m.getMessageImage))
	mux.HandleFunc("PUT /api/v1/iptv/messages/{id}/image", op(m.putMessageImage))
	mux.HandleFunc("DELETE /api/v1/iptv/messages/{id}/image", op(m.deleteMessageImage))
	mux.HandleFunc("DELETE /api/v1/iptv/messages/{id}", op(m.deleteMessage))
}

func (m *Module) listMessages(w http.ResponseWriter, _ *http.Request) {
	v, err := m.store.Messages()
	if err != nil {
		fail(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, v)
}

func (m *Module) putMessage(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var msg Message
	if !httpx.DecodeBodyMax(w, r, &msg, 64<<10) {
		return
	}
	msg.ID = id
	msg, err := m.store.PutMessage(msg)
	if err != nil {
		fail(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, msg)
}

func (m *Module) deleteMessage(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if err := m.store.DeleteMessage(id); err != nil {
		fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ---- the TV ----

// TVMessage is what a device gets of a message.
type TVMessage struct {
	ID        int64  `json:"id"`
	Kind      string `json:"kind"`
	Title     string `json:"title"`
	Text      string `json:"text,omitempty"`
	Channel   string `json:"channel,omitempty"` // the key of the event's channel in the lineup
	EventAt   int64  `json:"eventAt,omitempty"`
	MaxPerDay int    `json:"maxPerDay"`
	Kids      bool   `json:"kids,omitempty"`
	Seconds   int    `json:"seconds,omitempty"`  // a banner: how long it stays up (0: the TV's own)
	Position  string `json:"position,omitempty"` // a banner or a reminder: where it shows (empty: its own place)
	Image     string `json:"image,omitempty"`    // path of its picture on this server: /nodo/v1/imagenes/{hash}
	Once      bool   `json:"once,omitempty"`     // shown a single time on the device: it reports "visto" and the server stops offering it
}

// deviceMessages answers GET /nodo/v1/mensajes: the messages on now for the device's subscriber.
func (m *Module) deviceMessages(w http.ResponseWriter, r *http.Request) {
	d, ok := m.device(w, r, bearer(r))
	if !ok {
		return
	}
	out := struct {
		Messages []TVMessage `json:"messages"`
	}{Messages: []TVMessage{}}
	if d.State == DevEnabled {
		if sub, err := m.store.Subscriber(d.SubscriberID); err == nil {
			msgs, err := m.store.Messages()
			if err != nil {
				problem(w, http.StatusInternalServerError, "error", "server error")
				return
			}
			seen, err := m.store.SeenBy(d.ID)
			if err != nil {
				problem(w, http.StatusInternalServerError, "error", "server error")
				return
			}
			now := m.store.now()
			for _, msg := range msgs {
				if !msg.LiveAt(now) || !msg.For(sub) || seen[msg.ID] {
					continue
				}
				out.Messages = append(out.Messages, TVMessage{ID: msg.ID, Kind: msg.Kind, Title: msg.Title, Text: msg.Text,
					Channel: msg.Channel, EventAt: msg.EventAt, MaxPerDay: max(1, msg.MaxPerDay), Kids: msg.Kids, Seconds: msg.Seconds, Position: msg.Position,
					Image: imagePath(msg.Image), Once: msg.Once})
			}
		}
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, out)
}

// deviceMessageSeen answers POST /nodo/v1/mensajes/{id}/{accion}: visto, cerrado or ver, for the panel's counts.
func (m *Module) deviceMessageSeen(w http.ResponseWriter, r *http.Request) {
	d, ok := m.device(w, r, bearer(r))
	if !ok {
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		problem(w, http.StatusNotFound, "no_encontrado", "no such message")
		return
	}
	err = m.store.CountMessage(id, r.PathValue("accion"))
	if err == nil && r.PathValue("accion") == "visto" {
		err = m.store.MarkSeen(id, d.ID)
	}
	switch {
	case errors.Is(err, ErrNotFound):
		problem(w, http.StatusNotFound, "no_encontrado", "no such message")
	case errors.Is(err, ErrInvalid):
		problem(w, http.StatusBadRequest, "accion", err.Error())
	case err != nil:
		problem(w, http.StatusInternalServerError, "error", "server error")
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}
