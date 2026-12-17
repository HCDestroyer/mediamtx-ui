package play

import (
	"crypto/subtle"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"nodo/agent/internal/ts"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"nodo/agent/internal/service"
)

// Streams is what HTTP play needs from the service manager.
type Streams interface {
	Subscribe(id string) (*service.Subscription, error)
	PlayEntries() []service.PlayEntry
}

// Client is one connected viewer as the API reports it.
type Client struct {
	ID      int64  `json:"id"`
	Service string `json:"service"`
	IP      string `json:"ip"`
	User    string `json:"user,omitempty"`
	Since   int64  `json:"since"` // unix seconds
	Bytes   uint64 `json:"bytes"`
}

// viewer is the live record behind a Client; its counter is written by the streaming goroutine.
type viewer struct {
	Client
	bytes atomic.Uint64
	seen  atomic.Int64 // unix nanoseconds of the last request, for HLS viewers (which have no open connection)
}

// Handler serves /play/.
type Handler struct {
	store   *Store
	streams Streams
	now     func() time.Time
	// writeTimeout cuts a viewer that stops reading, instead of holding its goroutine forever.
	writeTimeout time.Duration

	mu      sync.Mutex
	clients map[int64]*viewer
	nextID  int64

	hls        map[string]*hlsSession // HLS segmenters by channel
	hlsViewers map[string]*viewer     // HLS viewers by channel, address and user
	hlsReaper  sync.Once
}

// NewHandler wires the handler.
func NewHandler(store *Store, streams Streams) *Handler {
	return &Handler{store: store, streams: streams, now: time.Now, writeTimeout: 10 * time.Second, clients: map[int64]*viewer{},
		hls: map[string]*hlsSession{}, hlsViewers: map[string]*viewer{}}
}

// Clients lists the connected viewers, oldest first.
func (h *Handler) Clients() []Client {
	h.mu.Lock()
	defer h.mu.Unlock()
	out := make([]Client, 0, len(h.clients))
	for _, v := range h.clients {
		c := v.Client
		c.Bytes = v.bytes.Load()
		out = append(out, c)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

func clientIP(r *http.Request) (netip.Addr, bool) {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	ip, err := netip.ParseAddr(host)
	return ip.Unmap(), err == nil
}

// authenticate returns the user a request belongs to. The token may come as ?token=, as a Bearer token or
// as the password of HTTP Basic (players that only understand user:pass@host URLs).
func authenticate(r *http.Request, users []User) (string, bool) {
	var offered []string
	if t := r.URL.Query().Get("token"); t != "" {
		offered = append(offered, t)
	}
	if auth := r.Header.Get("Authorization"); auth != "" {
		if t, ok := strings.CutPrefix(auth, "Bearer "); ok {
			offered = append(offered, t)
		}
		if _, pass, ok := r.BasicAuth(); ok {
			offered = append(offered, pass)
		}
	}
	for _, t := range offered {
		for _, u := range users {
			if subtle.ConstantTimeCompare([]byte(t), []byte(u.Token)) == 1 {
				return u.Name, true
			}
		}
	}
	return "", false
}

// gate applies, in order: enabled, address rules, authentication. It answers the request itself on failure.
func (h *Handler) gate(w http.ResponseWriter, r *http.Request) (user string, token string, ok bool) {
	cfg := h.store.Get()
	if !cfg.Enabled {
		http.NotFound(w, r) // off means off: the route does not exist
		return "", "", false
	}
	ip, valid := clientIP(r)
	if !valid || !h.store.Matcher().Allowed(ip) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return "", "", false
	}
	if cfg.RequireAuth {
		name, ok := authenticate(r, cfg.Users)
		if !ok {
			time.Sleep(200 * time.Millisecond) // slows down guessing
			w.Header().Set("WWW-Authenticate", `Basic realm="Nodo"`)
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return "", "", false
		}
		for _, u := range cfg.Users {
			if u.Name == name {
				return name, u.Token, true
			}
		}
	}
	return "", "", true
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", "GET")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	name := strings.TrimPrefix(r.URL.Path, "/play/")
	switch name {
	case "playlist.m3u", "playlist.m3u8":
		h.playlist(w, r, false)
	case "playlist-hls.m3u8", "playlist-hls.m3u":
		h.playlist(w, r, true)
	case "":
		http.NotFound(w, r)
	default:
		if id, kind, seq := parseHLSPath(name); kind != "" {
			h.serveHLS(w, r, id, kind, seq, name)
			return
		}
		h.stream(w, r, strings.TrimSuffix(name, ".ts"))
	}
}

// playlist lists the channels. Each entry points to the continuous MPEG-TS of the channel, or with hls to its HLS
// playlist (index.m3u8), for players and servers that want HLS.
func (h *Handler) playlist(w http.ResponseWriter, r *http.Request, hls bool) {
	user, token, ok := h.gate(w, r)
	_ = user
	if !ok {
		return
	}
	scheme, host := requestOrigin(r)
	var b strings.Builder
	b.WriteString("#EXTM3U\n")
	for _, e := range h.streams.PlayEntries() {
		if e.Hidden || !e.Running {
			continue
		}
		link := fmt.Sprintf("%s://%s/play/%s", scheme, host, url.PathEscape(e.ID))
		if hls {
			link += "/index.m3u8"
		}
		if token != "" {
			link += "?token=" + token
		}
		chno := ""
		if e.Number > 0 {
			chno = fmt.Sprintf(" tvg-chno=\"%d\"", e.Number)
		}
		fmt.Fprintf(&b, "#EXTINF:-1 tvg-id=%q%s group-title=\"Nodo\",%s\n%s\n", e.ID, chno, cleanTitle(e.Name), link)
	}
	file := "nodo.m3u"
	if hls {
		file = "nodo-hls.m3u8"
	}
	w.Header().Set("Content-Type", "audio/x-mpegurl; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="`+file+`"`)
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write([]byte(b.String()))
}

// requestOrigin is the scheme and host the client used to reach us, so the
// playlist links always point back where the request came from. Reverse
// proxies are honoured through X-Forwarded-*; the values only shape the answer
// sent to that same requester.
func requestOrigin(r *http.Request) (scheme, host string) {
	scheme, host = "http", r.Host
	if r.TLS != nil {
		scheme = "https"
	}
	if v := strings.TrimSpace(strings.Split(r.Header.Get("X-Forwarded-Proto"), ",")[0]); v == "http" || v == "https" {
		scheme = v
	}
	if v := strings.TrimSpace(strings.Split(r.Header.Get("X-Forwarded-Host"), ",")[0]); v != "" && !strings.ContainsAny(v, " /\\\r\n") {
		host = v
	}
	return scheme, host
}

// cleanTitle keeps a name on one line, the only thing an M3U entry cannot survive.
func cleanTitle(s string) string {
	return strings.Join(strings.Fields(strings.NewReplacer("\r", " ", "\n", " ").Replace(s)), " ")
}

func (h *Handler) stream(w http.ResponseWriter, r *http.Request, id string) {
	user, _, ok := h.gate(w, r)
	if !ok {
		return
	}
	h.serveTS(w, r, id, user, h.store.Get().MaxViewers)
}

// ServeTS streams a channel to a caller that something else already let in (the subscribers of the iptv module):
// no HTTP play rules, no HTTP play viewer limit. The viewer still shows in Clients under its user.
func (h *Handler) ServeTS(w http.ResponseWriter, r *http.Request, id, user string) {
	h.serveTS(w, r, id, user, 0)
}

// serveTS streams the channel; limit caps the viewers of the whole handler (0: no cap).
func (h *Handler) serveTS(w http.ResponseWriter, r *http.Request, id, user string, limit int) {
	hidden := true
	for _, e := range h.streams.PlayEntries() {
		if e.ID == id {
			hidden = e.Hidden
		}
	}
	if hidden { // unknown and hidden look the same
		http.NotFound(w, r)
		return
	}

	h.mu.Lock()
	if limit > 0 && len(h.clients) >= limit {
		h.mu.Unlock()
		http.Error(w, "too many viewers", http.StatusServiceUnavailable)
		return
	}
	h.mu.Unlock()

	sub, err := h.streams.Subscribe(id)
	switch {
	case errors.Is(err, service.ErrNotFound):
		http.NotFound(w, r)
		return
	case err != nil:
		w.Header().Set("Retry-After", "2")
		http.Error(w, "the channel is not running", http.StatusServiceUnavailable)
		return
	}
	defer sub.Close()

	ip, _ := clientIP(r)
	c := &viewer{Client: Client{Service: id, IP: ip.String(), User: user, Since: h.now().Unix()}}
	h.mu.Lock()
	h.nextID++
	c.ID = h.nextID
	h.clients[c.ID] = c
	h.mu.Unlock()
	defer func() {
		h.mu.Lock()
		delete(h.clients, c.ID)
		h.mu.Unlock()
	}()

	w.Header().Set("Content-Type", "video/mp2t")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Accel-Buffering", "no")
	// The stream goes out raw until the connection closes, as IPTV servers send it. Chunked transfer encoding is
	// valid HTTP/1.1, but some IPTV clients read the chunk headers as part of the stream and give up on it.
	w.Header().Set("Transfer-Encoding", "identity")
	rc := http.NewResponseController(w)
	w.WriteHeader(http.StatusOK)
	_ = rc.Flush()
	var pending [][]byte
	for {
		select {
		case data, open := <-sub.Data:
			if !open {
				return // the service stopped, or this viewer fell too far behind
			}
			// Whatever else is already queued goes out in the same write and flush: a viewer that is behind
			// catches up with fewer system calls, and one that keeps up still gets each batch at once.
			pending = append(pending[:0], data)
			size, closed := len(data), false
		drain:
			for size < writeGroup {
				select {
				case more, ok := <-sub.Data:
					if !ok {
						closed = true
						break drain
					}
					pending = append(pending, more)
					size += len(more)
				default:
					break drain
				}
			}
			_ = rc.SetWriteDeadline(h.now().Add(h.writeTimeout))
			n, err := (*net.Buffers)(&pending).WriteTo(w)
			c.bytes.Add(uint64(n))
			if err != nil || rc.Flush() != nil || closed {
				return
			}
		case <-r.Context().Done():
			return
		}
	}
}

// writeGroup is how much queued stream one write may carry.
const writeGroup = 256 << 10

// serveHLS answers an HLS playlist or segment of a channel.
func (h *Handler) serveHLS(w http.ResponseWriter, r *http.Request, id, kind string, seq uint64, name string) {
	user, _, ok := h.gate(w, r)
	if !ok {
		return
	}
	query := ""
	if t := r.URL.Query().Get("token"); t != "" {
		query = "?token=" + url.QueryEscape(t)
	}
	h.serveHLSAs(w, r, id, kind, seq, name, user, query, h.store.Get().MaxViewers)
}

// ServeHLS answers an HLS request of a caller that something else already let in, like ServeTS. name is the path
// under the caller's own prefix: "<id>.m3u8", "<id>/index.m3u8" or "<id>/<n>.ts"; query is appended to the segment
// links of a playlist ("" for none). It answers 404 to any other name.
func (h *Handler) ServeHLS(w http.ResponseWriter, r *http.Request, name, user, query string) {
	id, kind, seq := parseHLSPath(name)
	if kind == "" {
		http.NotFound(w, r)
		return
	}
	h.serveHLSAs(w, r, id, kind, seq, name, user, query, 0)
}

// serveHLSAs answers the request for user; limit caps the viewers of the whole handler (0: no cap). ?audio=<ISO
// 639-2> asks for one audio language: the playlist carries it to its segments, and each segment keeps only that audio.
func (h *Handler) serveHLSAs(w http.ResponseWriter, r *http.Request, id, kind string, seq uint64, name, user, query string, limit int) {
	audio := r.URL.Query().Get("audio")
	if !ts.ValidLanguage(audio) {
		audio = ""
	}
	hidden := true
	for _, e := range h.streams.PlayEntries() {
		if e.ID == id {
			hidden = e.Hidden
		}
	}
	if hidden {
		http.NotFound(w, r)
		return
	}
	h.hlsReaper.Do(func() {
		go func() {
			for range time.Tick(5 * time.Second) {
				h.reapHLS()
			}
		}()
	})
	ip, _ := clientIP(r)
	v, ok := h.hlsViewer(id, ip.String(), user, limit)
	if !ok {
		http.Error(w, "too many viewers", http.StatusServiceUnavailable)
		return
	}

	if kind == "segment" {
		h.mu.Lock()
		s := h.hls[id]
		h.mu.Unlock()
		var data []byte
		found := false
		if s != nil {
			s.touch()
			data, found = s.segment(seq)
		}
		if !found {
			http.NotFound(w, r) // gone from the window, or the session restarted
			return
		}
		if audio != "" {
			data = ts.KeepAudio(data, audio)
		}
		w.Header().Set("Content-Type", "video/mp2t")
		w.Header().Set("Cache-Control", "max-age=60")
		_ = http.NewResponseController(w).SetWriteDeadline(h.now().Add(4 * h.writeTimeout))
		n, _ := w.Write(data)
		v.bytes.Add(uint64(n))
		return
	}

	s, err := h.hlsFor(id)
	switch {
	case errors.Is(err, service.ErrNotFound):
		http.NotFound(w, r)
		return
	case err != nil:
		w.Header().Set("Retry-After", "2")
		http.Error(w, "the channel is not running", http.StatusServiceUnavailable)
		return
	}
	s.touch()
	s.wait(h.now().Add(hlsWaitFor), r.Context().Done())
	prefix := ""
	if !strings.Contains(name, "/") {
		prefix = url.PathEscape(id) + "/" // /play/<id>.m3u8: segments live under /play/<id>/
	}
	if audio != "" {
		if query == "" {
			query = "?audio=" + audio
		} else {
			query += "&audio=" + audio
		}
	}
	text, ready := s.playlist(prefix, query)
	if !ready {
		w.Header().Set("Retry-After", "2")
		http.Error(w, "the channel has no segment yet", http.StatusServiceUnavailable)
		return
	}
	w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write([]byte(text))
}

// hlsViewer records an HLS request as a viewer of the channel; false when the limit of viewers is reached (0: none).
func (h *Handler) hlsViewer(id, ip, user string, limit int) (*viewer, bool) {
	key := id + "\x00" + ip + "\x00" + user
	h.mu.Lock()
	defer h.mu.Unlock()
	v, ok := h.hlsViewers[key]
	if !ok {
		if limit > 0 && len(h.clients) >= limit {
			return nil, false
		}
		h.nextID++
		v = &viewer{Client: Client{ID: h.nextID, Service: id, IP: ip, User: user, Since: h.now().Unix()}}
		h.clients[v.ID] = v
		h.hlsViewers[key] = v
	}
	v.seen.Store(h.now().UnixNano())
	return v, true
}
