package radio

import (
	"bufio"
	"context"
	"crypto/subtle"
	"errors"
	"fmt"
	"io"
	"maps"
	"net"
	"net/http"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	srt "github.com/datarhei/gosrt"

	"nodo/agent/internal/auth"
)

const (
	handshakeTimeout = 10 * time.Second
	// sourceTimeout closes a source that sends nothing; the station is free for another one.
	sourceTimeout = 10 * time.Second
	readSize      = 16 << 10
	failLimit     = 5
	failWindow    = time.Minute
	failBan       = time.Minute
	failMax       = 10000 // addresses remembered at once
)

// server is the radio port: one listener for Icecast sources, listeners, playlists and status, and one for
// SHOUTcast v1 sources.
type server struct {
	m        *Module
	main, sc net.Listener
	srt      srt.Listener
	srtConns map[srt.Conn]struct{}
	wg       sync.WaitGroup
	mu       sync.Mutex
	conns    map[net.Conn]string // each one's addrKey
	addrs    map[string]int      // connections by addrKey
	closed   bool
	live     atomic.Int64 // listeners on the whole server
	seatMu   sync.Mutex
	seats    map[string]int // and by their key (seats.go)
	started  time.Time
	hls      hlsSessions
	stopHLS  context.CancelFunc
}

// restart opens the radio port again with the current settings. The old one closes without m.mu: its handlers need
// it to finish. m.portMu is held.
func (m *Module) restart() {
	m.mu.Lock()
	old := m.srv
	m.srv = nil
	m.mu.Unlock()
	if old != nil {
		old.close()
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.ctx.Err() == nil {
		m.openPortLocked()
	}
}

// restartSRT is restart for the SRT port alone: listeners and the other sources stay. m.portMu is held.
func (m *Module) restartSRT() {
	m.mu.Lock()
	s, port := m.srv, m.st.Settings.SRTPort
	m.mu.Unlock()
	if s == nil {
		return
	}
	s.closeSRT()
	err := s.openSRT(port)
	m.mu.Lock()
	defer m.mu.Unlock()
	if strings.HasPrefix(m.srvErr, srtErr) {
		m.srvErr = ""
	}
	if err != nil {
		m.srvErr = srtErr + err.Error()
	}
}

// srtErr starts the port's error when it is the SRT one's.
const srtErr = "SRT: "

func (m *Module) openPortLocked() {
	if m.st.Settings.Off {
		m.srvErr = ""
		return
	}
	s := &server{m: m, conns: map[net.Conn]string{}, addrs: map[string]int{}, seats: map[string]int{}, srtConns: map[srt.Conn]struct{}{}, started: time.Now(),
		hls: hlsSessions{all: map[string]*hlsSession{}, addr: map[string]int{}}}
	cfg := m.st.Settings
	ln, err := net.Listen("tcp", m.addr(cfg.Port))
	if err != nil {
		m.srvErr = err.Error()
		m.log.Error("radio port", "port", cfg.Port, "err", err)
		return
	}
	s.main = ln
	m.srvErr = ""
	if p := cfg.shoutcastPort(); p > 0 {
		sc, err := net.Listen("tcp", m.addr(p))
		if err != nil {
			m.log.Error("SHOUTcast port", "port", p, "err", err)
			m.srvErr = err.Error()
		} else {
			s.sc = sc
		}
	}
	m.srv = s
	ctx, cancel := context.WithCancel(m.ctx)
	s.stopHLS = cancel
	s.wg.Add(2)
	go s.runHLS(ctx)
	go s.accept(s.main, s.handle)
	if s.sc != nil {
		s.wg.Add(1)
		go s.accept(s.sc, s.handleShoutcast)
	}
	if err := s.openSRT(cfg.SRTPort); err != nil {
		m.srvErr = srtErr + err.Error()
	}
}

func (s *server) openSRT(port int) error {
	if port <= 0 {
		return nil
	}
	ln, err := srt.Listen("srt", s.m.addr(port), srtConfig())
	if err != nil {
		s.m.log.Error("SRT port", "port", port, "err", err)
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		ln.Close()
		return nil
	}
	s.srt = ln
	s.wg.Add(1)
	go s.acceptSRT(ln)
	return nil
}

// closeSRT closes the SRT port and disconnects its sources.
func (s *server) closeSRT() {
	s.mu.Lock()
	ln := s.srt
	s.srt = nil
	conns := slices.Collect(maps.Keys(s.srtConns))
	s.mu.Unlock()
	for _, c := range conns {
		c.Close()
	}
	if ln != nil {
		ln.Close()
	}
}

func (s *server) accept(ln net.Listener, handle func(net.Conn)) {
	defer s.wg.Done()
	for {
		c, err := ln.Accept()
		if err != nil {
			if errors.Is(err, net.ErrClosed) {
				return
			}
			time.Sleep(50 * time.Millisecond)
			continue
		}
		if !s.track(c, true) { // full, or closing: then Accept says so
			c.Close()
			continue
		}
		s.wg.Add(1)
		go func() {
			defer s.wg.Done()
			defer s.track(c, false)
			defer c.Close()
			handle(c)
		}()
	}
}

// track counts a connection; false when there is no room for it, or the server is closing.
func (s *server) track(c net.Conn, add bool) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if add {
		k := addrKey(c.RemoteAddr())
		if s.closed || len(s.conns) >= connMax || (k != "" && s.addrs[k] >= connPerAddr) {
			return false
		}
		s.conns[c] = k
		if k != "" {
			s.addrs[k]++
		}
		return true
	}
	if k, ok := s.conns[c]; ok {
		delete(s.conns, c)
		if k != "" {
			if s.addrs[k]--; s.addrs[k] <= 0 {
				delete(s.addrs, k)
			}
		}
	}
	return true
}

func (s *server) close() {
	s.mu.Lock()
	s.closed = true
	for c := range s.conns {
		c.Close()
	}
	s.mu.Unlock()
	s.stopHLS()
	s.main.Close()
	if s.sc != nil {
		s.sc.Close()
	}
	s.closeSRT()
	s.wg.Wait()
}

// srtAddr is the SRT listen address; empty when it is off.
func (s *server) srtAddr() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.srt == nil {
		return ""
	}
	return s.srt.Addr().String()
}

// listening is the main and the SHOUTcast listen addresses.
func (s *server) listening() (string, string) {
	sc := ""
	if s.sc != nil {
		sc = s.sc.Addr().String()
	}
	return s.main.Addr().String(), sc
}

func (s *server) handle(c net.Conn) {
	_ = c.SetReadDeadline(time.Now().Add(handshakeTimeout))
	in := &headLimit{r: c, left: headMax}
	br := bufio.NewReaderSize(in, readSize)
	req, err := http.ReadRequest(br)
	if err != nil {
		return
	}
	in.left = -1
	switch req.Method {
	case "SOURCE", http.MethodPut:
		s.source(c, br, req)
	case http.MethodGet, http.MethodHead:
		s.get(c, req)
	case http.MethodPost:
		if req.URL.Path == "/nodo/check" {
			s.check(c, req)
			return
		}
		respond(c, http.StatusNotFound, "text/plain", nil, "not found\n")
	case http.MethodOptions:
		respond(c, http.StatusNoContent, "", nil, "")
	default:
		respond(c, http.StatusMethodNotAllowed, "text/plain", nil, "method not allowed\n")
	}
}

// respond writes a whole answer and closes the exchange.
func respond(c net.Conn, code int, ctype string, extra http.Header, body string) {
	respondBytes(c, code, ctype, extra, []byte(body))
}

func respondBytes(c net.Conn, code int, ctype string, extra http.Header, body []byte) {
	var b strings.Builder
	fmt.Fprintf(&b, "HTTP/1.0 %d %s\r\n", code, http.StatusText(code))
	if ctype != "" {
		fmt.Fprintf(&b, "Content-Type: %s\r\n", ctype)
	}
	b.WriteString("Server: Nodo Radio\r\nConnection: close\r\n")
	if extra.Get("Cache-Control") == "" {
		b.WriteString("Cache-Control: no-cache\r\n")
	}
	b.WriteString(corsHeaders)
	for k, vs := range extra {
		for _, v := range vs {
			fmt.Fprintf(&b, "%s: %s\r\n", k, v)
		}
	}
	fmt.Fprintf(&b, "Content-Length: %d\r\n\r\n", len(body))
	// A slow phone (32 kbps) still gets a picture or a segment whole.
	_ = c.SetWriteDeadline(time.Now().Add(handshakeTimeout + time.Duration(len(body)>>12)*time.Second))
	_, _ = (&net.Buffers{[]byte(b.String()), body}).WriteTo(c)
}

const corsHeaders = "Access-Control-Allow-Origin: *\r\n" +
	"Access-Control-Allow-Headers: Origin, Accept, X-Requested-With, Content-Type, Icy-MetaData, Range\r\n" +
	"Access-Control-Allow-Methods: GET, HEAD, OPTIONS\r\n" +
	"Access-Control-Expose-Headers: icy-br, icy-description, icy-genre, icy-metaint, icy-name, icy-pub, icy-url\r\n"

func equal(a, b string) bool {
	return a != "" && subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}

// authFail counts the wrong passwords of an address.
type authFail struct {
	n     int
	first time.Time
	until time.Time
}

// banned says whether an address must wait after wrong passwords. Whoever has IPv6 has a whole /64 to guess from: it
// counts as one.
func (m *Module) banned(ip string) bool {
	m.failsMu.Lock()
	defer m.failsMu.Unlock()
	f := m.fails[auth.NetKey(ip)]
	return f != nil && time.Now().Before(f.until)
}

func (m *Module) failed(ip string) {
	m.failsMu.Lock()
	defer m.failsMu.Unlock()
	now, key := time.Now(), auth.NetKey(ip)
	f := m.fails[key]
	if f == nil || now.Sub(f.first) > failWindow {
		if f == nil && len(m.fails) >= failMax && !m.failRoomLocked(now) {
			return // every place is of someone who waits
		}
		f = &authFail{first: now}
		m.fails[key] = f
	}
	f.n++
	if f.n >= failLimit {
		f.until = now.Add(failBan)
		m.log.Warn("too many wrong source passwords", "ip", ip)
	}
}

// failRoomLocked forgets the old failures and, if that is not enough, those of whoever does not wait yet. It looks at
// most once a second, and says whether there is a place. m.failsMu is held.
func (m *Module) failRoomLocked(now time.Time) bool {
	if now.Sub(m.failsSwept) < time.Second {
		return false
	}
	m.failsSwept = now
	for _, all := range []bool{false, true} {
		for k, f := range m.fails {
			if now.After(f.until) && (all || now.Sub(f.first) > failWindow) {
				delete(m.fails, k)
			}
		}
		if len(m.fails) < failMax {
			return true
		}
	}
	return false
}

// source takes an Icecast source: SOURCE (Icecast 1/2) or PUT (Icecast 2.4+) with Basic auth.
func (s *server) source(c net.Conn, br *bufio.Reader, req *http.Request) {
	ip := clientIP(c, req.Header)
	if s.m.banned(ip) {
		respond(c, http.StatusTooManyRequests, "text/plain", nil, "too many wrong passwords, wait a minute\n")
		return
	}
	id := strings.TrimPrefix(req.URL.Path, "/")
	_, pass, _ := req.BasicAuth()
	st, in, mt, ok := s.m.byPassword(id, pass)
	if !ok {
		if _, _, exists := s.m.lookup(id); !exists && id != "" { // without a station the password was tried on them all
			respond(c, http.StatusNotFound, "text/plain", nil, "no such station\n")
			return
		}
		s.m.failed(ip)
		respond(c, http.StatusUnauthorized, "text/plain", http.Header{"WWW-Authenticate": {`Basic realm="Icecast2 Server"`}},
			"wrong password\n")
		return
	}
	if mt.inputBusy(in.ID) {
		respond(c, http.StatusForbidden, "text/plain", nil, "Mountpoint in use\n")
		return
	}
	if strings.EqualFold(req.Header.Get("Expect"), "100-continue") {
		_, _ = io.WriteString(c, "HTTP/1.1 100 Continue\r\n\r\n")
	}
	_ = c.SetWriteDeadline(time.Now().Add(handshakeTimeout))
	if _, err := io.WriteString(c, "HTTP/1.0 200 OK\r\nServer: Nodo Radio\r\n\r\n"); err != nil {
		return
	}
	icy := map[string]string{}
	for _, k := range []string{"ice-name", "ice-genre", "ice-description", "ice-url", "ice-public", "ice-bitrate", "ice-audio-info"} {
		if v := req.Header.Get(k); v != "" {
			icy[strings.TrimPrefix(k, "ice-")] = v
		}
	}
	var body io.Reader = br
	if len(req.TransferEncoding) > 0 && req.TransferEncoding[0] == "chunked" {
		body = req.Body
	}
	s.feed(c, body, st, in, mt, ip, req.Header.Get("User-Agent"), req.Header.Get("Content-Type"), icy)
}

// handleShoutcast takes a SHOUTcast v1 source: the password on the first line, then icy-* headers, then audio.
// "password:#2" (a DNAS 2 stream id) is accepted.
func (s *server) handleShoutcast(c net.Conn) {
	ip := clientIP(c, nil)
	_ = c.SetReadDeadline(time.Now().Add(handshakeTimeout))
	lim := &headLimit{r: c, left: headMax}
	br := bufio.NewReaderSize(lim, readSize)
	line, err := br.ReadString('\n')
	if err != nil {
		return
	}
	if s.m.banned(ip) {
		_, _ = io.WriteString(c, "invalid password\r\n")
		return
	}
	pass := strings.TrimRight(line, "\r\n")
	if i := strings.Index(pass, ":#"); i >= 0 {
		pass = pass[:i]
	}
	st, in, mt, ok := s.m.byPassword("", pass)
	if !ok {
		s.m.failed(ip)
		_, _ = io.WriteString(c, "invalid password\r\n")
		return
	}
	if mt.inputBusy(in.ID) {
		_, _ = io.WriteString(c, "stream in use\r\n")
		return
	}
	_ = c.SetWriteDeadline(time.Now().Add(handshakeTimeout))
	if _, err := io.WriteString(c, "OK2\r\nicy-caps:11\r\n\r\n"); err != nil {
		return
	}
	icy, ctype := map[string]string{}, ""
	for {
		l, err := br.ReadString('\n')
		if err != nil {
			return
		}
		l = strings.TrimRight(l, "\r\n")
		if l == "" {
			break
		}
		k, v, _ := strings.Cut(l, ":")
		k, v = strings.ToLower(strings.TrimSpace(k)), strings.TrimSpace(v)
		switch {
		case k == "content-type":
			ctype = v
		case strings.HasPrefix(k, "icy-"):
			icy[strings.TrimPrefix(k, "icy-")] = v
		}
	}
	lim.left = -1
	if b, ok := icy["br"]; ok {
		icy["bitrate"] = b
	}
	if p, ok := icy["pub"]; ok {
		icy["public"] = p
	}
	s.feed(c, br, st, in, mt, ip, "SHOUTcast v1", ctype, icy)
}

// feed reads a source until it leaves or goes silent, writing its frames to the station.
func (s *server) feed(c net.Conn, r io.Reader, st Station, in Input, mt *mount, ip, agent, ctype string, icy map[string]string) {
	var once sync.Once
	buf := make([]byte, readSize)
	s.m.feedFrom(st, in, mt, ip, agent, ctype, icy, func() { once.Do(func() { c.Close() }) }, func() ([]byte, error) {
		_ = c.SetReadDeadline(time.Now().Add(sourceTimeout))
		n, err := r.Read(buf)
		return buf[:n], err
	})
}

// feedFrom puts a source on the station and writes what next returns (audio bytes, maybe none yet) until it fails.
// kick disconnects the source.
func (m *Module) feedFrom(st Station, in Input, mt *mount, ip, agent, ctype string, icy map[string]string, kick func(),
	next func() ([]byte, error)) {
	f := &feeder{input: in.ID, password: in.Password, name: in.Name, priority: in.Priority, addr: ip, agent: agent, ctype: ctype, since: time.Now(),
		icy: icy, kick: kick}
	if f.name == "" {
		f.name = in.ID
	}
	name := f.name // an edited station may change it later
	if !mt.addFeeder(f) {
		return
	}
	defer mt.removeFeeder(f)
	m.log.Info("source connected", "station", st.ID, "input", name, "ip", ip, "agent", agent, "type", ctype)
	defer func() {
		m.log.Info("source left", "station", st.ID, "input", name, "bytes", f.bytes.Load())
	}()
	fr := newFramer(ctype)
	var b batch
	for {
		p, err := next()
		if len(p) > 0 {
			b.reset()
			fr.push(p, b.add)
			b.format = fr.format
			mt.writeBatch(f, &b)
		}
		if err != nil {
			return
		}
	}
}

// metadata takes a new title: Icecast's /admin/metadata (Basic auth with the input's password) and SHOUTcast's
// /admin.cgi?pass=… Both answer the way the encoders expect.
func (s *server) metadata(c net.Conn, req *http.Request, shoutcast bool) {
	q := req.URL.Query()
	ip := clientIP(c, req.Header)
	if s.m.banned(ip) {
		respond(c, http.StatusTooManyRequests, "text/plain", nil, "too many wrong passwords\n")
		return
	}
	if q.Get("mode") != "updinfo" {
		respond(c, http.StatusBadRequest, "text/plain", nil, "only mode=updinfo\n")
		return
	}
	var (
		pass, station string
	)
	if shoutcast {
		pass = q.Get("pass")
		if i := strings.Index(pass, ":#"); i >= 0 {
			pass = pass[:i]
		}
	} else {
		_, pass, _ = req.BasicAuth()
		station = strings.TrimPrefix(q.Get("mount"), "/")
	}
	_, in, mt, ok := s.m.byPassword(station, pass)
	if !ok {
		s.m.failed(ip)
		respond(c, http.StatusUnauthorized, "text/plain", http.Header{"WWW-Authenticate": {`Basic realm="Icecast2 Server"`}},
			"wrong password\n")
		return
	}
	song := toUTF8(q.Get("song"), q.Get("charset"))
	if song == "" {
		if a, t := toUTF8(q.Get("artist"), q.Get("charset")), toUTF8(q.Get("title"), q.Get("charset")); a != "" && t != "" {
			song = a + " - " + t
		} else {
			song = a + t
		}
	}
	if len(song) > 1000 {
		song = song[:1000]
	}
	if !mt.setInputTitle(in.ID, song) {
		respond(c, http.StatusBadRequest, "text/plain", nil, "the source of this input is not connected\n")
		return
	}
	if shoutcast {
		respond(c, http.StatusOK, "text/html", nil, "<html><body>OK</body></html>\n")
		return
	}
	respond(c, http.StatusOK, "text/xml", nil,
		"<?xml version=\"1.0\"?>\n<iceresponse><message>Metadata update successful</message><return>1</return></iceresponse>\n")
}

// toUTF8 reads a title sent in charset (ISO-8859-1 or windows-1252 by most Windows encoders when it is not UTF-8).
func toUTF8(s, charset string) string {
	cs := strings.ToLower(charset)
	if (cs == "" || cs == "utf-8" || cs == "utf8") && utf8.ValidString(s) {
		return strings.TrimSpace(s)
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		b.WriteRune(rune(s[i]))
	}
	return strings.TrimSpace(b.String())
}

// setInputTitle sets the title of a connected input; false when none of its sources is connected.
func (m *mount) setInputTitle(input, title string) bool {
	m.mu.RLock()
	var target *feeder
	for _, f := range m.feeders {
		if !f.hold && f.input == input {
			target = f
		}
	}
	m.mu.RUnlock()
	if target == nil {
		return false
	}
	m.setTitle(target, title)
	return true
}

// get answers the GET and HEAD requests of the radio port.
func (s *server) get(c net.Conn, req *http.Request) {
	p := req.URL.Path
	switch {
	case p == "/admin/metadata" || p == "/admin/metadata.xsl":
		s.metadata(c, req, false)
	case p == "/admin.cgi":
		s.metadata(c, req, true)
	case p == "/status-json.xsl" || p == "/status.json":
		s.status(c, req)
	case p == "/" || p == "":
		s.index(c, req)
	case p == cabinaPath || strings.HasPrefix(p, cabinaPath+"/"):
		s.cabina(c, req, strings.TrimPrefix(p, cabinaPath))
	case strings.HasPrefix(p, pagePrefix):
		s.page(c, req, strings.TrimPrefix(p, pagePrefix))
	default:
		for _, ext := range []string{".m3u", ".pls"} {
			if base, ok := strings.CutSuffix(p, ext); ok {
				if st, _, exists := s.m.listenLookup(base); exists {
					s.playlist(c, req, st, ext)
					return
				}
			}
		}
		if base, ok := strings.CutSuffix(p, ".m3u8"); ok && strings.Count(p, "/") == 1 {
			if st, mt, exists := s.m.listenLookup(base); exists {
				s.hlsMaster(c, req, st, mt.id)
				return
			}
		}
		if base, file, ok := strings.Cut(strings.TrimPrefix(p, "/"), "/"); ok {
			if st, mt, exists := s.m.listenLookup(base); exists {
				s.hlsFile(c, req, st, mt, file)
				return
			}
		}
		st, mt, ok := s.m.listenLookup(p)
		if !ok {
			respond(c, http.StatusNotFound, "text/plain", nil, "no such station\n")
			return
		}
		s.listen(c, req, st, mt)
	}
}

// baseURL is how listeners reach the radio port.
func (s *server) baseURL(req *http.Request) string {
	if u := s.m.settings().PublicURL; u != "" {
		return strings.TrimRight(u, "/")
	}
	return "http://" + req.Host
}

// playlist answers <address>.m3u and .pls with the listeners' address (the one with the key).
func (s *server) playlist(c net.Conn, req *http.Request, st Station, ext string) {
	u := s.baseURL(req) + s.m.listenPathOf(st.ID)
	if ext == ".m3u" {
		respond(c, http.StatusOK, "audio/x-mpegurl", nil, "#EXTM3U\n#EXTINF:-1,"+st.Name+"\n"+u+"\n")
		return
	}
	respond(c, http.StatusOK, "audio/x-scpls", nil,
		"[playlist]\nNumberOfEntries=1\nFile1="+u+"\nTitle1="+st.Name+"\nLength1=-1\nVersion=2\n")
}
