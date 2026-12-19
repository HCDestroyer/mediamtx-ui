package iptv

import (
	"bufio"
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"
)

// The web app's relay to another Xtream server. A browser reads another server's answers only when that server
// allows it (CORS), and many Xtream panels do not; Nodo TV then asks through this Nodo. Only the servers the operator
// listed (Config.XtreamRelay) are reachable, the playlists' links are signed by this Nodo so nothing else can be
// asked through it, and local addresses (this machine, link-local) are refused: it is never an open proxy.

const (
	relayAPIMax      = 32 << 20 // get_live_streams of a large panel
	relayPlaylistMax = 1 << 20
)

var (
	relayKeyOnce sync.Once
	relayKey     []byte
	relayURIAttr = regexp.MustCompile(`URI="([^"]*)"`)
	errRelayHost = errors.New("relay: local address refused")
	// relayLoopbackOK lets the tests reach their own local servers.
	relayLoopbackOK = false
)

func relaySign(u string) string {
	relayKeyOnce.Do(func() {
		relayKey = make([]byte, 32)
		_, _ = rand.Read(relayKey)
	})
	mac := hmac.New(sha256.New, relayKey)
	mac.Write([]byte(u))
	return hex.EncodeToString(mac.Sum(nil))[:32]
}

// relayClient refuses to connect to this machine or link-local addresses, whatever name or redirect led there.
var relayClient = &http.Client{
	Timeout: 30 * time.Second,
	Transport: &http.Transport{
		Proxy: nil,
		DialContext: (&net.Dialer{Timeout: 6 * time.Second, Control: func(_, address string, _ syscall.RawConn) error {
			host, _, err := net.SplitHostPort(address)
			if err != nil {
				return err
			}
			ip := net.ParseIP(host)
			if ip == nil || (ip.IsLoopback() && !relayLoopbackOK) || ip.IsUnspecified() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsMulticast() {
				return errRelayHost
			}
			return nil
		}}).DialContext,
		ResponseHeaderTimeout: 15 * time.Second,
		MaxIdleConnsPerHost:   8,
	},
	CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) >= 5 {
			return errors.New("relay: too many redirects")
		}
		if req.URL.Scheme != "http" && req.URL.Scheme != "https" {
			return errors.New("relay: not http")
		}
		return nil
	},
}

func (m *Module) relayRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /tv/xc/api", m.relayAPI)
	mux.HandleFunc("GET /tv/xc/live", m.relayLive)
	mux.HandleFunc("GET /tv/xc/seg", m.relaySegment)
}

// relayOrigin is the server asked for, when the operator allows it; otherwise the request is answered here.
func (m *Module) relayOrigin(w http.ResponseWriter, r *http.Request) (string, bool) {
	o := strings.TrimRight(strings.TrimSpace(r.URL.Query().Get("o")), "/")
	if o != "" && slices.Contains(m.config().XtreamRelay, o) {
		return o, true
	}
	tvProblem(w, http.StatusForbidden, "xtream_no_permitido", "this Xtream server is not in the relay list",
		"Ese servidor no deja entrar desde el navegador, y este Nodo no lo tiene autorizado. Pida al operador que lo autorice.")
	return "", false
}

func relayFailed(w http.ResponseWriter, err error) {
	tvProblem(w, http.StatusBadGateway, "xtream_sin_respuesta", err.Error(), "No se pudo llegar a ese servidor. Revise la dirección y el puerto.")
}

// relayAPI asks the server's player_api.php with the viewer's fields, and only those an Xtream player sends.
func (m *Module) relayAPI(w http.ResponseWriter, r *http.Request) {
	origin, ok := m.relayOrigin(w, r)
	if !ok {
		return
	}
	in, q := r.URL.Query(), url.Values{}
	for _, k := range []string{"username", "password", "action", "stream_id", "limit", "category_id"} {
		if v := in.Get(k); v != "" {
			q.Set(k, v)
		}
	}
	req, _ := http.NewRequestWithContext(r.Context(), http.MethodGet, origin+"/player_api.php?"+q.Encode(), nil)
	req.Header.Set("Accept", "application/json")
	resp, err := relayClient.Do(req)
	if err != nil {
		relayFailed(w, err)
		return
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, relayAPIMax))
	if err != nil {
		relayFailed(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(resp.StatusCode)
	_, _ = w.Write(body)
}

// relayLive opens a channel's HLS playlist on the server; its links come back signed, through relaySegment.
func (m *Module) relayLive(w http.ResponseWriter, r *http.Request) {
	origin, ok := m.relayOrigin(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	id := q.Get("id")
	if id == "" || strings.Trim(id, "0123456789") != "" {
		http.Error(w, "bad stream id", http.StatusBadRequest)
		return
	}
	target := fmt.Sprintf("%s/live/%s/%s/%s.m3u8", origin, url.PathEscape(q.Get("username")), url.PathEscape(q.Get("password")), id)
	m.relayFetch(w, r, target, true)
}

// relaySegment fetches a link a relayed playlist named: a segment, a key or another playlist.
func (m *Module) relaySegment(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	u := q.Get("u")
	if u == "" || !hmac.Equal([]byte(relaySign(u)), []byte(q.Get("s"))) {
		http.Error(w, "bad link", http.StatusForbidden)
		return
	}
	m.relayFetch(w, r, u, false)
}

func (m *Module) relayFetch(w http.ResponseWriter, r *http.Request, target string, playlist bool) {
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		http.Error(w, "bad link", http.StatusBadRequest)
		return
	}
	resp, err := relayClient.Do(req)
	if err != nil {
		relayFailed(w, err)
		return
	}
	defer resp.Body.Close()
	ct := resp.Header.Get("Content-Type")
	isList := playlist || strings.Contains(strings.ToLower(ct), "mpegurl") || strings.HasSuffix(strings.ToLower(resp.Request.URL.Path), ".m3u8")
	w.Header().Set("Cache-Control", "no-store")
	if resp.StatusCode != http.StatusOK {
		w.WriteHeader(resp.StatusCode)
		return
	}
	if !isList {
		if ct != "" {
			w.Header().Set("Content-Type", ct)
		}
		if n := resp.Header.Get("Content-Length"); n != "" {
			w.Header().Set("Content-Length", n)
		}
		_, _ = io.Copy(w, resp.Body)
		return
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, relayPlaylistMax))
	if err != nil {
		relayFailed(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
	_, _ = w.Write(rewritePlaylist(body, resp.Request.URL))
}

// rewritePlaylist points every link of an HLS playlist (lines and URI="" attributes) at relaySegment, resolved
// against where the playlist came from, after its redirects.
func rewritePlaylist(body []byte, base *url.URL) []byte {
	link := func(ref string) string {
		u, err := base.Parse(strings.TrimSpace(ref))
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
			return ref
		}
		abs := u.String()
		return "/tv/xc/seg?u=" + url.QueryEscape(abs) + "&s=" + relaySign(abs)
	}
	var out bytes.Buffer
	sc := bufio.NewScanner(bytes.NewReader(body))
	sc.Buffer(make([]byte, 64<<10), relayPlaylistMax)
	for sc.Scan() {
		line := strings.TrimRight(sc.Text(), "\r")
		switch {
		case line == "":
		case strings.HasPrefix(line, "#"):
			line = relayURIAttr.ReplaceAllStringFunc(line, func(a string) string {
				return `URI="` + link(relayURIAttr.FindStringSubmatch(a)[1]) + `"`
			})
		default:
			line = link(line)
		}
		out.WriteString(line)
		out.WriteByte('\n')
	}
	return out.Bytes()
}
