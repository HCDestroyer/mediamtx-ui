package iptv

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

// The TVs hear a radio through this Nodo: GET /nodo/v1/radio/{ticket}/{id} opens the station's stream here and passes
// the audio on as it comes. The ticket is the lineup's (tickets.go), so a leaked address dies within two days and a
// device taken away stops at once. The station's own address never leaves the server.
//
// What a station's address may be:
//   - an Icecast or HTTP stream (MP3, AAC, Ogg): passed on as it is;
//   - an old SHOUTcast server, which answers "ICY 200 OK" instead of HTTP: read as HTTP/1.0;
//   - a .pls or .m3u playlist (what most radio websites give): the first stream it names is opened, and remembered;
//   - an HLS playlist (.m3u8 with segments): followed live and sent as one stream (radio_hls.go).
// The song's title, when the station sends one, is taken out of the stream and kept (radio_icy.go).

// radioState remembers the stream a playlist led to, so each listener does not fetch the playlist again.
type radioState struct {
	mu      sync.Mutex
	where   map[int64]string
	playing map[int64]*radioPlaying // stations someone listens to, and their title (radio_icy.go)
}

func (s *radioState) get(id int64) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.where[id]
}

func (s *radioState) set(id int64, u string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.where == nil {
		s.where = map[int64]string{}
	}
	s.where[id] = u
}

func (s *radioState) forgetAll() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.where = nil
}

func (s *radioState) forget(id int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.where, id)
}

// icyConn reads an old SHOUTcast server's "ICY 200 OK" status line as "HTTP/1.0 200 OK", which Go's HTTP client
// understands. Anything else (HTTP, or TLS under https) goes through untouched.
type icyConn struct {
	net.Conn
	started bool
	pending []byte
}

func (c *icyConn) Read(p []byte) (int, error) {
	if !c.started {
		c.started = true
		head := make([]byte, 4)
		n, err := io.ReadFull(c.Conn, head)
		if n == 4 && string(head) == "ICY " {
			c.pending = []byte("HTTP/1.0 ")
		} else {
			c.pending = head[:n]
		}
		if n == 0 {
			return 0, err
		}
	}
	if len(c.pending) > 0 {
		n := copy(p, c.pending)
		c.pending = c.pending[n:]
		return n, nil
	}
	return c.Conn.Read(p)
}

// radioStall is how long a listener may go without taking any audio.
const radioStall = 30 * time.Second

// radioClient opens stations. No overall timeout: a radio plays for hours. The operator chose the address, so a
// station on the operator's own network (its Nodo Radio) or this machine is allowed; where a station's playlist or
// redirect sends Nodo is not the operator's choice, so from outside it never leads to this machine (radioDial).
var radioClient = &http.Client{
	Transport: &http.Transport{
		Proxy: http.ProxyFromEnvironment,
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			c, err := (&net.Dialer{Timeout: 8 * time.Second, KeepAlive: 30 * time.Second, ControlContext: radioDial}).DialContext(ctx, network, addr)
			if err != nil {
				return nil, err
			}
			return &icyConn{Conn: c}, nil
		},
		TLSHandshakeTimeout:   8 * time.Second,
		ResponseHeaderTimeout: 12 * time.Second,
		DisableCompression:    true, // an audio stream is not compressed, and gzip would hold it back
		MaxIdleConnsPerHost:   2,
	},
	CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) >= 5 {
			return errors.New("too many redirects")
		}
		return nil
	},
}

type stationHost struct{}

func hostOf(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return u.Hostname()
}

// radioDial refuses link-local addresses (where clouds keep their machine's secrets) and, unless the station the
// operator wrote is on this machine, this machine's.
func radioDial(ctx context.Context, _, address string, _ syscall.RawConn) error {
	host, _, _ := net.SplitHostPort(address)
	ip, err := netip.ParseAddr(host)
	if err != nil {
		return err
	}
	ip = ip.Unmap().WithZone("")
	if ip.IsLinkLocalUnicast() || ip.IsMulticast() {
		return errRelayHost
	}
	if ip.IsLoopback() || ip.IsUnspecified() {
		if from, set := ctx.Value(stationHost{}).(string); set {
			a, err := netip.ParseAddr(from)
			if from != "localhost" && (err != nil || !a.Unmap().IsLoopback()) {
				return errRelayHost
			}
		}
	}
	return nil
}

var errRadioPlaylist = errors.New("playlist without a stream")

// isPlaylist says whether an answer is a .pls/.m3u playlist rather than audio.
func isPlaylist(u *url.URL, ctype string) bool {
	ctype = strings.ToLower(ctype)
	p := strings.ToLower(u.Path)
	return strings.Contains(ctype, "scpls") || strings.Contains(ctype, "mpegurl") ||
		strings.HasSuffix(p, ".pls") || strings.HasSuffix(p, ".m3u") || strings.HasSuffix(p, ".m3u8")
}

// playlistStream reads a playlist and gives the first stream it names, resolved against the playlist's address.
func playlistStream(base *url.URL, body io.Reader) (string, error) {
	sc := bufio.NewScanner(io.LimitReader(body, 64<<10))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		// .pls lines are Key=value: File1=http://… names a stream; NumberOfEntries, Title1, Length1… do not.
		if i := strings.IndexByte(line, '='); i > 0 && strings.Trim(strings.ToLower(line[:i]), "abcdefghijklmnopqrstuvwxyz0123456789") == "" {
			if !strings.HasPrefix(strings.ToLower(line), "file") {
				continue
			}
			line = strings.TrimSpace(line[i+1:])
		}
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "[") {
			continue
		}
		ref, err := url.Parse(line)
		if err != nil {
			continue
		}
		u := base.ResolveReference(ref)
		if u.Scheme == "http" || u.Scheme == "https" {
			return u.String(), nil
		}
	}
	return "", errRadioPlaylist
}

// openStream opens a station's audio: its address, or the stream its playlist names (two levels at most). It returns
// the answer and the address that gave audio; an HLS playlist comes back as an *hlsPlaylist error.
func openStream(ctx context.Context, raw string) (*http.Response, string, error) {
	ctx = context.WithValue(ctx, stationHost{}, hostOf(raw))
	for range 3 {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, raw, nil)
		if err != nil {
			return nil, "", err
		}
		req.Header.Set("User-Agent", "NodoTV/1 (radio)")
		req.Header.Set("Accept", "*/*")
		req.Header.Set("Icy-MetaData", "1") // the titles come between the audio; the relay takes them out
		resp, err := radioClient.Do(req)
		if err != nil {
			return nil, "", err
		}
		if resp.StatusCode != http.StatusOK {
			resp.Body.Close()
			return nil, "", errors.New("the station answered " + strconv.Itoa(resp.StatusCode))
		}
		if !isPlaylist(resp.Request.URL, resp.Header.Get("Content-Type")) {
			return resp, raw, nil
		}
		body, err := io.ReadAll(io.LimitReader(resp.Body, 256<<10))
		resp.Body.Close()
		if err != nil {
			return nil, "", err
		}
		if bytes.Contains(body, []byte("#EXT-X-")) {
			return nil, raw, &hlsPlaylist{url: resp.Request.URL, body: body}
		}
		next, err := playlistStream(resp.Request.URL, bytes.NewReader(body))
		if err != nil {
			return nil, "", err
		}
		raw = next
	}
	return nil, "", errRadioPlaylist
}

// radioStream is a station opened as one audio stream.
type radioStream struct {
	io.Reader
	close   func()
	ctype   string
	where   string // the address that gave audio (or the HLS playlist)
	name    string // what the station calls itself
	bitrate int
	titles  bool // it sends the song's title
	hls     bool
}

// openRadio opens a station: an Icecast or HTTP stream as it comes, without its title blocks (each title goes to
// title), or an HLS playlist followed live.
func openRadio(ctx context.Context, raw string, title func(string)) (*radioStream, error) {
	resp, where, err := openStream(ctx, raw)
	var found *hlsPlaylist
	if errors.As(err, &found) {
		h, err := openHLS(ctx, found)
		if err != nil {
			return nil, err
		}
		return &radioStream{Reader: h, close: func() {}, ctype: h.ctype, where: where, hls: true}, nil
	}
	if err != nil {
		return nil, err
	}
	st := &radioStream{Reader: resp.Body, close: func() { resp.Body.Close() }, where: where, name: resp.Header.Get("Icy-Name")}
	if br, err := strconv.Atoi(strings.TrimSpace(strings.Split(resp.Header.Get("Icy-Br"), ",")[0])); err == nil {
		st.bitrate = br
	}
	if n := icyMetaint(resp.Header); n > 0 {
		st.titles = true
		st.Reader = newICYReader(resp.Body, n, func(t string, ok bool) {
			if ok && title != nil {
				title(t)
			}
		})
	}
	st.ctype = resp.Header.Get("Content-Type")
	if l := strings.ToLower(st.ctype); !strings.HasPrefix(l, "audio/") && !strings.HasPrefix(l, "application/ogg") {
		st.ctype = "audio/mpeg" // SHOUTcast servers often say nothing or text/html
	}
	return st, nil
}

// deviceRadioStream passes a station's audio to a TV.
func (m *Module) deviceRadioStream(w http.ResponseWriter, r *http.Request) {
	sub, who, ok := m.deviceSubscriber(w, r)
	if !ok {
		return
	}
	if !m.store.CanWatch(sub) {
		problem(w, http.StatusForbidden, "cuenta_sin_acceso", "the account cannot listen now")
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	st, err := m.store.Radio(id)
	if err != nil || !st.For(sub) {
		http.NotFound(w, r)
		return
	}
	device, _ := strconv.ParseInt(strings.TrimPrefix(who, devicePrefix), 10, 64)
	ctx, end := m.listeners.add(r.Context(), device, listenRadio, maxRadios)
	defer end()
	done := m.radio.listen(id)
	defer done()
	title := func(t string) { m.radio.heard(id, t) }
	src := st.URL
	if known := m.radio.get(id); known != "" {
		src = known
	}
	in, err := openRadio(ctx, src, title)
	if err != nil && src != st.URL {
		// The stream a playlist led to moved: start again from the station's own address.
		m.radio.forget(id)
		in, err = openRadio(ctx, st.URL, title)
	}
	if err != nil {
		m.log.Info("radio station does not answer", "station", st.Name, "error", err)
		problem(w, http.StatusBadGateway, "radio_sin_senal", "the station does not answer")
		return
	}
	defer in.close()
	if in.where != st.URL {
		m.radio.set(id, in.where)
	}
	h := w.Header()
	h.Set("Content-Type", in.ctype)
	h.Set("Cache-Control", "no-store")
	h.Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusOK)
	if r.Method == http.MethodHead {
		return
	}
	flusher, _ := w.(http.Flusher)
	rc := http.NewResponseController(w)
	buf := make([]byte, 16<<10)
	for {
		n, err := in.Read(buf)
		if n > 0 {
			// A TV that stops reading does not hold the station open for ever.
			_ = rc.SetWriteDeadline(time.Now().Add(radioStall))
			if _, werr := w.Write(buf[:n]); werr != nil {
				return // the TV went away
			}
			if flusher != nil {
				flusher.Flush()
			}
		}
		if err != nil {
			return
		}
	}
}

// RadioProbe is what the panel's «Probar» says about a station.
type RadioProbe struct {
	OK      bool   `json:"ok"`
	Format  string `json:"format,omitempty"`  // the audio's type: audio/mpeg, audio/aac…
	Bitrate int    `json:"bitrate,omitempty"` // kbit/s, when the station says
	Name    string `json:"name,omitempty"`    // the name the station gives itself
	HLS     bool   `json:"hls,omitempty"`     // it is an HLS playlist, followed live
	Titles  bool   `json:"titles,omitempty"`  // it sends the song's title
	// Code says why it failed: hls_cifrado, hls_fmp4, playlist, http, sin_audio, sin_respuesta.
	Code   string `json:"code,omitempty"`
	Detail string `json:"detail,omitempty"`
}

// probeStream opens a station for a moment and reads its first audio.
func (m *Module) probeStream(ctx context.Context, raw string) RadioProbe {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	in, err := openRadio(ctx, raw, nil)
	switch {
	case errors.Is(err, errRadioHLSKey):
		return RadioProbe{HLS: true, Code: "hls_cifrado"}
	case errors.Is(err, errRadioHLSFMP4):
		return RadioProbe{HLS: true, Code: "hls_fmp4"}
	case errors.Is(err, errRadioPlaylist):
		return RadioProbe{Code: "playlist"}
	case err != nil && strings.HasPrefix(err.Error(), "the station answered"):
		return RadioProbe{Code: "http", Detail: strings.TrimPrefix(err.Error(), "the station answered ")}
	case err != nil && strings.HasPrefix(err.Error(), "the segments carry"):
		return RadioProbe{HLS: true, Code: "sin_audio"}
	case err != nil:
		return RadioProbe{Code: "sin_respuesta", Detail: err.Error()}
	}
	defer in.close()
	out := RadioProbe{Format: in.ctype, Name: in.name, Bitrate: in.bitrate, HLS: in.hls, Titles: in.titles}
	n, _ := io.ReadFull(in, make([]byte, 4096))
	if n < 4096 {
		out.Code = "sin_audio"
		return out
	}
	out.OK = true
	return out
}
