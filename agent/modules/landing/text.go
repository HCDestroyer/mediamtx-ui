package landing

import (
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"nodo/agent/internal/httpx"
)

var (
	emailRe = regexp.MustCompile(`^[^@\s]+@[^@\s]+\.[^@\s]+$`)
	idRe    = regexp.MustCompile(`^[a-z0-9-]{1,40}$`)
	colorRe = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)
)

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
