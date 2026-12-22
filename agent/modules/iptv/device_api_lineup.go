// Nodo app API: the lineup, live streams, other servers and multicast leases.
package iptv

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
)

// AppLineup is GET /nodo/v1/canales: the channels a device may watch.
type AppLineup struct {
	APIVersion int    `json:"apiVersion"`
	Version    string `json:"version"`
	Watch      bool   `json:"watch"`
	// Cut: the subscriber is cut and Channels holds only the operator's channel, for the payment screen.
	Cut bool `json:"cut,omitempty"`
	// Status is a fingerprint of what /equipo says (how the device works and the account): when it differs from
	// the one the app last saw, it asks /equipo again. The lineup is what apps check often, so a change in the
	// panel (kids mode, the start channel, a payment reminder) reaches the TV within a check, not at the next
	// switch-on.
	Status string `json:"status,omitempty"`
	// Events is where the app hears live that something of its own changed (Server-Sent Events, events.go).
	Events string `json:"events,omitempty"`
	// MonoLogos: the operator wants the logos in black and white. Gallery logos already come grey; the app greys the
	// ones at outside addresses.
	MonoLogos bool `json:"monoLogos,omitempty"`
	// Web is the version of the web app (Nodo TV) this server carries: a web TV running another one reloads.
	Web        string       `json:"web,omitempty"`
	Categories []Category   `json:"categories"`
	Channels   []AppChannel `json:"channels"`
}

// AppChannel is one channel of a device's lineup, with every way to receive it.
type AppChannel struct {
	Num int   `json:"num"` // the number the viewer dials: the channel number, or the position when it has none
	LCN int   `json:"lcn,omitempty"`
	ID  int64 `json:"id"` // the stream id, the same as in Xtream
	// Key is the service's own id: stable, for favorites and the last channel even when numbers change.
	Key        string        `json:"key"`
	Name       string        `json:"name"`
	Category   int64         `json:"category,omitempty"`
	Logo       string        `json:"logo,omitempty"`
	EPG        string        `json:"epgId,omitempty"`
	Audio      []string      `json:"audio"`     // ISO 639-2, in the order the stream carries them
	Subtitles  []string      `json:"subtitles"` // ISO 639-2
	Deliveries []AppDelivery `json:"deliveries"`
	// Frame and Thumb show what a kids channel is on, renewed every minute and a half while TVs in kids mode are on
	// (the app adds ?t= to fetch the newest): Frame is an MPEG-TS clip of one keyframe, cut by Nodo, for apps that
	// decode it themselves; Thumb is the same picture as a JPEG, only when the host has FFmpeg. Absent before the
	// first cut.
	Frame string `json:"frame,omitempty"`
	Thumb string `json:"thumb,omitempty"`
}

// AppDelivery is one way to receive a channel.
type AppDelivery struct {
	Type string `json:"type"` // multicast, http-ts or hls
	URL  string `json:"url"`
	// Networks, on multicast, are where it arrives: the app tries it only from an address inside them (none: the
	// device's own setup decides).
	Networks []string `json:"networks,omitempty"`
}

// lineupAPIVersion is the version of the lineup's shape: a new field keeps it, a change an app must know raises it.
const lineupAPIVersion = 1

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

// deviceChannels is the lineup of an enabled device, with a version (ETag) so the app refreshes only on changes.
func (m *Module) deviceChannels(w http.ResponseWriter, r *http.Request) {
	tok := bearer(r)
	d, ok := m.device(w, r, tok)
	if !ok {
		return
	}
	if d.State != DevEnabled {
		problem(w, http.StatusForbidden, "pendiente", "the device is not enabled yet")
		return
	}
	sub, err := m.store.Subscriber(d.SubscriberID)
	if err != nil {
		problem(w, http.StatusForbidden, "sin_abonado", "the device has no subscriber")
		return
	}
	if !m.onSite(sub, r) {
		problem(w, http.StatusForbidden, "fuera_del_sitio", "this TV plays only from its site's network")
		return
	}
	mono := m.config().MonoLogos
	out := AppLineup{APIVersion: lineupAPIVersion, Watch: m.store.CanWatch(sub), Categories: []Category{}, Channels: []AppChannel{}}
	var items []lineupItem
	if out.Watch {
		var err error
		if items, err = m.lineup(sub); err != nil {
			problem(w, http.StatusInternalServerError, "error", "server error")
			return
		}
	} else if it, ok := m.cutItem(sub); ok {
		items, out.Cut = []lineupItem{it}, true
	}
	ticket, err := m.streamTicket(d.ID)
	if err != nil {
		problem(w, http.StatusInternalServerError, "error", "server error")
		return
	}
	scheme, host, port := originOf(r)
	origin := scheme + "://" + net.JoinHostPort(strings.Trim(host, "[]"), port)
	out.Events = eventsURL(origin, ticket)
	if len(items) > 0 {
		base := origin + deviceAPI + "/live/" + ticket + "/"
		groups := m.groups()
		networks := m.config().MulticastNetworks
		used := map[int64]bool{}
		for _, it := range items {
			c := AppChannel{Num: it.Num, LCN: it.Channel.Number, ID: it.Meta.StreamID, Key: it.Channel.ID, Name: it.Channel.Name,
				Category: it.Category, Logo: logoURL(r, it.Meta.Logo, mono), EPG: epgID(it), Audio: nonNil(it.Channel.Audio), Subtitles: nonNil(it.Channel.Subtitles)}
			if g, ok := groups[it.Channel.ID]; ok && !onlyHLS(d.Kind) {
				c.Deliveries = append(c.Deliveries, AppDelivery{Type: "multicast", URL: groupURL(g), Networks: networks})
			}
			if !onlyHLS(d.Kind) {
				c.Deliveries = append(c.Deliveries, AppDelivery{Type: "http-ts", URL: base + strconv.FormatInt(c.ID, 10) + ".ts"})
			}
			c.Deliveries = append(c.Deliveries, AppDelivery{Type: "hls", URL: base + strconv.FormatInt(c.ID, 10) + ".m3u8"})
			if frame, jpeg := m.thumbOf(it.Channel.ID); frame {
				foto := strings.Replace(base, "/live/", "/foto/", 1) + strconv.FormatInt(c.ID, 10)
				c.Frame = foto + ".ts"
				if jpeg {
					c.Thumb = foto + ".jpg"
				}
			}
			out.Channels = append(out.Channels, c)
			used[it.Category] = true
		}
		if cats, err := m.store.Categories(); err == nil {
			for _, c := range cats {
				if used[c.ID] {
					out.Categories = append(out.Categories, c)
				}
			}
		}
	}
	out.Status = statusPrint(m.statusOf(d, ""))
	out.MonoLogos = mono
	out.Web = webTVVersion
	body, _ := json.Marshal(out)
	sum := sha256.Sum256(body)
	out.Version = hex.EncodeToString(sum[:8])
	etag := `"` + out.Version + `"`
	w.Header().Set("ETag", etag)
	w.Header().Set("Cache-Control", "no-cache")
	if r.Header.Get("If-None-Match") == etag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	writeJSON(w, out)
}

// deviceSubscriber resolves the token in a stream path to the subscriber of an enabled device. who names the device
// for the screens count: a TV is the same viewer whichever address (IPv4 or IPv6) each request comes from.
func (m *Module) deviceSubscriber(w http.ResponseWriter, r *http.Request) (sub Subscriber, who string, ok bool) {
	id, ok := m.ticketDevice(r.PathValue("token"))
	if !ok {
		http.Error(w, "unauthorized", http.StatusUnauthorized) // the app reloads the lineup for fresh URLs
		return Subscriber{}, "", false
	}
	d, err := m.store.Device(id)
	if err != nil || d.State != DevEnabled {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return Subscriber{}, "", false
	}
	sub, err = m.store.Subscriber(d.SubscriberID)
	if err != nil {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return Subscriber{}, "", false
	}
	if !m.onSite(sub, r) {
		http.Error(w, "outside the site", http.StatusForbidden)
		return Subscriber{}, "", false
	}
	if r.PathValue("seg") == "" {
		m.store.Touch(d.ID, remoteIP(r)) // the start of a stream, not each HLS segment
	}
	return sub, "device:" + strconv.FormatInt(d.ID, 10), true
}

func (m *Module) deviceLive(w http.ResponseWriter, r *http.Request) {
	file := r.PathValue("file")
	id, ext := file, ""
	if i := strings.LastIndexByte(file, '.'); i > 0 {
		id, ext = file[:i], file[i:]
	}
	if ext != ".ts" && ext != ".m3u8" {
		http.NotFound(w, r)
		return
	}
	sub, who, ok := m.deviceSubscriber(w, r)
	if !ok {
		return
	}
	m.serveLive(w, r, sub, id, ext, who)
}

func (m *Module) deviceSegment(w http.ResponseWriter, r *http.Request) {
	seg := r.PathValue("seg")
	if !strings.HasSuffix(seg, ".ts") {
		http.NotFound(w, r)
		return
	}
	sub, who, ok := m.deviceSubscriber(w, r)
	if !ok {
		return
	}
	m.serveSegment(w, r, sub, r.PathValue("id"), seg, who)
}

// otherServers lists, by name, the servers Nodo TV's «Otro servidor» may open: the ones the operator chose from the
// Nodo service's catalog and that are authorized now. The app picks one; nobody types an address.
func (m *Module) otherServers(w http.ResponseWriter, _ *http.Request) {
	list := []map[string]string{}
	for _, c := range m.activeRelayServers() {
		e := map[string]string{"id": c.ID, "nombre": c.Name}
		if c.Logo {
			e["logo"] = deviceAPI + "/servidores/" + c.ID + "/logo"
		}
		list = append(list, e)
	}
	out := map[string]any{"servidores": list}
	// The TV also lists the servers the Nodo service offers to the apps, asking the service itself: one «Otro
	// servidor» with every server the viewer may open.
	if serviceURL != "" {
		out["apps"] = strings.TrimRight(serviceURL, "/")
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(out)
}

// tvProblem is an RFC 9457 answer with "mensaje": the text the TV shows as it is, for a viewer.
func tvProblem(w http.ResponseWriter, status int, code, detail, message string) {
	w.Header().Set("Content-Type", "application/problem+json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{"type": "about:blank", "title": code, "status": status, "detail": detail, "code": code, "mensaje": message})
}

// denyScreens refuses a stream beyond the plan's screens. A Nodo app gets a message to show and how many screens
// are in use; an Xtream player gets the plain answer it understands.
func (m *Module) denyScreens(w http.ResponseWriter, r *http.Request, sub Subscriber, limit int) {
	if !strings.HasPrefix(r.URL.Path, deviceAPI+"/") {
		http.Error(w, "maximum connections reached", http.StatusForbidden)
		return
	}
	plural := "pantallas"
	if limit == 1 {
		plural = "pantalla"
	}
	msg := fmt.Sprintf("Su plan permite ver %d %s a la vez y ya están todas en uso. Apague otro televisor o teléfono y vuelva a intentar.", limit, plural)
	if sub.Kind == KindSite {
		msg = "Este canal no está disponible en este momento. Consulte en recepción."
	}
	tvProblem(w, http.StatusTooManyRequests, "pantallas_ocupadas", fmt.Sprintf("%d of %d screens in use", m.screens.count(sub.ID), limit), msg)
}

// denyAccount refuses a stream to an account that may not watch; a Nodo app gets the screen to show (contract §6).
func (m *Module) denyAccount(w http.ResponseWriter, r *http.Request, sub Subscriber) {
	if !strings.HasPrefix(r.URL.Path, deviceAPI+"/") {
		http.Error(w, "account not active", http.StatusForbidden)
		return
	}
	screen := screenFor(sub)
	msg := "Este servicio no está disponible. Comuníquese con su proveedor."
	switch {
	case sub.Kind == KindSite:
		msg = "La televisión no está disponible en este momento. Consulte en recepción."
	case screen == ScreenInstall:
		msg = "Su servicio todavía no está activo: se activa al terminar la instalación."
	case screen == ScreenPayment:
		msg = "Su servicio está suspendido por falta de pago. Pague para volver a ver los canales."
	}
	w.Header().Set("Content-Type", "application/problem+json")
	w.WriteHeader(http.StatusForbidden)
	_ = json.NewEncoder(w).Encode(map[string]any{"type": "about:blank", "title": "cuenta_sin_acceso", "status": http.StatusForbidden,
		"detail": "account not active", "code": "cuenta_sin_acceso", "mensaje": msg, "pantalla": screen})
}

// multicastLease answers POST /nodo/v1/equipo/multicast {"streamId": n}: the app asks before joining a channel's
// group, and again every 60 s while it plays (the heartbeat). Nodo sends the group once to the network and the
// network copies it, so this permit is how a multicast screen is counted, per device. Refused at the limit with the
// same message as HTTP. The OLT's IGMP profile (max groups per ONT) is the hard limit for a device that is not ours.
func (m *Module) multicastLease(w http.ResponseWriter, r *http.Request) {
	d, ok := m.device(w, r, bearer(r))
	if !ok {
		return
	}
	if d.State != DevEnabled || d.SubscriberID == 0 {
		problem(w, http.StatusConflict, "equipo_no_habilitado", "the device is not enabled for a subscriber")
		return
	}
	var body struct {
		StreamID int64 `json:"streamId"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<10)).Decode(&body); err != nil || body.StreamID <= 0 {
		problem(w, http.StatusBadRequest, "datos_invalidos", "streamId is required")
		return
	}
	sub, err := m.store.Subscriber(d.SubscriberID)
	if err != nil || !m.onSite(sub, r) {
		problem(w, http.StatusForbidden, "fuera_de_red", "the device is not where its subscriber watches")
		return
	}
	svc, ok, allowed := m.watchable(sub, strconv.FormatInt(body.StreamID, 10))
	if !allowed {
		m.denyAccount(w, r, sub)
		return
	}
	if !ok {
		problem(w, http.StatusNotFound, "canal_no_disponible", "the channel is not in the subscriber's lineup")
		return
	}
	acc, err := m.store.AccessOf(sub)
	if err != nil {
		problem(w, http.StatusInternalServerError, "error", "server error")
		return
	}
	if !m.screens.lease(sub, acc.Screens, d.ID, svc, remoteIP(r)) {
		m.denyScreens(w, r, sub, acc.Screens)
		return
	}
	writeStatusJSON(w, http.StatusOK, map[string]int{"renewSeconds": 60, "expiresSeconds": int(mcastIdle.Seconds())})
}

// multicastRelease answers DELETE /nodo/v1/equipo/multicast: the app stopped playing by multicast.
func (m *Module) multicastRelease(w http.ResponseWriter, r *http.Request) {
	d, ok := m.device(w, r, bearer(r))
	if !ok {
		return
	}
	m.screens.unlease(d.SubscriberID, d.ID)
	w.WriteHeader(http.StatusNoContent)
}
