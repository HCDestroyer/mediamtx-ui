package iptv

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"
)

// Live events for the TVs (GET /nodo/v1/eventos, Server-Sent Events). Instead of waiting for its next poll, a TV
// hears within seconds that something of its own changed: "mensajes" when the messages it should show did, "estado"
// when its lineup, its config (kids mode) or its account (a payment reminder) did. The events carry no data: the TV
// asks the usual endpoints, so the stream is only a hint and the polls stay the truth; a TV that loses the stream
// (a proxy that cuts it, an old app) keeps working as before.
//
// Each stream looks again only when the store counted a write (Store.gen) and once a minute (a message whose start
// time came, a channel that stopped), so a quiet server costs one counter read every two seconds per TV.

const (
	eventsTick  = 2 * time.Second
	eventsAgain = time.Minute      // look again even without writes
	eventsPing  = 25 * time.Second // a comment line, so proxies and NAT keep the connection
)

// eventsURL is where a device listens, with a ticket in place of its token: EventSource cannot send headers.
func eventsURL(base, ticket string) string {
	return base + deviceAPI + "/eventos?t=" + ticket
}

// deviceEvents answers GET /nodo/v1/eventos: the device's token (Authorization) or a stream ticket (?t=).
func (m *Module) deviceEvents(w http.ResponseWriter, r *http.Request) {
	var d Device
	if t := r.URL.Query().Get("t"); t != "" {
		id, ok := m.ticketDevice(t)
		if !ok {
			problem(w, http.StatusUnauthorized, "ticket_vencido", "the ticket expired: load the lineup again")
			return
		}
		var err error
		if d, err = m.store.Device(id); err != nil {
			problem(w, http.StatusUnauthorized, "equipo_desconocido", "unknown device")
			return
		}
	} else {
		var ok bool
		if d, ok = m.device(w, r, bearer(r)); !ok {
			return
		}
	}
	if d.State != DevEnabled {
		problem(w, http.StatusForbidden, "pendiente", "the device is not enabled")
		return
	}
	// What the TV has now, taken before it hears the stream is open: a change made the moment after still counts.
	gen := m.store.gen.Load()
	state, msgs, ok := m.eventKeys(d.ID)
	if !ok {
		problem(w, http.StatusForbidden, "pendiente", "the device is not enabled")
		return
	}
	ctx, done := m.listeners.add(r.Context(), d.ID, listenEvents, maxEvents)
	defer done()
	rc := http.NewResponseController(w)
	_ = rc.SetWriteDeadline(time.Time{}) // the stream lasts for hours; each write gets its own deadline
	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-store")
	h.Set("X-Accel-Buffering", "no") // nginx (Nginx Proxy Manager) would hold the events back
	w.WriteHeader(http.StatusOK)
	send := func(s string) bool {
		_ = rc.SetWriteDeadline(time.Now().Add(10 * time.Second))
		if _, err := fmt.Fprint(w, s); err != nil {
			return false
		}
		return rc.Flush() == nil
	}
	if !send("retry: 5000\n\n") {
		return
	}
	tick := time.NewTicker(eventsTick)
	defer tick.Stop()
	looked, pinged := time.Now(), time.Now()
	for {
		var now time.Time
		select {
		case <-ctx.Done():
			return
		case now = <-tick.C:
		}
		if g := m.store.gen.Load(); g != gen || now.Sub(looked) >= eventsAgain {
			gen, looked = g, now
			s, ms, ok := m.eventKeys(d.ID)
			if !ok { // revoked or gone: the TV finds out on its next call
				send("event: estado\ndata: \n\n")
				return
			}
			if ms != msgs {
				msgs = ms
				if !send("event: mensajes\ndata: \n\n") {
					return
				}
			}
			if s != state {
				state = s
				if !send("event: estado\ndata: \n\n") {
					return
				}
			}
		}
		if now.Sub(pinged) >= eventsPing {
			pinged = now
			if !send(": ping\n\n") {
				return
			}
		}
	}
}

// eventKeys sums up what a device shows: its state (lineup, config, account) and the messages on for it now. ok is
// false when the device is no longer enabled.
func (m *Module) eventKeys(id int64) (state, msgs string, ok bool) {
	d, err := m.store.Device(id)
	if err != nil || d.State != DevEnabled {
		return "", "", false
	}
	sub, err := m.store.Subscriber(d.SubscriberID)
	if err != nil {
		return "", "", false
	}
	var b strings.Builder
	b.WriteString(statusPrint(m.statusOf(d, "")))
	if m.config().MonoLogos {
		b.WriteString("|mono") // turning black-and-white logos on or off changes every logo address
	}
	if m.store.CanWatch(sub) {
		if items, err := m.lineup(sub); err == nil {
			for _, it := range items {
				fmt.Fprintf(&b, "|%d %s %s %d %d %s", it.Num, it.Channel.ID, it.Channel.Name, it.Category, it.Meta.StreamID, it.Meta.Logo)
			}
		}
	} else if it, ok := m.cutItem(sub); ok {
		fmt.Fprintf(&b, "|cut %s", it.Channel.ID)
	}
	if cats, err := m.store.Categories(); err == nil {
		raw, _ := json.Marshal(cats)
		b.Write(raw)
	}
	var mb strings.Builder
	if all, err := m.store.Messages(); err == nil {
		seen, _ := m.store.SeenBy(id)
		now := m.store.now()
		for _, msg := range all {
			if msg.LiveAt(now) && msg.For(sub) && !seen[msg.ID] {
				fmt.Fprintf(&mb, "%d.%d ", msg.ID, msg.Updated)
			}
		}
	}
	return short(b.String()), short(mb.String()), true
}

func short(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:8])
}
