package radio

import (
	"encoding/json"
	"fmt"
	"html"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	listenWriteTimeout = 30 * time.Second
	// offAirGrace keeps a listener connected while a station without waiting audio has no source, so a source that
	// reconnects at once does not lose its audience.
	offAirGrace = 10 * time.Second
	listenChunk = 16 << 10
	metaMax     = 255 * 16
)

var bufPool = sync.Pool{New: func() any { b := make([]byte, listenChunk); return &b }}

// listener is someone playing a station.
type listener struct {
	addr, agent string
	since       time.Time
	bytes       atomic.Uint64
	skips       atomic.Int64
	kick        func()
	done        chan struct{} // closed by kick

	// Guarded by the mount's lock.
	pos  uint64
	pend []byte // Ogg headers to send before the ring
}

// join adds a listener at the burst before the live edge. It fails when the station is full.
func (m *mount) join(l *listener, burst time.Duration, max int) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed || (max > 0 && len(m.listeners) >= max) {
		return false
	}
	l.pos = m.startLocked(burst)
	if m.format == FormatOgg && len(m.hdr) > 0 && l.pos > m.hdrOff {
		l.pend = append([]byte(nil), m.hdr...)
	}
	m.listeners[l] = struct{}{}
	m.sessions++
	if len(m.listeners) > m.peak {
		m.peak = len(m.listeners)
	}
	return true
}

func (m *mount) leave(l *listener) {
	m.mu.Lock()
	delete(m.listeners, l)
	m.mu.Unlock()
}

// readState is what a listener's read found besides the bytes.
type readState struct {
	wake     <-chan struct{}
	title    string
	titleVer uint64
	onAir    bool
	closed   bool
}

// read copies the next bytes for a listener into dst. A listener that fell out of the ring jumps to the live edge.
func (m *mount) read(l *listener, dst []byte) (int, readState) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	rs := readState{wake: m.wake, title: m.title, titleVer: m.titleVer, onAir: m.active != nil, closed: m.closed}
	if m.closed {
		return 0, rs
	}
	n := 0
	if len(l.pend) > 0 {
		n = copy(dst, l.pend)
		l.pend = l.pend[n:]
		if len(l.pend) > 0 {
			return n, rs
		}
	}
	if l.pos < m.oldestLocked() {
		l.pos = m.liveLocked()
		l.skips.Add(1)
		if m.format == FormatOgg && len(m.hdr) > 0 && l.pos > m.hdrOff {
			l.pend = append([]byte(nil), m.hdr...)
			c := copy(dst[n:], l.pend)
			l.pend = l.pend[c:]
			n += c
			if len(l.pend) > 0 {
				return n, rs
			}
		}
	}
	for n < len(dst) && l.pos < m.head {
		i := int(l.pos % ringSize)
		end := len(m.data)
		if avail := m.head - l.pos; uint64(end-i) > avail {
			end = i + int(avail)
		}
		c := copy(dst[n:], m.data[i:end])
		n += c
		l.pos += uint64(c)
	}
	return n, rs
}

// metaBlock is an ICY metadata block: a length byte (in 16-byte units) and StreamTitle.
func metaBlock(title string) []byte {
	s := "StreamTitle='" + title + "';"
	if len(s) > metaMax {
		s = s[:metaMax-2] + "';"
	}
	n := (len(s) + 15) / 16
	b := make([]byte, 1+n*16)
	b[0] = byte(n)
	copy(b[1:], s)
	return b
}

// listen streams a station to a player.
func (s *server) listen(c net.Conn, req *http.Request, st Station, mt *mount) {
	cfg := s.m.settings()
	ip := clientIP(c, req.Header)
	mt.mu.RLock()
	onAir, ctype, kbps, rate := mt.active != nil, mt.ctype, mt.kbps, mt.rate
	var icy map[string]string
	if mt.active != nil {
		icy = mt.active.icy
	}
	mt.mu.RUnlock()
	if !onAir {
		respond(c, http.StatusNotFound, "text/plain", nil, "the station is off the air\n")
		return
	}
	limits, _ := s.m.lic.limits()
	if (cfg.MaxListeners > 0 && s.live.Load() >= int64(cfg.MaxListeners)) || (limits.Listeners > 0 && s.live.Load() >= int64(limits.Listeners)) {
		respond(c, http.StatusServiceUnavailable, "text/plain", nil, "the server is full\n")
		return
	}
	metaint := 0
	// Ogg carries its titles in its own pages; ICY blocks inside it would break the players.
	if req.Header.Get("Icy-MetaData") == "1" && cfg.MetaInt > 0 && !strings.Contains(ctype, "ogg") {
		metaint = cfg.MetaInt
	}
	if ctype == "" {
		ctype = "audio/mpeg"
	}
	var h strings.Builder
	h.WriteString("HTTP/1.0 200 OK\r\nServer: Nodo Radio\r\nConnection: close\r\n")
	fmt.Fprintf(&h, "Content-Type: %s\r\n", ctype)
	h.WriteString("Cache-Control: no-cache, no-store\r\nPragma: no-cache\r\nExpires: Mon, 26 Jul 1997 05:00:00 GMT\r\n")
	h.WriteString("X-Content-Type-Options: nosniff\r\n")
	h.WriteString(corsHeaders)
	hv := func(k, v string) {
		if v = strings.Map(func(r rune) rune {
			if r == '\r' || r == '\n' {
				return -1
			}
			return r
		}, v); v != "" {
			fmt.Fprintf(&h, "%s: %s\r\n", k, v)
		}
	}
	hv("icy-name", firstOf(st.Name, icy["name"]))
	hv("icy-description", firstOf(st.Description, icy["description"]))
	hv("icy-genre", firstOf(st.Genre, icy["genre"]))
	hv("icy-url", firstOf(st.URL, icy["url"]))
	pub := "0"
	if st.Public {
		pub = "1"
	}
	hv("icy-pub", pub)
	if kbps > 0 {
		hv("icy-br", fmt.Sprint(kbps))
	} else {
		hv("icy-br", icy["bitrate"])
	}
	if rate > 0 {
		hv("ice-audio-info", fmt.Sprintf("samplerate=%d", rate))
	}
	if metaint > 0 {
		hv("icy-metaint", fmt.Sprint(metaint))
	}
	h.WriteString("\r\n")
	_ = c.SetWriteDeadline(time.Now().Add(listenWriteTimeout))
	if _, err := c.Write([]byte(h.String())); err != nil || req.Method == http.MethodHead {
		return
	}
	if tc, ok := c.(*net.TCPConn); ok {
		_ = tc.SetNoDelay(true)
	}
	var once sync.Once
	l := &listener{addr: ip, agent: req.Header.Get("User-Agent"), since: time.Now(), done: make(chan struct{})}
	l.kick = func() {
		once.Do(func() {
			c.Close()
			close(l.done)
		})
	}
	if !mt.join(l, time.Duration(cfg.BurstMs)*time.Millisecond, st.MaxListeners) {
		return // the header is out: closing is the only answer left
	}
	s.m.lic.listened(s.live.Add(1))
	defer s.live.Add(-1)
	defer mt.leave(l)
	go func() { // a player that hangs up is seen at once, not at the next write
		var one [1]byte
		_ = c.SetReadDeadline(time.Time{})
		for {
			if _, err := c.Read(one[:]); err != nil {
				l.kick()
				return
			}
		}
	}()
	s.stream(c, mt, l, metaint)
}

func firstOf(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// stream copies the ring to the player as it fills, with ICY titles every metaint bytes when asked.
func (s *server) stream(c net.Conn, mt *mount, l *listener, metaint int) {
	bp := bufPool.Get().(*[]byte)
	defer bufPool.Put(bp)
	buf := *bp
	var (
		out      []byte
		left     = metaint
		sentVer  = ^uint64(0)
		offSince time.Time
	)
	for {
		n, rs := mt.read(l, buf)
		if rs.closed {
			return
		}
		if n == 0 {
			if !rs.onAir {
				if offSince.IsZero() {
					offSince = time.Now()
				} else if time.Since(offSince) > offAirGrace {
					return
				}
			} else {
				offSince = time.Time{}
			}
			select {
			case <-rs.wake:
			case <-l.done:
				return
			case <-time.After(time.Second):
			}
			continue
		}
		data := buf[:n]
		if metaint == 0 {
			out = data
		} else {
			out = out[:0]
			for len(data) > 0 {
				k := min(left, len(data))
				out = append(out, data[:k]...)
				data, left = data[k:], left-k
				if left == 0 {
					if rs.titleVer != sentVer {
						out = append(out, metaBlock(rs.title)...)
						sentVer = rs.titleVer
					} else {
						out = append(out, 0)
					}
					left = metaint
				}
			}
		}
		_ = c.SetWriteDeadline(time.Now().Add(listenWriteTimeout))
		if _, err := c.Write(out); err != nil {
			return
		}
		l.bytes.Add(uint64(len(out)))
		mt.bytesOut.Add(uint64(len(out)))
	}
}

// status answers /status-json.xsl the way Icecast does, so station websites and widgets work unchanged: one station
// on the air is an object, several are an array.
func (s *server) status(c net.Conn, req *http.Request) {
	base := s.baseURL(req)
	var sources []map[string]any
	var mounts []Station
	for _, st := range s.m.stationsSorted() {
		mounts = append(mounts, st)
		for _, o := range st.Outputs {
			out := st
			out.ID = o.ID
			mounts = append(mounts, out)
		}
	}
	for _, st := range mounts {
		_, mt, ok := s.m.lookup(st.ID)
		if !ok {
			continue
		}
		v := mt.view()
		if !v.OnAir {
			continue
		}
		src := map[string]any{
			"listenurl":            base + "/" + url.PathEscape(st.ID),
			"server_name":          st.Name,
			"server_description":   st.Description,
			"genre":                st.Genre,
			"server_url":           st.URL,
			"server_type":          v.ContentType,
			"title":                v.Title,
			"listeners":            v.Listeners,
			"listener_peak":        v.Peak,
			"stream_start_iso8601": v.Since.Format(time.RFC3339),
			"dummy":                nil,
		}
		if v.Kbps > 0 {
			src["bitrate"] = v.Kbps
			src["audio_info"] = fmt.Sprintf("bitrate=%d", v.Kbps)
		}
		sources = append(sources, src)
	}
	stats := map[string]any{
		"admin": "", "location": "", "server_id": "Nodo Radio", "host": req.Host,
		"server_start_iso8601": s.started.Format(time.RFC3339),
	}
	switch len(sources) {
	case 0:
	case 1:
		stats["source"] = sources[0]
	default:
		stats["source"] = sources
	}
	b, _ := json.Marshal(map[string]any{"icestats": stats})
	respond(c, http.StatusOK, "application/json; charset=utf-8", nil, string(b))
}

// index is a small page listing the stations on the air, for whoever opens the radio port in a browser.
func (s *server) index(c net.Conn, req *http.Request) {
	var b strings.Builder
	b.WriteString("<!doctype html><meta charset=utf-8><meta name=viewport content='width=device-width'>" +
		"<title>Nodo Radio</title><style>body{font-family:system-ui;margin:2rem;max-width:40rem}li{margin:.5rem 0;" +
		"overflow-wrap:anywhere}</style><h1>Nodo Radio</h1><ul>")
	for _, st := range s.m.stationsSorted() {
		_, mt, ok := s.m.lookup(st.ID)
		if !ok || !mt.view().OnAir {
			continue
		}
		id := url.PathEscape(st.ID)
		fmt.Fprintf(&b, "<li><a href='/%s'>%s</a> · <a href='/%s.m3u'>M3U</a> · <a href='/%s.pls'>PLS</a><br><small>%s</small>",
			id, html.EscapeString(st.Name), id, id, html.EscapeString(mt.view().Title))
	}
	b.WriteString("</ul>")
	respond(c, http.StatusOK, "text/html; charset=utf-8", nil, b.String())
}
