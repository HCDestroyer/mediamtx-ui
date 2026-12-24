package playout

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"os/exec"
	"path"
	"strconv"
	"strings"
	"time"
)

// Another station's stream on the air for some minutes: a network's news, a mass, a match. The booth opens it itself
// (its FFmpeg has no network) and gives FFmpeg the sound. A cut shorter than what a deck waits is not heard as one;
// after a longer one, or when it cannot be opened, the queue goes on: the station never stays with a dead stream.

const (
	// relayPath begins the path of a stream, where a file's would be: nodo:radio:MINUTES:URL.
	relayPath = "nodo:radio:"
	// relayAhead is how many seconds before its turn a stream is opened: connecting takes longer than a file.
	relayAhead   = 12.0
	relayAgain   = time.Second // between two tries when it cuts
	relayTimeout = 10 * time.Second
	// maxRelay is the most minutes of a stream.
	maxRelay   = 24 * 60
	relayAgent = "NodoRadio"
)

// RelayPath is the path of a stream for some minutes; 0 is with no end (relaystay.go).
func RelayPath(address string, minutes int) (string, error) {
	address = strings.TrimSpace(address)
	u, err := url.Parse(address)
	if err != nil || u.Scheme != "http" && u.Scheme != "https" || u.Hostname() == "" || len(address) > 1000 {
		return "", errors.New("the station's address begins with http:// or https://")
	}
	if minutes < 0 || minutes > maxRelay {
		return "", errors.New("the minutes go from 1 to 1440, or 0 for no end")
	}
	return relayPath + strconv.Itoa(minutes) + ":" + address, nil
}

// relayURL is the address and the minutes in a stream's path.
func relayURL(p string) (address string, minutes int, ok bool) {
	rest, ok := strings.CutPrefix(p, relayPath)
	if !ok {
		return "", 0, false
	}
	mins, address, _ := strings.Cut(rest, ":")
	minutes, _ = strconv.Atoi(mins)
	if again, err := RelayPath(address, minutes); err != nil || again != p {
		return "", 0, false
	}
	return address, minutes, true
}

// relayTrack is a stream as a track, by its path.
func relayTrack(p string) (Track, bool) {
	address, minutes, ok := relayURL(p)
	if !ok {
		return Track{}, false
	}
	u, _ := url.Parse(address)
	if minutes == 0 {
		return Track{Path: p, Title: u.Host}, true
	}
	secs := float64(minutes * 60)
	return Track{Path: p, Title: u.Host, Duration: secs, Analysis: Analysis{Analyzed: true, CueOut: secs, Mix: secs}}, true
}

// isOwn says whether a path is one of the booth's own kinds (the time, a stream) and not a file's.
func isOwn(p string) bool { return p == TimePath || strings.HasPrefix(p, relayPath) }

// Relay puts another station on the air for some minutes, or with no end (0): now, or when the song on the air ends.
func (p *Player) Relay(address string, minutes int, now bool) error {
	at, err := RelayPath(address, minutes)
	if err != nil {
		return err
	}
	p.StopAfter(false) // it is asked for: the station does not stop before it
	t, _ := p.relayTrack(at)
	p.insertEvent([]Item{{Track: t, Quiet: true}}, "", now, time.Now())
	return nil
}

// relayCommand decodes a stream, which it gets from the booth.
func relayCommand(ctx context.Context, ffmpeg string, r io.Reader) *exec.Cmd {
	cmd := exec.CommandContext(ctx, ffmpeg, decodeArgs("pipe:0", 0)...)
	cmd.Stdin = r
	cmd.WaitDelay = 2 * time.Second
	return cmd
}

// relayReader reads a stream, and opens it again when it cuts. One that never gave anything ends at once, and so does a
// recording at its end.
type relayReader struct {
	ctx     context.Context
	address string
	body    io.ReadCloser
	gave    bool
	err     error // why it could not be opened
	// heard gets what the station says of itself: its name when it answers, and each song.
	heard relayHeard
}

func (r *relayReader) Read(b []byte) (int, error) {
	for {
		if r.body == nil {
			body, err := openRelay(r.ctx, r.address, 0, r.heard)
			if err != nil {
				if !r.gave {
					r.err = err
					return 0, err
				}
				select {
				case <-r.ctx.Done():
					return 0, r.ctx.Err()
				case <-time.After(relayAgain):
				}
				continue
			}
			r.body = body
		}
		n, err := r.body.Read(b)
		if n > 0 {
			r.gave = true
			return n, nil
		}
		if err == nil {
			continue
		}
		whole := isFinite(r.body)
		if whole && r.heard != nil {
			r.heard.whole.Store(true)
		}
		r.body.Close()
		r.body = nil
		if r.ctx.Err() != nil || !r.gave || whole {
			return 0, err
		}
		select {
		case <-r.ctx.Done():
			return 0, r.ctx.Err()
		case <-time.After(relayAgain):
		}
	}
}

func (r *relayReader) Close() {
	if r.body != nil {
		r.body.Close()
	}
}

var relayClient = &http.Client{Transport: &http.Transport{
	DialContext:           dialIcy,
	TLSHandshakeTimeout:   relayTimeout,
	ResponseHeaderTimeout: relayTimeout,
	DisableKeepAlives:     true,
	Proxy:                 http.ProxyFromEnvironment,
}}

// openRelay opens a stream. A small list (.m3u, .pls) is read for the address inside.
func openRelay(ctx context.Context, address string, depth int, heard relayHeard) (io.ReadCloser, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", relayAgent)
	req.Header.Set("Icy-MetaData", "1") // the songs' names, between the sound
	res, err := relayClient.Do(req)
	if err != nil {
		return nil, plainErr(err)
	}
	if res.StatusCode != http.StatusOK {
		res.Body.Close()
		return nil, errors.New("the station answered " + res.Status)
	}
	kind := strings.ToLower(res.Header.Get("Content-Type"))
	switch {
	case strings.Contains(kind, "text/html"):
		res.Body.Close()
		return nil, errors.New("that address is a web page, not a station's sound")
	case strings.Contains(kind, "mpegurl"), strings.Contains(kind, "scpls"), isListName(res.Request.URL.Path):
		defer res.Body.Close()
		raw, _ := io.ReadAll(io.LimitReader(res.Body, hlsMaxList))
		if bytes.Contains(raw, []byte("#EXT-X-")) {
			return openHLS(ctx, res.Request.URL.String(), raw, heard)
		}
		inside := listAddress(raw)
		if inside == "" || depth > 1 {
			return nil, errors.New("that list has no station's address")
		}
		return openRelay(ctx, inside, depth+1, heard)
	}
	heard.tellStation(res.Header.Get("Icy-Name"))
	body := res.Body
	if every, _ := strconv.Atoi(res.Header.Get("Icy-Metaint")); every > 0 {
		body = &icyBody{ReadCloser: res.Body, every: every, left: every, song: heard.tellSong}
	}
	if res.ContentLength > 0 {
		return finiteBody{body}, nil
	}
	return body, nil
}

// finiteBody is a file, and not a broadcast: it says how long it is.
type finiteBody struct{ io.ReadCloser }

func isFinite(body io.ReadCloser) bool {
	if h, ok := body.(*hlsReader); ok {
		return h.finite()
	}
	_, ok := body.(finiteBody)
	return ok
}

// isListName says whether an address is a list's by its name: many servers send them as plain text.
func isListName(p string) bool {
	switch strings.ToLower(path.Ext(p)) {
	case ".m3u8", ".m3u", ".pls":
		return true
	}
	return false
}

// plainErr is a request's error without the address, which may carry a password.
func plainErr(err error) error {
	var u *url.Error
	if errors.As(err, &u) {
		return u.Err
	}
	return err
}

// listAddress is the first address in an M3U or PLS list, or "".
func listAddress(raw []byte) string {
	sc := bufio.NewScanner(bytes.NewReader(raw))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if k, v, ok := strings.Cut(line, "="); ok && strings.HasPrefix(strings.ToLower(k), "file") {
			line = strings.TrimSpace(v)
		}
		if strings.HasPrefix(line, "http://") || strings.HasPrefix(line, "https://") {
			return line
		}
	}
	return ""
}

// dialIcy connects to a server that may be an old SHOUTcast, whose answer begins with «ICY» instead of HTTP's version.
func dialIcy(ctx context.Context, network, addr string) (net.Conn, error) {
	c, err := (&net.Dialer{Timeout: relayTimeout}).DialContext(ctx, network, addr)
	if err != nil {
		return nil, err
	}
	return &icyConn{Conn: c}, nil
}

type icyConn struct {
	net.Conn
	seen bool
	head io.Reader
}

func (c *icyConn) Read(b []byte) (int, error) {
	if !c.seen {
		c.seen = true
		first := make([]byte, 4)
		n, err := io.ReadFull(c.Conn, first)
		first = first[:n]
		if string(first) == "ICY " {
			first = []byte("HTTP/1.0 ")
		} else if n == 0 {
			return 0, err
		}
		c.head = bytes.NewReader(first)
	}
	if c.head != nil {
		if n, _ := c.head.Read(b); n > 0 {
			return n, nil
		}
		c.head = nil
	}
	return c.Conn.Read(b)
}
