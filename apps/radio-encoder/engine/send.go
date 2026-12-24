package engine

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
	"net/url"
	"strconv"
	"strings"
	"time"

	srt "github.com/datarhei/gosrt"
)

const (
	dialTimeout = 10 * time.Second
	// srtLatency is SRT's receive window unless the address says otherwise (?latency=<ms>).
	srtLatency = 200 * time.Millisecond
	tsPacket   = 188
)

// writeTimeout is how long the network may take no data before the connection counts as lost.
var writeTimeout = 10 * time.Second

// errRefused is a refusal that waiting will not fix by itself (wrong password, no such station).
type errRefused struct{ msg string }

func (e errRefused) Error() string { return e.msg }

// link is a connection to a server that takes the encoded audio.
type link interface {
	io.Writer
	Close() error
}

// connect opens an output's link: an Icecast source connection or an SRT caller.
func connect(ctx context.Context, t target, ctype string, o Output, st Station, version string) (link, error) {
	if t.kind == "srt" {
		return dialSRT(ctx, t)
	}
	c, err := dialIcecast(ctx, t, ctype, o, st, version, http.MethodPut)
	var r errRefused
	if errors.As(err, &r) && strings.HasPrefix(r.msg, "the server does not take PUT") {
		c, err = dialIcecast(ctx, t, ctype, o, st, version, "SOURCE") // Icecast before 2.4, SHOUTcast 2
	}
	return c, err
}

func dial(ctx context.Context, t target) (net.Conn, error) {
	c, err := dialTCP(ctx, "tcp", t.host)
	if err != nil {
		return nil, err
	}
	if tc, ok := c.(*net.TCPConn); ok {
		_ = tc.SetNoDelay(true)
	}
	if t.tls {
		host, _, _ := net.SplitHostPort(t.host)
		tc := tls.Client(c, &tls.Config{ServerName: host})
		_ = tc.SetDeadline(time.Now().Add(dialTimeout))
		if err := tc.HandshakeContext(ctx); err != nil {
			c.Close()
			return nil, err
		}
		return tc, nil
	}
	return c, nil
}

// icecastConn writes the audio with a deadline, so a server that stops reading is noticed.
type icecastConn struct{ net.Conn }

func (c icecastConn) Write(p []byte) (int, error) {
	_ = c.SetWriteDeadline(time.Now().Add(writeTimeout))
	return c.Conn.Write(p)
}

func dialIcecast(ctx context.Context, t target, ctype string, o Output, st Station, version, method string) (link, error) {
	c, err := dial(ctx, t)
	if err != nil {
		return nil, err
	}
	proto := "HTTP/1.1"
	if method == "SOURCE" {
		proto = "HTTP/1.0"
	}
	var h strings.Builder
	fmt.Fprintf(&h, "%s %s %s\r\nHost: %s\r\nAuthorization: Basic %s\r\nUser-Agent: Nodo Radio Encoder/%s\r\nContent-Type: %s\r\n",
		method, t.mount, proto, t.host, base64.StdEncoding.EncodeToString([]byte(t.user+":"+t.password)), version, ctype)
	ch := 2
	if o.Mono {
		ch = 1
	}
	fmt.Fprintf(&h, "ice-bitrate: %d\r\nice-audio-info: channels=%d;samplerate=48000;bitrate=%d\r\n", o.Kbps, ch, o.Kbps)
	pub := "0"
	if st.Public {
		pub = "1"
	}
	clean := strings.NewReplacer("\r", " ", "\n", " ")
	for _, kv := range [][2]string{{"ice-name", st.Name}, {"ice-genre", st.Genre}, {"ice-description", st.Description},
		{"ice-url", st.URL}, {"ice-public", pub}} {
		if kv[1] != "" {
			fmt.Fprintf(&h, "%s: %s\r\n", kv[0], clean.Replace(kv[1]))
		}
	}
	h.WriteString("\r\n")
	_ = c.SetDeadline(time.Now().Add(dialTimeout))
	if _, err := io.WriteString(c, h.String()); err != nil {
		c.Close()
		return nil, err
	}
	br := bufio.NewReader(c)
	res, err := http.ReadResponse(br, nil)
	if err != nil {
		c.Close()
		return nil, fmt.Errorf("the server did not answer as Icecast: %w", err)
	}
	if res.StatusCode == http.StatusContinue {
		res, err = http.ReadResponse(br, nil)
		if err != nil {
			c.Close()
			return nil, err
		}
	}
	if res.StatusCode != http.StatusOK {
		c.Close()
		return nil, refusal(res)
	}
	_ = c.SetDeadline(time.Time{})
	return icecastConn{c}, nil
}

func refusal(res *http.Response) error {
	switch res.StatusCode {
	case http.StatusUnauthorized:
		return errRefused{"the server refused the password"}
	case http.StatusNotFound:
		return errRefused{"the server has no such station (mount point)"}
	case http.StatusForbidden:
		return fmt.Errorf("the mount point is in use or not allowed (%s)", res.Status)
	case http.StatusBadRequest, http.StatusMethodNotAllowed, http.StatusNotImplemented:
		return errRefused{"the server does not take PUT (" + res.Status + ")"}
	case http.StatusTooManyRequests:
		return errors.New("the server is making this booth wait after wrong passwords")
	}
	return fmt.Errorf("the server answered %s", res.Status)
}

// sendTitle changes the title on an Icecast-like server (/admin/metadata, with the source's password).
func sendTitle(ctx context.Context, t target, title string) error {
	scheme := "http"
	if t.tls {
		scheme = "https"
	}
	q := url.Values{"mount": {t.mount}, "mode": {"updinfo"}, "song": {title}, "charset": {"UTF-8"}}
	ctx, cancel := context.WithTimeout(ctx, dialTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, scheme+"://"+t.host+"/admin/metadata?"+q.Encode(), nil)
	if err != nil {
		return err
	}
	req.SetBasicAuth(t.user, t.password)
	req.Header.Set("User-Agent", "Nodo Radio Encoder")
	res, err := httpClient.Do(req)
	if err != nil {
		return err
	}
	res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("the server did not take the title (%s)", res.Status)
	}
	return nil
}

// titleMetaPort is the web port titles go to for an SRT output, unless its address says another (?meta=<port>,
// ?meta=0 for none): Nodo Radio's radio port, where /admin/metadata takes the input's password.
const titleMetaPort = "8000"

// titleTarget is where an output's titles go: an Icecast output's own server, or for SRT (which has no place for
// them) the same server's web port with the station and password of the stream id.
func titleTarget(t target) (target, bool) {
	if t.kind == "icecast" {
		return t, true
	}
	port := t.query.Get("meta")
	if port == "" {
		port = titleMetaPort
	}
	if port == "0" {
		return target{}, false
	}
	station, pass, _ := strings.Cut(strings.TrimPrefix(t.streamID, "publish:"), ":")
	if pass == "" {
		pass = t.query.Get("passphrase") // an encrypted stream names only the station: the passphrase is the password
	}
	host, _, _ := net.SplitHostPort(t.host)
	if station == "" || pass == "" || host == "" {
		return target{}, false
	}
	return target{kind: "icecast", host: net.JoinHostPort(host, port), mount: "/" + station, user: "source", password: pass}, true
}

// sendTitleSoon sends the title of an output that just connected: the server may not have taken the source yet,
// so it tries a few times.
func sendTitleSoon(ctx context.Context, t target, title string) {
	for i := 0; i < 4; i++ {
		if sendTitle(ctx, t, title) == nil {
			return
		}
		sleep(ctx, time.Second)
	}
}

// srtLink sends MPEG-TS over SRT in whole transport packets, 7 to a datagram.
type srtLink struct {
	c     srt.Conn
	rest  []byte
	relay *udpRelay // the way through the tunnel, when the server is behind it
}

// dialSRT calls an SRT server; one behind the booth's tunnel is called through a relay into it.
func dialSRT(ctx context.Context, t target) (link, error) {
	cfg := srt.DefaultConfig()
	cfg.StreamId = t.streamID
	cfg.Latency = srtLatency
	if ms, err := strconv.Atoi(t.query.Get("latency")); err == nil && ms > 0 {
		cfg.Latency = time.Duration(ms) * time.Millisecond
	}
	cfg.PeerLatency = cfg.Latency
	cfg.ReceiverLatency = cfg.Latency
	cfg.PayloadSize = 7 * tsPacket
	if p := t.query.Get("passphrase"); p != "" {
		cfg.Passphrase = p
	}
	cfg.ConnectionTimeout = dialTimeout
	addr := t.host
	var relay *udpRelay
	if tun, ap, ok := throughTunnel(ctx, t.host); ok {
		uc, err := tun.DialUDP(ap)
		if err != nil {
			return nil, err
		}
		if relay, err = newUDPRelay(uc); err != nil {
			return nil, err
		}
		addr = relay.addr()
	}
	c, err := srt.Dial("srt", addr, cfg)
	if err != nil {
		if relay != nil {
			relay.Close()
		}
		if strings.Contains(err.Error(), "rejected") {
			return nil, srtRefusal(err.Error())
		}
		return nil, err
	}
	return &srtLink{c: c, relay: relay}, nil
}

// srtRefusal says why an SRT server refused the connection, from the reason in gosrt's error
// ("connection rejected: REJECT (<code in base 32>)").
func srtRefusal(msg string) error {
	code := uint64(0)
	if _, after, ok := strings.Cut(msg, "REJECT ("); ok {
		code, _ = strconv.ParseUint(strings.TrimSuffix(after, ")"), 32, 32)
	}
	switch srt.RejectionReason(code) {
	case srt.REJ_BADSECRET, srt.REJ_UNSECURE:
		return errRefused{"the SRT server refused the password"}
	case srt.REJ_RESOURCE:
		return errRefused{"that input of the station already has a source on the air"}
	case srt.REJ_PEER:
		return errRefused{"the SRT server refused the stream id: no such station?"}
	}
	return errRefused{"the SRT server refused the stream id or the password"}
}

func (l *srtLink) Write(p []byte) (int, error) {
	l.rest = append(l.rest, p...)
	for len(l.rest) >= tsPacket {
		n := min(len(l.rest)/tsPacket, 7) * tsPacket
		if _, err := l.c.Write(l.rest[:n]); err != nil {
			return 0, err
		}
		l.rest = l.rest[n:]
	}
	l.rest = append(l.rest[:0], l.rest...)
	return len(p), nil
}

func (l *srtLink) Close() error {
	err := l.c.Close()
	if l.relay != nil {
		l.relay.Close()
	}
	return err
}
