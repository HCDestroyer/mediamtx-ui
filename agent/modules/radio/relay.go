package radio

import (
	"bufio"
	"context"
	"crypto/tls"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httputil"
	"net/textproto"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Relays and forwards link a station with other servers. Both reconnect by themselves.
//
// A relay is an input with a URL: the station pulls that stream (Icecast, SHOUTcast, another Nodo Radio) and treats
// it as a booth with its priority, titles included. A network's program under the local booths, or a backup line
// over the waiting audio.
//
// A forward pushes what is on the air to another Icecast server as a source (a CDN, a backup server, a second Nodo
// Radio), and its titles with /admin/metadata. It connects while the station is on the air.

// Forward is a destination the station's audio is pushed to.
type Forward struct {
	ID   string `json:"id"`
	Name string `json:"name,omitempty"`
	// URL of the destination's mount point: http(s)://host:port/mount.
	URL      string `json:"url"`
	User     string `json:"user,omitempty"` // "source" when empty
	Password string `json:"password"`
	Disabled bool   `json:"disabled,omitempty"`
}

// linkState is how a relay or a forward is doing.
type linkState struct {
	Connected bool `json:"connected"`
	// Since: connected since, or failing since.
	Since time.Time `json:"since,omitzero"`
	Error string    `json:"error,omitempty"`
	Bytes uint64    `json:"bytes"`
	// Tries is the failed attempts in a row.
	Tries int `json:"tries,omitempty"`
}

// link is a running relay or forward.
type link struct {
	cancel context.CancelFunc
	done   chan struct{}
	conf   string // where it goes: a change restarts it
	// now is the rest of its settings, read at each connection.
	now   atomic.Pointer[linkSettings]
	mu    sync.Mutex
	st    linkState
	bytes atomic.Uint64
}

type linkSettings struct {
	st Station
	in Input
	fw Forward
}

func (l *link) up() {
	l.mu.Lock()
	l.st = linkState{Connected: true, Since: time.Now()}
	l.mu.Unlock()
}

// down records a failure; it reports whether it is the first of a row, the one worth a log line.
func (l *link) down(err error) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.st.Connected || l.st.Since.IsZero() {
		l.st.Since = time.Now()
	}
	l.st.Connected, l.st.Error = false, err.Error()
	l.st.Tries++
	return l.st.Tries == 1
}

func (l *link) state() linkState {
	l.mu.Lock()
	defer l.mu.Unlock()
	s := l.st
	s.Bytes = l.bytes.Load()
	return s
}

const (
	linkRetryMin = 2 * time.Second
	linkRetryMax = 30 * time.Second
	linkTimeout  = 10 * time.Second
	maxForwards  = 10
)

// Keys of a station's links.
func relayKey(station, input string) string { return station + "/in/" + input }
func forwardKey(station, fw string) string  { return station + "/fw/" + fw }

// syncLinksLocked starts, restarts and stops the relays and forwards of a station to match its settings.
func (m *Module) syncLinksLocked(s Station, mt *mount) {
	want := map[string]string{}
	if !s.Disabled && mt != nil {
		for _, in := range s.Inputs {
			if in.URL != "" {
				want[relayKey(s.ID, in.ID)] = in.URL
			}
		}
		for _, fw := range s.Forwards {
			if !fw.Disabled {
				want[forwardKey(s.ID, fw.ID)] = fw.URL + "\n" + fw.User + "\n" + fw.Password
			}
		}
	}
	prefix := s.ID + "/"
	for k, l := range m.links {
		if strings.HasPrefix(k, prefix) && !strings.HasPrefix(k, prefix+"out/") && want[k] != l.conf {
			l.cancel()
			<-l.done // runners never take m.mu
			delete(m.links, k)
		}
	}
	start := func(key, conf string, now linkSettings, run func(ctx context.Context, l *link)) {
		if l, ok := m.links[key]; ok {
			l.now.Store(&now)
			return
		}
		ctx, cancel := context.WithCancel(m.ctx)
		l := &link{cancel: cancel, done: make(chan struct{}), conf: conf}
		l.now.Store(&now)
		m.links[key] = l
		go func() {
			defer close(l.done)
			m.retry(ctx, l, run)
		}()
	}
	for _, in := range s.Inputs {
		if k := relayKey(s.ID, in.ID); want[k] != "" {
			start(k, want[k], linkSettings{st: s, in: in}, func(ctx context.Context, l *link) {
				now := l.now.Load()
				m.pull(ctx, l, now.st, now.in, mt)
			})
		}
	}
	for _, fw := range s.Forwards {
		if k := forwardKey(s.ID, fw.ID); want[k] != "" {
			start(k, want[k], linkSettings{st: s, fw: fw}, func(ctx context.Context, l *link) {
				now := l.now.Load()
				m.push(ctx, l, now.st, now.fw, mt)
			})
		}
	}
}

// stopLinksLocked stops every link of a station.
func (m *Module) stopLinksLocked(station string) {
	m.syncLinksLocked(Station{ID: station, Disabled: true}, nil)
}

// linkStates is the state of a station's links by "in/<input>", "fw/<forward>" and "out/<output>".
func (m *Module) linkStates(station string) map[string]linkState {
	m.mu.Lock()
	defer m.mu.Unlock()
	prefix := station + "/"
	var out map[string]linkState
	for k, l := range m.links {
		if strings.HasPrefix(k, prefix) {
			if out == nil {
				out = map[string]linkState{}
			}
			out[strings.TrimPrefix(k, prefix)] = l.state()
		}
	}
	return out
}

// retry runs a link again and again, waiting longer after each failure (2 s up to 30 s).
func (m *Module) retry(ctx context.Context, l *link, run func(ctx context.Context, l *link)) {
	wait := linkRetryMin
	for ctx.Err() == nil {
		start := time.Now()
		run(ctx, l)
		if ctx.Err() != nil {
			return
		}
		if time.Since(start) > time.Minute {
			wait = linkRetryMin
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		wait = min(wait*2, linkRetryMax)
	}
}

func (m *Module) linkDown(l *link, what, key string, err error) {
	if l.down(err) {
		m.log.Warn(what+" down", "link", key, "err", err)
	}
}

// ---- relay ----

// pull plays a relay's stream into the station until it ends or fails.
func (m *Module) pull(ctx context.Context, l *link, st Station, in Input, mt *mount) {
	key := relayKey(st.ID, in.ID)
	c, br, h, err := dialStream(ctx, in.URL)
	if err != nil {
		m.linkDown(l, "relay", key, err)
		return
	}
	stop := context.AfterFunc(ctx, func() { c.Close() })
	defer stop()
	defer c.Close()
	var body io.Reader = br
	if strings.EqualFold(h.Get("Transfer-Encoding"), "chunked") {
		body = httputil.NewChunkedReader(br)
	}
	metaint, _ := strconv.Atoi(h.Get("Icy-Metaint"))
	r := &icyReader{r: body, metaint: metaint, left: metaint, title: func(t string) { mt.setInputTitle(in.ID, toUTF8(t, "")) }}
	icy := map[string]string{}
	for k, v := range map[string]string{"name": "Icy-Name", "genre": "Icy-Genre", "url": "Icy-Url", "bitrate": "Icy-Br",
		"description": "Icy-Description"} {
		if x := h.Get(v); x != "" {
			icy[k] = x
		}
	}
	l.up()
	m.log.Info("relay connected", "link", key)
	buf := make([]byte, readSize)
	var readErr error
	var once sync.Once
	m.feedFrom(st, in, mt, hostOf(in.URL), "relay", h.Get("Content-Type"), icy, func() { once.Do(func() { c.Close() }) },
		func() ([]byte, error) {
			_ = c.SetReadDeadline(time.Now().Add(sourceTimeout))
			n, err := r.Read(buf)
			l.bytes.Add(uint64(n))
			readErr = err
			return buf[:n], err
		})
	if ctx.Err() != nil {
		return
	}
	var ne net.Error
	switch {
	case readErr == nil || errors.Is(readErr, io.EOF):
		readErr = errors.New("the stream ended")
	case errors.As(readErr, &ne) && ne.Timeout():
		readErr = errors.New("no audio for 10 s")
	}
	m.linkDown(l, "relay", key, readErr)
}

func hostOf(raw string) string {
	if u, err := url.Parse(raw); err == nil {
		return u.Host
	}
	return ""
}

// dialStream opens a stream URL by hand: SHOUTcast v1 servers answer "ICY 200 OK", which Go's HTTP client refuses.
// It follows up to three redirects.
func dialStream(ctx context.Context, raw string) (net.Conn, *bufio.Reader, textproto.MIMEHeader, error) {
	for hop := range 4 {
		u, err := url.Parse(raw)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return nil, nil, nil, fmt.Errorf("not an http(s) address: %s", raw)
		}
		c, err := dialURL(ctx, u, hop > 0)
		if err != nil {
			return nil, nil, nil, err
		}
		// A server that never answers does not keep the link from stopping.
		stop := context.AfterFunc(ctx, func() { c.Close() })
		defer stop()
		path := u.RequestURI()
		auth := ""
		if u.User != nil {
			p, _ := u.User.Password()
			auth = "Authorization: Basic " + base64.StdEncoding.EncodeToString([]byte(u.User.Username()+":"+p)) + "\r\n"
		}
		_ = c.SetDeadline(time.Now().Add(linkTimeout))
		_, err = fmt.Fprintf(c, "GET %s HTTP/1.0\r\nHost: %s\r\nUser-Agent: Nodo Radio relay\r\nIcy-MetaData: 1\r\nAccept: */*\r\n%s\r\n", path, u.Host, auth)
		if err != nil {
			c.Close()
			return nil, nil, nil, err
		}
		in := &headLimit{r: c, left: headMax}
		br := bufio.NewReaderSize(in, readSize)
		tp := textproto.NewReader(br)
		line, err := tp.ReadLine()
		if err != nil {
			c.Close()
			return nil, nil, nil, fmt.Errorf("no answer: %w", err)
		}
		h, err := tp.ReadMIMEHeader()
		if err != nil && in.left == 0 { // the cut may fall inside a line, which then looks like a bad one
			err, h = errHead, nil
		}
		if errors.Is(err, errHead) || err != nil && len(h) == 0 && !strings.HasPrefix(line, "ICY") {
			c.Close()
			return nil, nil, nil, fmt.Errorf("bad answer: %w", err)
		}
		in.left = -1
		_ = c.SetDeadline(time.Time{})
		code := 0
		if f := strings.Fields(line); len(f) >= 2 {
			code, _ = strconv.Atoi(f[1])
		}
		switch {
		case code == 200:
			return c, br, h, nil
		case code >= 300 && code < 400 && h.Get("Location") != "":
			c.Close()
			next, err := u.Parse(h.Get("Location"))
			if err != nil {
				return nil, nil, nil, err
			}
			raw = next.String()
		default:
			c.Close()
			return nil, nil, nil, fmt.Errorf("the server answered %q", strings.TrimSpace(line))
		}
	}
	return nil, nil, nil, errors.New("too many redirects")
}

func dialURL(ctx context.Context, u *url.URL, redirected bool) (net.Conn, error) {
	host := u.Host
	if u.Port() == "" {
		if u.Scheme == "https" {
			host = net.JoinHostPort(u.Hostname(), "443")
		} else {
			host = net.JoinHostPort(u.Hostname(), "80")
		}
	}
	d := &net.Dialer{Timeout: linkTimeout, Control: dialGuard(redirected)}
	if u.Scheme == "https" {
		td := &tls.Dialer{NetDialer: d, Config: &tls.Config{ServerName: u.Hostname()}}
		return td.DialContext(ctx, "tcp", host)
	}
	return d.DialContext(ctx, "tcp", host)
}

// icyReader takes the ICY title blocks out of a stream and passes the titles on.
type icyReader struct {
	r       io.Reader
	metaint int
	left    int
	title   func(string)
	last    string
}

func (ir *icyReader) Read(p []byte) (int, error) {
	if ir.metaint <= 0 {
		return ir.r.Read(p)
	}
	if ir.left == 0 {
		var n [1]byte
		if _, err := io.ReadFull(ir.r, n[:]); err != nil {
			return 0, err
		}
		if size := int(n[0]) * 16; size > 0 {
			meta := make([]byte, size)
			if _, err := io.ReadFull(ir.r, meta); err != nil {
				return 0, err
			}
			if t, ok := streamTitle(string(meta)); ok && t != ir.last {
				ir.last = t
				ir.title(t)
			}
		}
		ir.left = ir.metaint
	}
	n, err := ir.r.Read(p[:min(len(p), ir.left)])
	ir.left -= n
	return n, err
}

// streamTitle reads StreamTitle='…'; from an ICY block.
func streamTitle(meta string) (string, bool) {
	const key = "StreamTitle='"
	i := strings.Index(meta, key)
	if i < 0 {
		return "", false
	}
	rest := meta[i+len(key):]
	j := strings.Index(rest, "';")
	if j < 0 {
		j = strings.LastIndex(rest, "'")
	}
	if j < 0 {
		return "", false
	}
	return rest[:j], true
}

// ---- forward ----

// push sends the station's audio to a forward's destination while the station is on the air.
func (m *Module) push(ctx context.Context, l *link, st Station, fw Forward, mt *mount) {
	key := forwardKey(st.ID, fw.ID)
	// Wait for audio: an Icecast server drops a source that sends nothing.
	for !mt.onAir() {
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Second):
		}
	}
	u, err := url.Parse(fw.URL)
	if err != nil {
		m.linkDown(l, "forward", key, err)
		return
	}
	c, err := dialURL(ctx, u, false)
	if err != nil {
		m.linkDown(l, "forward", key, err)
		return
	}
	stop := context.AfterFunc(ctx, func() { c.Close() })
	defer stop()
	defer c.Close()
	ctype, kbps, format := mt.formatNow()
	user := fw.User
	if user == "" {
		user = "source"
	}
	var hdr strings.Builder
	fmt.Fprintf(&hdr, "SOURCE %s HTTP/1.0\r\nHost: %s\r\nAuthorization: Basic %s\r\nUser-Agent: Nodo Radio\r\nContent-Type: %s\r\n",
		u.EscapedPath(), u.Host, base64.StdEncoding.EncodeToString([]byte(user+":"+fw.Password)), ctype)
	pub := "0"
	if st.Public {
		pub = "1"
	}
	for k, v := range map[string]string{"ice-name": st.Name, "ice-genre": st.Genre, "ice-description": st.Description,
		"ice-url": st.URL, "ice-public": pub} {
		if v != "" {
			fmt.Fprintf(&hdr, "%s: %s\r\n", k, strings.NewReplacer("\r", " ", "\n", " ").Replace(v))
		}
	}
	if kbps > 0 {
		fmt.Fprintf(&hdr, "ice-bitrate: %d\r\n", kbps)
	}
	hdr.WriteString("\r\n")
	_ = c.SetDeadline(time.Now().Add(linkTimeout))
	if _, err := io.WriteString(c, hdr.String()); err != nil {
		m.linkDown(l, "forward", key, err)
		return
	}
	in := &headLimit{r: c, left: headMax}
	tp := textproto.NewReader(bufio.NewReader(in))
	line, err := tp.ReadLine()
	if err != nil {
		m.linkDown(l, "forward", key, fmt.Errorf("no answer: %w", err))
		return
	}
	if f := strings.Fields(line); len(f) < 2 || f[1] != "200" {
		switch {
		case len(f) >= 2 && f[1] == "401":
			err = errors.New("wrong user or password")
		case len(f) >= 2 && f[1] == "403":
			err = errors.New("the mount point is in use or not allowed")
		default:
			err = fmt.Errorf("the server answered %q", line)
		}
		m.linkDown(l, "forward", key, err)
		return
	}
	if _, err := tp.ReadMIMEHeader(); err != nil && in.left == 0 {
		m.linkDown(l, "forward", key, fmt.Errorf("bad answer: %w", errHead))
		return
	}
	_ = c.SetDeadline(time.Time{})
	l.up()
	m.log.Info("forward connected", "link", key)

	lst := &listener{done: make(chan struct{})}
	mt.attach(lst)
	buf := make([]byte, readSize)
	sentVer, offSince := ^uint64(0), time.Time{}
	for {
		n, rs := mt.read(lst, buf)
		if rs.closed || ctx.Err() != nil {
			return
		}
		if rs.titleVer != sentVer && format != FormatOgg {
			sentVer = rs.titleVer
			go forwardTitle(u, user, fw.Password, rs.title)
		}
		if n == 0 {
			if !rs.onAir {
				if offSince.IsZero() {
					offSince = time.Now()
				} else if time.Since(offSince) > offAirGrace {
					m.linkDown(l, "forward", key, errors.New("the station is off the air"))
					return
				}
			} else {
				offSince = time.Time{}
			}
			select {
			case <-rs.wake:
			case <-ctx.Done():
				return
			case <-time.After(time.Second):
			}
			continue
		}
		_ = c.SetWriteDeadline(time.Now().Add(listenWriteTimeout))
		if _, err := c.Write(buf[:n]); err != nil {
			m.linkDown(l, "forward", key, err)
			return
		}
		l.bytes.Add(uint64(n))
	}
}

var titleClient = &http.Client{Timeout: linkTimeout}

// forwardTitle sends a title to the destination the way Icecast encoders do.
func forwardTitle(u *url.URL, user, pass, title string) {
	q := url.Values{"mount": {u.Path}, "mode": {"updinfo"}, "song": {title}}
	req, err := http.NewRequest(http.MethodGet, u.Scheme+"://"+u.Host+"/admin/metadata?"+q.Encode(), nil)
	if err != nil {
		return
	}
	req.SetBasicAuth(user, pass)
	req.Header.Set("User-Agent", "Nodo Radio")
	if res, err := titleClient.Do(req); err == nil {
		_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, 4096))
		res.Body.Close()
	}
}

// onAir says whether something is on the air.
func (m *mount) onAir() bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.active != nil && !m.closed
}

// formatNow is the content type, bitrate and format of what is on the air.
func (m *mount) formatNow() (string, int, Format) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	ct := m.ctype
	if ct == "" {
		ct = "audio/mpeg"
	}
	return ct, m.kbps, m.format
}

// attach starts a reader at the live edge without counting it as a listener (a forward).
func (m *mount) attach(l *listener) {
	m.mu.Lock()
	defer m.mu.Unlock()
	l.pos = m.startLocked(0)
	if m.format == FormatOgg && len(m.hdr) > 0 && l.pos > m.hdrOff {
		l.pend = append([]byte(nil), m.hdr...)
	}
}
