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
	return now, next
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

// shortEPG answers get_short_epg and get_simple_data_table of one stream: the Xtream listing, titles in base64.
func (m *Module) shortEPG(w http.ResponseWriter, sub Subscriber, streamID string) {
	listings := []map[string]any{}
	id, ok := m.channelFor(sub, streamID)
	if ok && m.store.CanWatch(sub) {
		now, next := m.nowNext(id)
		t := m.store.now()
		for i, p := range []*module.Programme{now, next} {
			if p == nil || p.Start.IsZero() {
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
