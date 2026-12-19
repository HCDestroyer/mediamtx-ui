package iptv

import (
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"nodo/agent/internal/auth"
	"nodo/agent/internal/module"
)

// The Xtream Codes API as players speak it. Everything is GET with the user and password in the query or the path,
// which is why the listener is separate from the panel and should go behind TLS when it leaves the LAN.

// guesses slows down password guessing per address. A player that keeps sending a stale password is charged once.
var guesses = auth.NewLimiter(10, time.Second, 2*time.Minute)

// Handler serves the subscribers' listener.
func (m *Module) Handler() http.Handler {
	mux := http.NewServeMux()
	// Nodo TV on another port of this listener asks the API and the live channels from another origin.
	mux.HandleFunc("GET /player_api.php", anyOrigin(m.playerAPI))
	mux.HandleFunc("GET /panel_api.php", m.playerAPI)
	mux.HandleFunc("GET /get.php", m.getPlaylist)
	mux.HandleFunc("GET /xmltv.php", m.xmltv)
	// Some players (Smarters among them) send the same fields as a form.
	mux.HandleFunc("POST /player_api.php", m.playerAPI)
	mux.HandleFunc("POST /panel_api.php", m.playerAPI)
	mux.HandleFunc("POST /get.php", m.getPlaylist)
	mux.HandleFunc("POST /xmltv.php", m.xmltv)
	mux.HandleFunc("GET /live/{user}/{pass}/{file}", anyOrigin(m.live))
	mux.HandleFunc("GET /live/{user}/{pass}/{id}/{seg}", anyOrigin(m.liveSegment))
	mux.HandleFunc("GET /{user}/{pass}/{file}", m.live) // the short form some players use
	m.integrationRoutes(mux)
	m.deviceRoutes(mux)
	m.webTVRoutes(mux)
	m.relayRoutes(mux)
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = w.Write([]byte("Nodo IPTV\n"))
	})
	return m.guard(mux)
}

// anyOrigin lets a page of another origin read the answer: the credentials travel in the address, never in cookies.
func anyOrigin(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		next(w, r)
	}
}

func remoteIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// login checks the credentials with the limiter. It answers the request itself when the address must wait.
func (m *Module) login(w http.ResponseWriter, r *http.Request, user, pass string) (Subscriber, bool) {
	ip := remoteIP(r)
	if d := guesses.Wait(ip); d > 0 {
		w.Header().Set("Retry-After", strconv.Itoa(int(d.Seconds())+1))
		http.Error(w, "too many attempts", http.StatusTooManyRequests)
		return Subscriber{}, false
	}
	sub, err := m.store.Login(user, pass)
	if err != nil {
		if errors.Is(err, ErrBadLogin) {
			guesses.FailGuess(ip, user, pass)
		}
		return Subscriber{}, false
	}
	guesses.Succeed(ip)
	if first, _ := m.store.Seen(sub.ID, ip); first {
		m.firstLogin(sub)
	}
	return sub, true
}

// firstLogin is told the first time a subscriber ever logs in (the Argos connector reports it).
func (m *Module) firstLogin(sub Subscriber) {
	m.log.Info("IPTV subscriber logged in for the first time", "user", sub.Username)
	m.reportFirstLogin(sub)
}

// lineupItem is a channel a subscriber may watch.
type lineupItem struct {
	Num      int
	Channel  module.Channel
	Meta     ChannelMeta
	Category int64
}

// lineup is the channels of a subscriber in order, with their stream ids. Hidden services never appear.
func (m *Module) lineup(sub Subscriber) ([]lineupItem, error) {
	acc, err := m.store.AccessOf(sub)
	if err != nil {
		return nil, err
	}
	byID := map[string]module.Channel{}
	for _, c := range m.streams.Channels() {
		if !c.Hidden {
			byID[c.ID] = c
		}
	}
	var ids []string
	for _, id := range acc.Channels {
		if _, ok := byID[id]; ok {
			ids = append(ids, id)
		}
	}
	metas, err := m.store.ChannelMetas(ids)
	if err != nil {
		return nil, err
	}
	out := make([]lineupItem, 0, len(ids))
	for i, id := range ids {
		c := byID[id]
		num := c.Number
		if num == 0 {
			num = i + 1
		}
		out = append(out, lineupItem{Num: num, Channel: c, Meta: metas[id], Category: metas[id].CategoryID})
	}
	return out, nil
}

func xstatus(m *Module, sub Subscriber) string {
	switch {
	case sub.ExpiresAt != 0 && m.store.now().Unix() >= sub.ExpiresAt:
		return "Expired"
	case sub.State == StateActive:
		return "Active"
	case sub.State == StateGone:
		return "Banned"
	default:
		return "Disabled"
	}
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(v)
}

// originOf is the address the player used to reach this server, so every link it gets back goes the same way: the
// request itself, or what a reverse proxy in front (Nginx Proxy Manager, Traefik) says in X-Forwarded-Proto and
// X-Forwarded-Host. Behind a DST-NAT the Host header already holds the public address. A client that forges these
// headers only sends its own links astray.
func originOf(r *http.Request) (scheme, host, port string) {
	scheme = "http"
	if r.TLS != nil {
		scheme = "https"
	}
	if p := strings.ToLower(strings.TrimSpace(strings.Split(r.Header.Get("X-Forwarded-Proto"), ",")[0])); p == "http" || p == "https" {
		scheme = p
	}
	full := r.Host
	if fh := strings.TrimSpace(strings.Split(r.Header.Get("X-Forwarded-Host"), ",")[0]); fh != "" && !strings.ContainsAny(fh, "/ @?#") {
		full = fh
	}
	host = full
	if h, p, err := net.SplitHostPort(full); err == nil {
		host, port = h, p
	} else if xp := strings.TrimSpace(r.Header.Get("X-Forwarded-Port")); xp != "" && full != r.Host {
		port = xp
	}
	if port == "" {
		port = "80"
		if scheme == "https" {
			port = "443"
		}
	}
	return scheme, host, port
}

// publicOrigin is originOf as an address: "https://tv.example" (the usual port left out) or "http://host:8080".
func publicOrigin(r *http.Request) string {
	scheme, host, port := originOf(r)
	host = strings.Trim(host, "[]")
	if (scheme == "http" && port == "80") || (scheme == "https" && port == "443") {
		if strings.Contains(host, ":") {
			return scheme + "://[" + host + "]"
		}
		return scheme + "://" + host
	}
	return scheme + "://" + net.JoinHostPort(host, port)
}

func (m *Module) playerAPI(w http.ResponseWriter, r *http.Request) {
	q := xtreamParams(r)
	user, pass := q.Get("username"), q.Get("password")
	sub, ok := m.login(w, r, user, pass)
	if !ok {
		if w.Header().Get("Retry-After") == "" {
			writeJSON(w, map[string]any{"user_info": map[string]any{"auth": 0}})
		}
		return
	}
	switch q.Get("action") {
	case "":
		m.userInfo(w, r, sub, user, pass)
	case "get_live_categories":
		m.liveCategories(w, sub)
	case "get_live_streams":
		m.liveStreams(w, r, sub, q.Get("category_id"))
	case "get_short_epg":
		limit, _ := strconv.Atoi(q.Get("limit"))
		if limit <= 0 || limit > 50 {
			limit = 4
		}
		m.shortEPG(w, sub, q.Get("stream_id"), limit)
	case "get_simple_data_table":
		m.shortEPG(w, sub, q.Get("stream_id"), 0) // the whole guide of the channel
	case "get_vod_categories", "get_vod_streams", "get_series_categories", "get_series":
		writeJSON(w, []any{}) // no video on demand yet
	case "get_vod_info", "get_series_info":
		writeJSON(w, map[string]any{})
	default:
		writeJSON(w, []any{})
	}
}

func (m *Module) userInfo(w http.ResponseWriter, r *http.Request, sub Subscriber, user, pass string) {
	acc, err := m.store.AccessOf(sub)
	if err != nil {
		http.Error(w, "server error", http.StatusInternalServerError)
		return
	}
	var exp any
	if sub.ExpiresAt != 0 {
		exp = strconv.FormatInt(sub.ExpiresAt, 10)
	}
	scheme, host, port := originOf(r)
	now := m.store.now()
	info := map[string]any{
		"username":               user,
		"password":               pass,
		"message":                m.serverName(m.config()),
		"auth":                   1,
		"status":                 xstatus(m, sub),
		"exp_date":               exp,
		"is_trial":               "0",
		"active_cons":            strconv.Itoa(m.screens.count(sub.ID)),
		"created_at":             strconv.FormatInt(sub.Created, 10),
		"max_connections":        strconv.Itoa(acc.Screens),
		"allowed_output_formats": []string{"m3u8", "ts"},
	}
	httpsPort := ""
	if scheme == "https" {
		httpsPort = port
	}
	server := map[string]any{
		"url": host, "port": port, "https_port": httpsPort, "server_protocol": scheme, "rtmp_port": "",
		"timezone": "UTC", "timestamp_now": now.Unix(), "time_now": now.UTC().Format("2006-01-02 15:04:05"),
	}
	writeJSON(w, map[string]any{"user_info": info, "server_info": server})
}

func (m *Module) liveCategories(w http.ResponseWriter, sub Subscriber) {
	out := []map[string]any{}
	if !m.store.CanWatch(sub) {
		writeJSON(w, out)
		return
	}
	items, err := m.lineup(sub)
	if err != nil {
		http.Error(w, "server error", http.StatusInternalServerError)
		return
	}
	cats, err := m.store.Categories()
	if err != nil {
		http.Error(w, "server error", http.StatusInternalServerError)
		return
	}
	used := map[int64]bool{}
	var ids []int64
	for _, it := range items {
		if !used[it.Category] {
			used[it.Category] = true
			ids = append(ids, it.Category)
		}
	}
	sortCategories(ids, cats)
	names := map[int64]string{}
	for _, c := range cats {
		names[c.ID] = c.Name
	}
	for _, id := range ids {
		name := names[id]
		if name == "" {
			name = "Canales"
		}
		out = append(out, map[string]any{"category_id": strconv.FormatInt(id, 10), "category_name": name, "parent_id": 0})
	}
	writeJSON(w, out)
}

func (m *Module) liveStreams(w http.ResponseWriter, r *http.Request, sub Subscriber, category string) {
	out := []map[string]any{}
	if !m.store.CanWatch(sub) {
		writeJSON(w, out)
		return
	}
	items, err := m.lineup(sub)
	if err != nil {
		http.Error(w, "server error", http.StatusInternalServerError)
		return
	}
	for _, it := range items {
		cat := strconv.FormatInt(it.Category, 10)
		if category != "" && category != cat {
			continue
		}
		out = append(out, map[string]any{
			"num": it.Num, "name": it.Channel.Name, "stream_type": "live", "stream_id": it.Meta.StreamID,
			"stream_icon": logoURL(r, it.Meta.Logo, m.config().MonoLogos), "epg_channel_id": epgID(it), "added": "0", "category_id": cat,
			"category_ids": []int64{it.Category}, "custom_sid": "", "tv_archive": 0, "direct_source": "", "tv_archive_duration": 0,
		})
	}
	writeJSON(w, out)
}

func epgID(it lineupItem) string {
	if it.Meta.EPGID != "" {
		return it.Meta.EPGID
	}
	return it.Channel.ID
}

func m3uEscape(s string) string {
	return strings.NewReplacer(`"`, "'", "\r", " ", "\n", " ").Replace(s)
}

// getPlaylist is get.php: the M3U of the subscriber with ts (default) or HLS links.
func (m *Module) getPlaylist(w http.ResponseWriter, r *http.Request) {
	q := xtreamParams(r)
	user, pass := q.Get("username"), q.Get("password")
	sub, ok := m.login(w, r, user, pass)
	if !ok {
		if w.Header().Get("Retry-After") == "" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
		}
		return
	}
	if !m.store.CanWatch(sub) {
		http.Error(w, "account not active", http.StatusForbidden)
		return
	}
	items, err := m.lineup(sub)
	if err != nil {
		http.Error(w, "server error", http.StatusInternalServerError)
		return
	}
	cats, _ := m.store.Categories()
	names := map[int64]string{}
	for _, c := range cats {
		names[c.ID] = c.Name
	}
	ext := ".ts"
	if o := q.Get("output"); o == "m3u8" || o == "hls" {
		ext = ".m3u8"
	}
	text := buildM3U(publicOrigin(r), user, pass, items, names, q.Get("type") != "m3u", ext, m.config().MonoLogos)
	w.Header().Set("Content-Type", "audio/x-mpegurl; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="playlist.m3u"`)
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write([]byte(text))
}

// buildM3U writes a subscriber's playlist against origin ("http://host:port"): plus carries ids, logos, numbers and
// groups (#EXTINF with tvg-*), plain only the names. A gallery logo becomes an address on origin too.
func buildM3U(origin, user, pass string, items []lineupItem, groups map[int64]string, plus bool, ext string, mono bool) string {
	base := fmt.Sprintf("%s/live/%s/%s/", origin, url.PathEscape(user), url.PathEscape(pass))
	var b strings.Builder
	fmt.Fprintf(&b, "#EXTM3U url-tvg=\"%s/xmltv.php?username=%s&password=%s\"\n", origin, url.QueryEscape(user), url.QueryEscape(pass))
	for _, it := range items {
		group := groups[it.Category]
		if group == "" {
			group = "Canales"
		}
		if plus {
			logo := galleryLogoURL(it.Meta.Logo, mono)
			if strings.HasPrefix(logo, "/") {
				logo = origin + logo
			}
			fmt.Fprintf(&b, "#EXTINF:-1 tvg-id=\"%s\" tvg-name=\"%s\" tvg-logo=\"%s\" tvg-chno=\"%d\" group-title=\"%s\",%s\n",
				m3uEscape(epgID(it)), m3uEscape(it.Channel.Name), m3uEscape(logo), it.Num, m3uEscape(group), m3uEscape(it.Channel.Name))
		} else {
			fmt.Fprintf(&b, "#EXTINF:-1,%s\n", m3uEscape(it.Channel.Name))
		}
		fmt.Fprintf(&b, "%s%d%s\n", base, it.Meta.StreamID, ext)
	}
	return b.String()
}

// xmltv is the guide of the subscriber's channels: each with what it shows now and next, from the EIT of its source.
func (m *Module) xmltv(w http.ResponseWriter, r *http.Request) {
	q := xtreamParams(r)
	sub, ok := m.login(w, r, q.Get("username"), q.Get("password"))
	if !ok {
		if w.Header().Get("Retry-After") == "" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
		}
		return
	}
	type icon struct {
		Src string `xml:"src,attr"`
	}
	type channel struct {
		ID   string `xml:"id,attr"`
		Name string `xml:"display-name"`
		Icon *icon  `xml:"icon,omitempty"`
	}
	type text struct {
		Lang  string `xml:"lang,attr,omitempty"`
		Value string `xml:",chardata"`
	}
	type programme struct {
		Start   string `xml:"start,attr"`
		Stop    string `xml:"stop,attr,omitempty"`
		Channel string `xml:"channel,attr"`
		Title   text   `xml:"title"`
		Desc    *text  `xml:"desc,omitempty"`
	}
	type tv struct {
		XMLName    xml.Name    `xml:"tv"`
		Generator  string      `xml:"generator-info-name,attr"`
		Channels   []channel   `xml:"channel"`
		Programmes []programme `xml:"programme"`
	}
	doc := tv{Generator: "Nodo"}
	if m.store.CanWatch(sub) {
		items, err := m.lineup(sub)
		if err != nil {
			http.Error(w, "server error", http.StatusInternalServerError)
			return
		}
		for _, it := range items {
			c := channel{ID: epgID(it), Name: it.Channel.Name}
			if it.Meta.Logo != "" {
				c.Icon = &icon{Src: logoURL(r, it.Meta.Logo, m.config().MonoLogos)}
			}
			doc.Channels = append(doc.Channels, c)
			for _, p := range m.programmes(it.Channel.ID, 0) {
				if p.Start.IsZero() {
					continue
				}
				lang := iso639to1(p.Lang)
				pr := programme{Start: xmltvTime(p.Start), Channel: c.ID, Title: text{Lang: lang, Value: p.Title}}
				if p.Duration > 0 {
					pr.Stop = xmltvTime(p.Start.Add(p.Duration))
				}
				if p.Description != "" {
					pr.Desc = &text{Lang: lang, Value: p.Description}
				}
				doc.Programmes = append(doc.Programmes, pr)
			}
		}
	}
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write([]byte(xml.Header))
	_ = xml.NewEncoder(w).Encode(doc)
}

// channelFor resolves a stream id of the subscriber's lineup to its service.
// watchable answers whether the subscriber may play the stream id now, and the service it is: any channel of its
// lineup while it can watch, only the operator's channel while it is cut. allowed false means the account itself
// has no access (the caller tells the TV why); found false, that the channel is not one it may play.
func (m *Module) watchable(sub Subscriber, streamID string) (svc string, found, allowed bool) {
	if m.store.CanWatch(sub) {
		svc, found = m.channelFor(sub, streamID)
		return svc, found, true
	}
	if it, ok := m.cutItem(sub); ok && strconv.FormatInt(it.Meta.StreamID, 10) == streamID {
		return it.Channel.ID, true, true
	}
	return "", false, false
}

// cutItem is the operator's channel for a subscriber cut for not paying, when the operator set one and the service
// exists; it is outside any package.
func (m *Module) cutItem(sub Subscriber) (lineupItem, bool) {
	want := m.config().CutChannel
	if want <= 0 || sub.State != StateCut {
		return lineupItem{}, false
	}
	var ids []string
	byID := map[string]module.Channel{}
	for _, c := range m.streams.Channels() {
		if !c.Hidden {
			ids = append(ids, c.ID)
			byID[c.ID] = c
		}
	}
	metas, err := m.store.ChannelMetas(ids)
	if err != nil {
		return lineupItem{}, false
	}
	for _, id := range ids {
		if metas[id].StreamID == want {
			c := byID[id]
			num := c.Number
			if num == 0 {
				num = 1
			}
			return lineupItem{Num: num, Channel: c, Meta: metas[id], Category: metas[id].CategoryID}, true
		}
	}
	return lineupItem{}, false
}

func (m *Module) channelFor(sub Subscriber, streamID string) (string, bool) {
	n, err := strconv.ParseInt(streamID, 10, 64)
	if err != nil {
		return "", false
	}
	items, err := m.lineup(sub)
	if err != nil {
		return "", false
	}
	for _, it := range items {
		if it.Meta.StreamID == n {
			return it.Channel.ID, true
		}
	}
	return "", false
}

// live streams /live/<user>/<pass>/<stream_id>.ts (or without extension) and answers the HLS playlist of
// /live/<user>/<pass>/<stream_id>.m3u8.
func (m *Module) live(w http.ResponseWriter, r *http.Request) {
	user, pass, file := r.PathValue("user"), r.PathValue("pass"), r.PathValue("file")
	id, ext := file, ""
	if i := strings.LastIndexByte(file, '.'); i > 0 {
		id, ext = file[:i], file[i:]
	}
	if ext != "" && ext != ".ts" && ext != ".m3u8" {
		http.NotFound(w, r)
		return
	}
	sub, ok := m.login(w, r, user, pass)
	if !ok {
		if w.Header().Get("Retry-After") == "" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
		}
		return
	}
	m.serveLive(w, r, sub, id, ext, remoteIP(r))
}

// serveLive streams a channel of the subscriber's lineup by stream id: ".m3u8" answers the HLS playlist, anything
// else the continuous MPEG-TS. The caller has authenticated the subscriber.
func (m *Module) serveLive(w http.ResponseWriter, r *http.Request, sub Subscriber, id, ext, who string) {
	svc, ok, allowed := m.watchable(sub, id)
	if !allowed {
		m.denyAccount(w, r, sub)
		return
	}
	if !ok {
		http.NotFound(w, r)
		return
	}
	acc, err := m.store.AccessOf(sub)
	if err != nil {
		http.Error(w, "server error", http.StatusInternalServerError)
		return
	}
	if ext == ".m3u8" {
		if _, ok := m.screens.acquireTagged(r, sub, acc.Screens, svc, who, "hls", nil); !ok {
			m.denyScreens(w, r, sub, acc.Screens)
			return
		}
		// Segments live under /live/<user>/<pass>/<stream_id>/<n>.ts, which is where relative links resolve.
		r2 := r.Clone(r.Context())
		m.serveHLSAs(w, r2, sub, id, svc, "")
		return
	}
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	release, ok := m.screens.acquireTagged(r, sub, acc.Screens, svc, who, "ts", cancel)
	if !ok {
		m.denyScreens(w, r, sub, acc.Screens)
		return
	}
	defer release()
	m.streams.ServeTS(w, r.WithContext(ctx), svc, sub.Username)
}

// serveHLSAs maps the player's stream id path to the core's service id path. seg is "" for the playlist.
func (m *Module) serveHLSAs(w http.ResponseWriter, r *http.Request, sub Subscriber, streamID, svc, seg string) {
	rw := &hlsRewriter{ResponseWriter: w, from: url.PathEscape(svc) + "/", to: streamID + "/"}
	if seg == "" {
		m.streams.ServeHLS(rw, r, svc+".m3u8", sub.Username, "")
		rw.flush()
		return
	}
	m.streams.ServeHLS(w, r, svc+"/"+seg, sub.Username, "")
}

func (m *Module) liveSegment(w http.ResponseWriter, r *http.Request) {
	user, pass, id, seg := r.PathValue("user"), r.PathValue("pass"), r.PathValue("id"), r.PathValue("seg")
	if !strings.HasSuffix(seg, ".ts") {
		http.NotFound(w, r)
		return
	}
	sub, ok := m.login(w, r, user, pass)
	if !ok {
		if w.Header().Get("Retry-After") == "" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
		}
		return
	}
	m.serveSegment(w, r, sub, id, seg, remoteIP(r))
}

// serveSegment answers one HLS segment of a channel of the subscriber's lineup.
func (m *Module) serveSegment(w http.ResponseWriter, r *http.Request, sub Subscriber, id, seg, who string) {
	svc, ok, allowed := m.watchable(sub, id)
	if !allowed {
		m.denyAccount(w, r, sub)
		return
	}
	if !ok {
		http.NotFound(w, r)
		return
	}
	acc, err := m.store.AccessOf(sub)
	if err != nil {
		http.Error(w, "server error", http.StatusInternalServerError)
		return
	}
	if _, ok := m.screens.acquireTagged(r, sub, acc.Screens, svc, who, "hls", nil); !ok {
		m.denyScreens(w, r, sub, acc.Screens)
		return
	}
	m.serveHLSAs(w, r, sub, id, svc, seg)
}

// hlsRewriter buffers a playlist from the core and replaces the service id in its segment links with the stream id,
// so a player never learns internal ids and its relative links stay under its own path.
type hlsRewriter struct {
	http.ResponseWriter
	from, to string
	status   int
	buf      []byte
}

func (h *hlsRewriter) WriteHeader(code int) { h.status = code }

func (h *hlsRewriter) Write(p []byte) (int, error) {
	h.buf = append(h.buf, p...)
	return len(p), nil
}

func (h *hlsRewriter) flush() {
	if h.status == 0 {
		h.status = http.StatusOK
	}
	body := h.buf
	if h.status == http.StatusOK {
		body = []byte(strings.ReplaceAll(string(h.buf), h.from, h.to))
		h.ResponseWriter.Header().Del("Content-Length")
	}
	h.ResponseWriter.WriteHeader(h.status)
	_, _ = h.ResponseWriter.Write(body)
}

// xtreamParams are the fields of an Xtream request: the query, and for a POST the form too (the form wins).
func xtreamParams(r *http.Request) url.Values {
	q := r.URL.Query()
	if r.Method != http.MethodPost {
		return q
	}
	r.Body = http.MaxBytesReader(nil, r.Body, 1<<14)
	if err := r.ParseForm(); err == nil {
		for k, v := range r.PostForm {
			q[k] = v
		}
	}
	return q
}
