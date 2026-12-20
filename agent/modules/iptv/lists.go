package iptv

import (
	"crypto/rand"
	"encoding/base32"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"nodo/agent/internal/httpx"
)

// A subscriber's playlist can be downloaded from the panel, or its links copied, without anyone knowing the
// password (kept only as a hash): the list carries the subscriber's list key instead, which plays that subscriber's
// channels under the same screens and state, and opens nothing else. A list that leaks is closed by changing the key;
// the password and the TVs signed in with it stay as they are.

const listKeyPrefix = "k_"

// ListKey returns the subscriber's list key, making one the first time or when rotate.
func (s *Store) ListKey(id int64, rotate bool) (string, error) {
	var key string
	if err := s.db.QueryRow(`SELECT list_key FROM subscribers WHERE id = ?`, id).Scan(&key); err != nil {
		return "", ErrNotFound
	}
	if key != "" && !rotate {
		return key, nil
	}
	b := make([]byte, 15)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	key = listKeyPrefix + strings.ToLower(base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(b))
	if _, err := s.exec(`UPDATE subscribers SET list_key = ? WHERE id = ?`, key, id); err != nil {
		return "", err
	}
	s.forgetLogins()
	return key, nil
}

// ListLinks are the addresses a player takes, with the list key in place of the password.
type ListLinks struct {
	// Origins are the addresses to choose from: the public ones of the settings first, then this server as the panel
	// sees it. Server is the one these links use.
	Origins  []string `json:"origins"`
	Server   string   `json:"server"`
	Username string   `json:"username"`
	Key      string   `json:"key"`
	M3UPlus  string   `json:"m3uPlus"`
	M3U      string   `json:"m3u"`
	HLS      string   `json:"hls"`
	EPG      string   `json:"epg"`
}

// listenerOrigin is the subscribers' server as the panel's own visitor reaches it: the listener's address when it
// names one, else the host the panel was opened with, on the listener's port.
func (m *Module) listenerOrigin(r *http.Request) string {
	listen := m.config().Listen
	host, port, err := net.SplitHostPort(listen)
	if err != nil {
		return ""
	}
	if host == "" || host == "0.0.0.0" || host == "::" {
		_, host, _ = originOf(r)
	}
	return "http://" + net.JoinHostPort(strings.Trim(host, "[]"), port)
}

// listOrigins are the addresses a list may be built with, and the one asked for (?origin=N), else the first.
func (m *Module) listOrigins(r *http.Request) (all []string, chosen string) {
	all = append(all, m.config().PublicURLs...)
	if o := m.listenerOrigin(r); o != "" && !slices.Contains(all, o) {
		all = append(all, o)
	}
	if len(all) == 0 {
		return nil, ""
	}
	i, _ := strconv.Atoi(r.URL.Query().Get("origin"))
	if i < 0 || i >= len(all) {
		i = 0
	}
	return all, all[i]
}

func (m *Module) listLinks(r *http.Request, sub Subscriber, key string) ListLinks {
	all, o := m.listOrigins(r)
	q := "username=" + url.QueryEscape(sub.Username) + "&password=" + url.QueryEscape(key)
	return ListLinks{
		Origins: all, Server: o, Username: sub.Username, Key: key,
		M3UPlus: o + "/get.php?" + q + "&type=m3u_plus&output=ts",
		M3U:     o + "/get.php?" + q + "&type=m3u&output=ts",
		HLS:     o + "/get.php?" + q + "&type=m3u_plus&output=m3u8",
		EPG:     o + "/xmltv.php?" + q,
	}
}

func (m *Module) subscriberFor(w http.ResponseWriter, r *http.Request) (Subscriber, bool) {
	id, ok := pathID(w, r)
	if !ok {
		return Subscriber{}, false
	}
	sub, err := m.store.Subscriber(id)
	if err != nil {
		fail(w, err)
		return Subscriber{}, false
	}
	return sub, true
}

// getLists answers GET /api/v1/iptv/subscribers/{id}/lists: the links, making the key the first time.
func (m *Module) getLists(w http.ResponseWriter, r *http.Request) {
	sub, ok := m.subscriberFor(w, r)
	if !ok {
		return
	}
	key, err := m.store.ListKey(sub.ID, false)
	if err != nil {
		fail(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, m.listLinks(r, sub, key))
}

// rotateListKey takes POST /api/v1/iptv/subscribers/{id}/lists/key: a new key; the old lists stop working.
func (m *Module) rotateListKey(w http.ResponseWriter, r *http.Request) {
	sub, ok := m.subscriberFor(w, r)
	if !ok {
		return
	}
	key, err := m.store.ListKey(sub.ID, true)
	if err != nil {
		fail(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, m.listLinks(r, sub, key))
}

// getListFile answers GET /api/v1/iptv/subscribers/{id}/lists/file?type=m3u_plus|m3u&output=ts|m3u8: the playlist
// itself, as the panel downloads it.
func (m *Module) getListFile(w http.ResponseWriter, r *http.Request) {
	sub, ok := m.subscriberFor(w, r)
	if !ok {
		return
	}
	if m.streams == nil {
		fail(w, ErrNotFound)
		return
	}
	key, err := m.store.ListKey(sub.ID, false)
	if err != nil {
		fail(w, err)
		return
	}
	items, err := m.lineup(sub)
	if err != nil {
		fail(w, err)
		return
	}
	cats, _ := m.store.Categories()
	names := map[int64]string{}
	for _, c := range cats {
		names[c.ID] = c.Name
	}
	ext := ".ts"
	if o := r.URL.Query().Get("output"); o == "m3u8" || o == "hls" {
		ext = ".m3u8"
	}
	_, origin := m.listOrigins(r)
	text := buildM3U(origin, sub.Username, key, items, names, r.URL.Query().Get("type") != "m3u", ext, m.config().MonoLogos)
	w.Header().Set("Content-Type", "audio/x-mpegurl; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="`+sub.Username+`.m3u"`)
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write([]byte(text))
}
