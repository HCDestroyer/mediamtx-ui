package iptv

import (
	"bufio"
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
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

// relaySeal turns a link a relayed playlist named into an opaque, authenticated token (AES-GCM with a key of this
// process): the TV sees neither the server's address nor the link, and cannot make up another.
func relaySeal(id, u string) string {
	aead := relayAEAD()
	nonce := make([]byte, aead.NonceSize())
	_, _ = rand.Read(nonce)
	return base64.RawURLEncoding.EncodeToString(aead.Seal(nonce, nonce, []byte(id+"\n"+u), nil))
}

// relayOpen is the server id and link of a token relaySeal made.
func relayOpen(token string) (id, u string, ok bool) {
	raw, err := base64.RawURLEncoding.DecodeString(token)
	aead := relayAEAD()
	if err != nil || len(raw) < aead.NonceSize() {
		return "", "", false
	}
	plain, err := aead.Open(nil, raw[:aead.NonceSize()], raw[aead.NonceSize():], nil)
	if err != nil {
		return "", "", false
	}
	id, u, ok = strings.Cut(string(plain), "\n")
	return id, u, ok
}

func relayAEAD() cipher.AEAD {
	relayKeyOnce.Do(func() {
		relayKey = make([]byte, 32)
		_, _ = rand.Read(relayKey)
	})
	block, _ := aes.NewCipher(relayKey)
	aead, _ := cipher.NewGCM(block)
	return aead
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

// relayOrigin is the address of the server asked for by its catalog id (?s=), when it is chosen and authorized;
// otherwise the request is answered here.
func (m *Module) relayOrigin(w http.ResponseWriter, r *http.Request) (id, origin string, ok bool) {
	id = r.URL.Query().Get("s")
	if origin, ok = m.relayOriginOf(id); ok {
		return id, origin, true
	}
	tvProblem(w, http.StatusForbidden, "xtream_no_permitido", "this Xtream server is not in the relay list",
		"Ese servidor no deja entrar desde el navegador, y este Nodo no lo tiene autorizado. Pida al operador que lo autorice.")
	return "", "", false
}

func relayFailed(w http.ResponseWriter, err error) {
	tvProblem(w, http.StatusBadGateway, "xtream_sin_respuesta", err.Error(), "No se pudo llegar a ese servidor. Revise la dirección y el puerto.")
}

// relayAPI asks the server's player_api.php with the viewer's fields, and only those an Xtream player sends.
func (m *Module) relayAPI(w http.ResponseWriter, r *http.Request) {
	sid, origin, ok := m.relayOrigin(w, r)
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
	_, _ = w.Write(hideServer(body, sid))
}

// Fields of an Xtream answer that name the server, or links on it: the TV gets none of them.
var (
	serverFields = []string{"url", "port", "https_port", "rtmp_port", "server_protocol", "timezone"}
	linkFields   = []string{"stream_icon", "cover", "logo", "category_icon"}
	dropFields   = []string{"direct_source", "custom_sid"}
)

// hideServer takes the server's address out of a player_api answer: server_info loses its address and ports, logos
// become sealed links through this Nodo and direct sources go. Anything that is not JSON passes untouched.
func hideServer(body []byte, sid string) []byte {
	var v any
	if json.Unmarshal(body, &v) != nil {
		return body
	}
	var walk func(any)
	walk = func(x any) {
		switch x := x.(type) {
		case []any:
			for _, e := range x {
				walk(e)
			}
		case map[string]any:
			if si, ok := x["server_info"].(map[string]any); ok {
				for _, k := range serverFields {
					delete(si, k)
				}
			}
			for _, k := range dropFields {
				delete(x, k)
			}
			for _, k := range linkFields {
				if s, ok := x[k].(string); ok && s != "" {
					if strings.HasPrefix(s, "http://") || strings.HasPrefix(s, "https://") {
						x[k] = "/tv/xc/seg?t=" + relaySeal(sid, s)
					} else {
						delete(x, k)
					}
				}
			}
			for _, e := range x {
				walk(e)
			}
		}
	}
	walk(v)
	out, err := json.Marshal(v)
	if err != nil {
		return body
	}
	return out
}

// relayLive opens a channel's HLS playlist on the server; its links come back signed, through relaySegment.
func (m *Module) relayLive(w http.ResponseWriter, r *http.Request) {
	sid, origin, ok := m.relayOrigin(w, r)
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
	m.relayCount(sid, 0, 1)
	m.relayFetch(w, r, sid, target, true)
}

// relaySegment fetches a link a relayed playlist named: a segment, a key or another playlist.
func (m *Module) relaySegment(w http.ResponseWriter, r *http.Request) {
	sid, u, ok := relayOpen(r.URL.Query().Get("t"))
	if !ok {
		http.Error(w, "bad link", http.StatusForbidden)
		return
	}
	// An authorization that ended, or a server taken off the list, stops the channels already playing too.
	if _, ok := m.relayOriginOf(sid); !ok {
		http.Error(w, "not authorized", http.StatusForbidden)
		return
	}
	m.relayFetch(w, r, sid, u, false)
}

func (m *Module) relayFetch(w http.ResponseWriter, r *http.Request, sid, target string, playlist bool) {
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
		n, _ := io.Copy(w, resp.Body)
		m.relayCount(sid, n, 0)
		return
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, relayPlaylistMax))
	if err != nil {
		relayFailed(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
	_, _ = w.Write(rewritePlaylist(body, resp.Request.URL, sid))
}

// rewritePlaylist points every link of an HLS playlist (lines and URI="" attributes) at relaySegment, resolved
// against where the playlist came from, after its redirects.
func rewritePlaylist(body []byte, base *url.URL, sid string) []byte {
	link := func(ref string) string {
		u, err := base.Parse(strings.TrimSpace(ref))
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
			return ref
		}
		abs := u.String()
		return "/tv/xc/seg?t=" + relaySeal(sid, abs)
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
