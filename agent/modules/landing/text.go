package landing

import (
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"

	"nodo/agent/internal/httpx"
)

const (
	writesPerMinute = 10
	readsPerMinute  = 120
	rateWindow      = time.Minute
)

var (
	emailRe = regexp.MustCompile(`^[^@\s]+@[^@\s]+\.[^@\s]+$`)
	idRe    = regexp.MustCompile(`^[a-z0-9-]{1,40}$`)
	colorRe = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)
)

type window struct {
	start time.Time
	n     int
}

// hit counts one event for key and tells whether it is within max for the current minute, and if not, how long until
// the next one. The caller holds mu.
func (m *Module) hit(key string, max int, now time.Time) (bool, time.Duration) {
	if len(m.rate) > 20000 {
		for k, w := range m.rate {
			if now.Sub(w.start) > rateWindow {
				delete(m.rate, k)
			}
		}
	}
	w := m.rate[key]
	if w == nil || now.Sub(w.start) >= rateWindow {
		w = &window{start: now}
		m.rate[key] = w
	}
	w.n++
	if w.n > max {
		return false, rateWindow - now.Sub(w.start)
	}
	return true, 0
}

// allow counts a public request of the caller's address; false has already answered 429.
func (m *Module) allow(w http.ResponseWriter, r *http.Request, write bool) bool {
	kind, max := "r:", readsPerMinute
	if write {
		kind, max = "w:", writesPerMinute
	}
	m.mu.Lock()
	ok, wait := m.hit(kind+clientIP(r), max, m.now())
	m.mu.Unlock()
	if !ok {
		w.Header().Set("Retry-After", strconv.Itoa(int(wait.Seconds())+1))
		httpx.WriteError(w, http.StatusTooManyRequests, "demasiados envíos, espera un minuto")
	}
	return ok
}

// clientIP is the caller's address. Behind a reverse proxy on this machine or on the private network it is the last
// X-Forwarded-For hop: the one the proxy itself wrote, so a visitor cannot dodge the limit by sending the header.
func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	if ip := net.ParseIP(host); ip != nil && (ip.IsLoopback() || ip.IsPrivate()) {
		hops := strings.Split(strings.Join(r.Header.Values("X-Forwarded-For"), ","), ",")
		if f := net.ParseIP(strings.TrimSpace(hops[len(hops)-1])); f != nil {
			return f.String()
		}
	}
	return host
}

// decodePublic reads a visitor's JSON body of at most publicBody bytes. Unknown fields are ignored: an older or newer
// landing still gets through. On failure it has already answered 400.
func decodePublic(w http.ResponseWriter, r *http.Request, v any) bool {
	if err := json.NewDecoder(io.LimitReader(r.Body, publicBody+1)).Decode(v); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "datos no válidos")
		return false
	}
	return true
}

// cleanText keeps one line: spaces collapsed, control characters out, at most max characters.
func cleanText(s string, max int) string {
	s = strings.Join(strings.FieldsFunc(s, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }), " ")
	if r := []rune(s); len(r) > max {
		s = strings.TrimSpace(string(r[:max]))
	}
	return s
}

// cleanBlock keeps several lines: line ends as \n, control characters out, at most max characters.
func cleanBlock(s string, max int) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.Map(func(r rune) rune {
		if r == '\n' || r == '\t' {
			return r
		}
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, s)
	s = strings.TrimSpace(s)
	if r := []rune(s); len(r) > max {
		s = strings.TrimSpace(string(r[:max]))
	}
	return s
}

// cleanEmail checks the basic shape of an address; empty is allowed.
func cleanEmail(s string) (string, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return "", nil
	}
	if len(s) > 160 || !emailRe.MatchString(s) {
		return "", fmt.Errorf("%w: el correo no es válido", ErrInvalid)
	}
	return s, nil
}

// cleanURL keeps an http(s) address of at most 500 characters; empty is allowed.
func cleanURL(s, what string) (string, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return "", nil
	}
	low := strings.ToLower(s)
	if len(s) > 500 || (!strings.HasPrefix(low, "https://") && !strings.HasPrefix(low, "http://")) || strings.ContainsAny(s, " \t\n<>\"") {
		return "", fmt.Errorf("%w: %s empieza con https://", ErrInvalid, what)
	}
	return s, nil
}

// cleanLink is a footer link: http(s), mailto:, tel:, a path of the site or an anchor.
func cleanLink(s string) (string, error) {
	s = strings.TrimSpace(s)
	low := strings.ToLower(s)
	for _, p := range []string{"https://", "http://", "mailto:", "tel:", "/", "#"} {
		if strings.HasPrefix(low, p) && !strings.HasPrefix(low, "//") && len(s) <= 500 && !strings.ContainsAny(s, " \t\n<>\"") {
			return s, nil
		}
	}
	return "", fmt.Errorf("%w: el enlace %q no es válido", ErrInvalid, s)
}

func roundCents(v float64) float64 { return math.Round(v*100) / 100 }

// money writes an amount the way the notices show it: Q2,490 or Q2,490.50.
func money(currency string, v float64) string {
	whole := int64(v)
	cents := int64(math.Round((v - float64(whole)) * 100))
	s := strconv.FormatInt(whole, 10)
	var b strings.Builder
	for i, c := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(c)
	}
	if cents > 0 {
		fmt.Fprintf(&b, ".%02d", cents)
	}
	return currency + b.String()
}

// withRef puts an order's reference in a payment link: in place of {ref}, or as a ref= parameter.
func withRef(link, ref string) string {
	if link == "" {
		return ""
	}
	if strings.Contains(link, "{ref}") {
		return strings.ReplaceAll(link, "{ref}", ref)
	}
	base, frag, hasFrag := strings.Cut(link, "#")
	sep := "?"
	if strings.Contains(base, "?") {
		sep = "&"
	}
	out := base + sep + "ref=" + ref
	if hasFrag {
		out += "#" + frag
	}
	return out
}
