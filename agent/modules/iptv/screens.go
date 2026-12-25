package iptv

import (
	"context"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Screens: the streams a subscriber has open at the same time, against the ones its plan allows.

// Session is one stream of a subscriber as the API reports it.
type Session struct {
	Subscriber int64  `json:"subscriberId"`
	Username   string `json:"username"`
	Channel    string `json:"channel"`
	IP         string `json:"ip"`
	// Agent is the player's User-Agent (IPTV Smarters, VLC, a TV), to tell players apart and block one.
	Agent string `json:"agent,omitempty"`
	Kind  string `json:"kind"` // ts, hls or multicast
	Since int64  `json:"since"`
}

type session struct {
	Session
	who    string // the viewer: a Nodo TV device ("device:<id>"), else the address
	seen   time.Time
	order  uint64             // which stream opened first
	cancel context.CancelFunc // ts only: ends the connection
}

// screens counts the streams of each subscriber. A TS stream counts while its connection is open; an HLS stream
// while its playlist or segments keep being asked for; a multicast one, which Nodo sends once to the network for
// everyone, per device, while the app keeps renewing its permit.
type screens struct {
	mu        sync.Mutex
	now       func() time.Time
	byID      map[int64]map[string]*session
	ts, order atomic.Uint64 // number the TS connections (each one is a stream of its own) and the streams as they open
	// swaps counts the channels that came back right after giving way to another one, by subscriber and viewer.
	swaps map[string]*swap
}

// swap tells a person who zaps from several players that share one screen by taking turns: the channel that gave way
// asks for its next segment as if nothing had happened, over and over.
type swap struct {
	left  map[string]time.Time // channels that gave way, and when
	since time.Time
	count int
	until time.Time // no channel comes back before this
}

const (
	hlsIdle   = 30 * time.Second
	mcastIdle = 150 * time.Second // the app renews every 60 s

	// A channel that gave way less than swapBack ago and returns counts as a turn. A person going back and forth
	// makes a few in a minute; two players taking turns, one for each segment.
	swapBack = 30 * time.Second
	swapMax  = 12
	swapHold = time.Minute
	maxSwaps = 20_000
)

func newScreens() *screens {
	return &screens{now: time.Now, byID: map[int64]map[string]*session{}, swaps: map[string]*swap{}}
}

func (s *screens) expire(list map[string]*session, now time.Time) {
	for k, v := range list {
		if (v.Kind == "hls" && now.Sub(v.seen) > hlsIdle) || (v.Kind == kindMulticast && now.Sub(v.seen) > mcastIdle) {
			delete(list, k)
		}
	}
}

// gaveWay notes that a viewer's channel ended because another one took its screen.
func (s *screens) gaveWay(sub int64, who, channel string, now time.Time) {
	key := strconv.FormatInt(sub, 10) + "\x00" + who
	w := s.swaps[key]
	if w == nil {
		if len(s.swaps) >= maxSwaps {
			for k, v := range s.swaps {
				if now.Sub(v.since) > swapHold && now.After(v.until) {
					delete(s.swaps, k)
				}
			}
		}
		w = &swap{left: map[string]time.Time{}, since: now}
		s.swaps[key] = w
	}
	for c, at := range w.left {
		if now.Sub(at) > swapBack {
			delete(w.left, c)
		}
	}
	w.left[channel] = now
}

// mayReturn is false for a channel that keeps coming back after giving way: more players than screens.
func (s *screens) mayReturn(sub int64, who, channel string, now time.Time) bool {
	w := s.swaps[strconv.FormatInt(sub, 10)+"\x00"+who]
	if w == nil {
		return true
	}
	at, left := w.left[channel]
	if !left || now.Sub(at) > swapBack {
		return true
	}
	if now.Before(w.until) {
		w.left[channel] = now // still asking: it stays out until it stops
		return false
	}
	if now.Sub(w.since) > swapHold {
		w.since, w.count = now, 0
	}
	if w.count++; w.count > swapMax {
		w.until = now.Add(swapHold)
		return false
	}
	delete(w.left, channel)
	return true
}

// acquire records a stream of sub on channel from ip, by viewer who (see viewerOf). When the subscriber is at its
// limit, the oldest stream of the same viewer gives way (a TV that changes channel); otherwise it is refused. A Nodo
// TV device plays one channel at a time: its new HLS channel replaces the one before at once, so zapping never uses
// up the plan's screens. Each TS connection is a stream, even of a channel already open: they all count and can all be
// cut. release must be called for TS.
func (s *screens) acquire(sub Subscriber, limit int, channel, ip, who, kind string, cancel context.CancelFunc) (release func(), ok bool) {
	key := kind + "\x00" + channel + "\x00" + who
	if kind == "ts" {
		key += "\x00" + strconv.FormatUint(s.ts.Add(1), 10)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	list := s.byID[sub.ID]
	if list == nil {
		list = map[string]*session{}
		s.byID[sub.ID] = list
	}
	s.expire(list, now)
	if cur, ok := list[key]; ok && kind == "hls" {
		cur.seen, cur.IP = now, ip
		return func() {}, true
	}
	if kind == "hls" && !s.mayReturn(sub.ID, who, channel, now) {
		return nil, false
	}
	if kind == "hls" && strings.HasPrefix(who, devicePrefix) {
		for k, v := range list {
			if v.who == who && v.Kind == "hls" {
				s.gaveWay(sub.ID, who, v.Channel, now)
				delete(list, k)
			}
		}
	}
	if len(list) >= limit {
		var oldest string
		for k, v := range list {
			if v.who == who && (oldest == "" || v.order < list[oldest].order) {
				oldest = k
			}
		}
		if oldest == "" {
			return nil, false
		}
		if c := list[oldest].cancel; c != nil {
			c()
		} else {
			s.gaveWay(sub.ID, who, list[oldest].Channel, now)
		}
		delete(list, oldest)
	}
	v := &session{Session: Session{Subscriber: sub.ID, Username: sub.Username, Channel: channel, IP: ip, Kind: kind, Since: now.Unix()}, who: who, seen: now, cancel: cancel, order: s.order.Add(1)}
	list[key] = v
	return func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		if l := s.byID[sub.ID]; l != nil && l[key] == v {
			delete(l, key)
			if len(l) == 0 {
				delete(s.byID, sub.ID)
			}
		}
	}, true
}

const kindMulticast = "multicast"

const devicePrefix = "device:"

// deviceViewer names a Nodo TV device as a viewer.
func deviceViewer(id int64) string { return devicePrefix + strconv.FormatInt(id, 10) }

func mcastKey(device int64) string { return kindMulticast + "\x00" + strconv.FormatInt(device, 10) }

// tagAgent records the player's User-Agent on the subscriber's sessions from that address.
func (s *screens) tagAgent(sub int64, ip, agent string) {
	if agent == "" {
		return
	}
	if len(agent) > 160 {
		agent = agent[:160]
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, v := range s.byID[sub] {
		if v.IP == ip {
			v.Agent = agent
		}
	}
}

// lease is a device's permit to play a channel by multicast. It is one screen per device: changing channel on the
// same device keeps it, and renewing it keeps it alive. At the limit it is refused; it never pushes out another
// device, since a multicast player cannot be stopped from here.
func (s *screens) lease(sub Subscriber, limit int, device int64, channel, ip string) bool {
	key := mcastKey(device)
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	list := s.byID[sub.ID]
	if list == nil {
		list = map[string]*session{}
		s.byID[sub.ID] = list
	}
	s.expire(list, now)
	if cur, ok := list[key]; ok {
		cur.seen, cur.Channel, cur.IP = now, channel, ip
		return true
	}
	if len(list) >= limit {
		return false
	}
	list[key] = &session{Session: Session{Subscriber: sub.ID, Username: sub.Username, Channel: channel, IP: ip, Kind: kindMulticast, Since: now.Unix()}, who: deviceViewer(device), seen: now, order: s.order.Add(1)}
	return true
}

// unlease gives a device's multicast screen back (the app stopped or moved to HTTP).
func (s *screens) unlease(sub int64, device int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if l := s.byID[sub]; l != nil {
		delete(l, mcastKey(device))
		if len(l) == 0 {
			delete(s.byID, sub)
		}
	}
}

// count is the number of streams of a subscriber now.
func (s *screens) count(id int64) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	list := s.byID[id]
	s.expire(list, s.now())
	return len(list)
}

// list reports every stream.
func (s *screens) list() []Session {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	out := []Session{}
	for _, l := range s.byID {
		s.expire(l, now)
		for _, v := range l {
			out = append(out, v.Session)
		}
	}
	return out
}

// kick ends every stream of a subscriber (cut off, deleted, new password).
func (s *screens) kick(id int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, v := range s.byID[id] {
		if v.cancel != nil {
			v.cancel()
		}
	}
	delete(s.byID, id)
}

// kickDevice ends the streams of one device (revoked, moved to another subscriber, signed out).
func (s *screens) kickDevice(id int64) {
	who := deviceViewer(id)
	s.mu.Lock()
	defer s.mu.Unlock()
	for sub, list := range s.byID {
		for k, v := range list {
			if v.who != who {
				continue
			}
			if v.cancel != nil {
				v.cancel()
			}
			delete(list, k)
		}
		if len(list) == 0 {
			delete(s.byID, sub)
		}
	}
}

// watching is who has streams open: the subscribers, each with its devices.
func (s *screens) watching() map[int64][]int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := map[int64][]int64{}
	for sub, list := range s.byID {
		out[sub] = nil
		for _, v := range list {
			if id, err := strconv.ParseInt(strings.TrimPrefix(v.who, devicePrefix), 10, 64); err == nil && strings.HasPrefix(v.who, devicePrefix) {
				out[sub] = append(out[sub], id)
			}
		}
	}
	return out
}
