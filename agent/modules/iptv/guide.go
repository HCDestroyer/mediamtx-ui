package iptv

import (
	"encoding/base64"
	"net/http"
	"strconv"
	"time"

	"nodo/agent/internal/module"
)

// The guide is what each channel shows now and next, as the EIT of its source tells (DVB present/following). It is
// served three ways: XMLTV and get_short_epg for the Xtream players, and /nodo/v1/guia for Nodo's own apps.

// guideGrace keeps a present event a little past its end: broadcasters often switch late.
const guideGrace = 5 * time.Minute

// nowNext is a channel's present and following events, with the stale ones dropped: an ended present event gives
// way to the following one when that has begun.
func (m *Module) nowNext(id string) (now, next *module.Programme) {
	src, ok := m.streams.(module.GuideSource)
	if !ok {
		return nil, nil
	}
	now, next = src.NowNext(id)
	t := m.store.now()
	ended := func(p *module.Programme) bool {
		return p != nil && !p.Start.IsZero() && p.Duration > 0 && t.After(p.Start.Add(p.Duration+guideGrace))
	}
	if ended(now) {
		now = nil
		if next != nil && !next.Start.IsZero() && !t.Before(next.Start) {
			now, next = next, nil
		}
	}
	if ended(next) {
		next = nil
	}
	// The imported guide fills what the EIT does not say.
	if now == nil || next == nil {
		sched := m.schedule(id, t, t.Add(24*time.Hour))
		for i := range sched {
			p := &sched[i]
			switch {
			case now == nil && !t.Before(p.Start):
				now = p
			case next == nil && p.Start.After(t) && (now == nil || !p.Start.Before(now.Start.Add(now.Duration))):
				next = p
			}
		}
	}
	return now, next
}

// schedule is a channel's programmes between from and to: the imported XMLTV guide when it has the channel, else the
// days ahead its signal sends (EIT schedule).
func (m *Module) schedule(id string, from, to time.Time) []module.Programme {
	if sched, err := m.store.Schedule(id, from, to); err != nil || len(sched) > 0 {
		return sched
	}
	src, ok := m.streams.(module.ScheduleSource)
	if !ok {
		return nil
	}
	var out []module.Programme
	for _, p := range src.Schedule(id) {
		if p.Start.Add(p.Duration).After(from) && p.Start.Before(to) {
			out = append(out, p)
		}
	}
	return out
}

// programmes is a channel's guide from now on: the imported week when there is one (with the EIT's now in front when
// it differs), else the EIT's now and next. limit 0: all of it.
func (m *Module) programmes(id string, limit int) []module.Programme {
	t := m.store.now()
	sched := m.schedule(id, t.Add(-epgBehind), t.Add(epgAhead))
	var out []module.Programme
	if len(sched) == 0 {
		now, next := m.nowNext(id)
		for _, p := range []*module.Programme{now, next} {
			if p != nil {
				out = append(out, *p)
			}
		}
	} else {
		for _, p := range sched {
			if p.Start.Add(p.Duration).After(t) {
				out = append(out, p)
			}
		}
	}
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out
}

// GuideEvent is a programme as the apps get it.
type GuideEvent struct {
	Title       string `json:"title"`
	Description string `json:"description,omitempty"`
	Start       int64  `json:"start,omitempty"` // unix seconds; absent when the broadcaster did not say
	End         int64  `json:"end,omitempty"`
}

func guideEvent(p *module.Programme) *GuideEvent {
	if p == nil {
		return nil
	}
	e := &GuideEvent{Title: p.Title, Description: p.Description}
	if !p.Start.IsZero() {
		e.Start = p.Start.Unix()
		if p.Duration > 0 {
			e.End = p.Start.Add(p.Duration).Unix()
		}
	}
	return e
}

// AppGuide is GET /nodo/v1/guia: now and next of the device's channels.
type AppGuide struct {
	Channels []GuideChannel `json:"channels"`
}

// GuideChannel is a channel's now and next for the apps, keyed like the lineup.
type GuideChannel struct {
	Key  string      `json:"key"`
	Now  *GuideEvent `json:"now,omitempty"`
	Next *GuideEvent `json:"next,omitempty"`
}

// deviceGuide is now and next for the channels of an enabled device. It changes with the programmes, so it is apart
// from the lineup: the app asks for it when it shows the banner or the list, not on every refresh of the lineup.
func (m *Module) deviceGuide(w http.ResponseWriter, r *http.Request) {
	d, ok := m.device(w, r, bearer(r))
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
	out := AppGuide{Channels: []GuideChannel{}}
	if m.store.CanWatch(sub) {
		items, err := m.lineup(sub)
		if err != nil {
			problem(w, http.StatusInternalServerError, "error", "server error")
			return
		}
		for _, it := range items {
			now, next := m.nowNext(it.Channel.ID)
			if now == nil && next == nil {
				continue
			}
			out.Channels = append(out.Channels, GuideChannel{Key: it.Channel.ID, Now: guideEvent(now), Next: guideEvent(next)})
		}
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, out)
}

// ChannelGuide is GET /nodo/v1/guia/{key}: the programmes of one channel from now on.
type ChannelGuide struct {
	Key        string       `json:"key"`
	Programmes []GuideEvent `json:"programmes"`
}

// deviceChannelGuide is the guide of one of the device's channels for the next hours (?horas=, 1 to 192, default
// 24): the imported week, or the EIT's now and next when there is none.
func (m *Module) deviceChannelGuide(w http.ResponseWriter, r *http.Request) {
	d, ok := m.device(w, r, bearer(r))
	if !ok {
		return
	}
	if d.State != DevEnabled {
		problem(w, http.StatusForbidden, "pendiente", "the device is not enabled yet")
		return
	}
	sub, err := m.store.Subscriber(d.SubscriberID)
	if err != nil || !m.store.CanWatch(sub) {
		problem(w, http.StatusForbidden, "sin_acceso", "the account cannot watch now")
		return
	}
	key := r.PathValue("key")
	items, err := m.lineup(sub)
	if err != nil {
		problem(w, http.StatusInternalServerError, "error", "server error")
		return
	}
	found := false
	for _, it := range items {
		if it.Channel.ID == key {
			found = true
			break
		}
	}
	if !found {
		problem(w, http.StatusNotFound, "canal_desconocido", "the channel is not in this device's lineup")
		return
	}
	hours, _ := strconv.Atoi(r.URL.Query().Get("horas"))
	if hours <= 0 || hours > 192 {
		hours = 24
	}
	until := m.store.now().Add(time.Duration(hours) * time.Hour)
	out := ChannelGuide{Key: key, Programmes: []GuideEvent{}}
	for _, p := range m.programmes(key, 0) {
		if !p.Start.IsZero() && p.Start.After(until) {
			break
		}
		out.Programmes = append(out.Programmes, *guideEvent(&p))
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, out)
}

// shortEPG answers get_short_epg and get_simple_data_table of one stream: the Xtream listing, titles in base64.
func (m *Module) shortEPG(w http.ResponseWriter, sub Subscriber, streamID string, limit int) {
	listings := []map[string]any{}
	id, ok := m.channelFor(sub, streamID)
	if ok && m.store.CanWatch(sub) {
		t := m.store.now()
		for i, p := range m.programmes(id, limit) {
			if p.Start.IsZero() {
				continue
			}
			end := p.Start.Add(p.Duration)
			b64 := base64.StdEncoding.EncodeToString
			listings = append(listings, map[string]any{
				"id": strconv.Itoa(i + 1), "epg_id": streamID, "channel_id": streamID, "lang": p.Lang,
				"title": b64([]byte(p.Title)), "description": b64([]byte(p.Description)),
				"start": p.Start.UTC().Format(time.DateTime), "end": end.UTC().Format(time.DateTime),
				"start_timestamp": strconv.FormatInt(p.Start.Unix(), 10), "stop_timestamp": strconv.FormatInt(end.Unix(), 10),
				"now_playing": boolInt(!t.Before(p.Start) && t.Before(end)), "has_archive": 0,
			})
		}
	}
	writeJSON(w, map[string]any{"epg_listings": listings})
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// xmltvTime is the XMLTV date of a programme.
func xmltvTime(t time.Time) string { return t.UTC().Format("20060102150405 -0700") }

// iso639to1 gives the two-letter code XMLTV players expect for the usual languages; others stay as they are.
func iso639to1(l string) string {
	m := map[string]string{"spa": "es", "esl": "es", "eng": "en", "por": "pt", "fra": "fr", "fre": "fr", "deu": "de", "ger": "de", "ita": "it"}
	if v, ok := m[l]; ok {
		return v
	}
	return l
}
