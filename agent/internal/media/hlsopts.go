package media

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"nodo/agent/internal/addr"
)

// Address options of HTTP/HLS inputs read through FFmpeg:
//
//	#variant=best|worst|720|<=720   pick a rendition of a master playlist (the agent reads the master itself)
//	#referer=<url>                  Referer header
//	#cookies=<a=b; c=d>             Cookie header
//	#headers=<Name: value|Name: value>   more request headers, separated by |
//
// Values may be percent-encoded (%26 for &, %7C for |, %23 for #); they are decoded before use. Control characters
// are refused after decoding, so a value can never add a header line of its own.

const (
	maxOptionLen   = 2048
	maxMasterBytes = 1 << 20
	masterTimeout  = 8 * time.Second
	maxRedirects   = 5
)

var headerName = regexp.MustCompile(`^[A-Za-z0-9!#$%&'*+.^_` + "`" + `~-]+$`)

// httpOpts are the request headers an address asks for.
type httpOpts struct {
	referer string
	cookies string
	headers []string // "Name: value"
}

func decodeOption(name, v string) (string, error) {
	d, err := url.PathUnescape(v)
	if err != nil {
		return "", fmt.Errorf("option %s is not valid percent-encoding", name)
	}
	if len(d) > maxOptionLen {
		return "", fmt.Errorf("option %s is longer than %d characters", name, maxOptionLen)
	}
	for _, r := range d {
		if r < 0x20 || r == 0x7f {
			return "", fmt.Errorf("option %s has control characters", name)
		}
	}
	return strings.TrimSpace(d), nil
}

// parseHTTPOpts reads and validates referer, cookies and headers.
func parseHTTPOpts(a addr.Address) (httpOpts, error) {
	var o httpOpts
	var err error
	if v, ok := a.Options["referer"]; ok {
		if o.referer, err = decodeOption("referer", v); err != nil {
			return o, err
		}
	}
	if v, ok := a.Options["cookies"]; ok {
		if o.cookies, err = decodeOption("cookies", v); err != nil {
			return o, err
		}
	}
	if v, ok := a.Options["headers"]; ok {
		d, err := decodeOption("headers", v)
		if err != nil {
			return o, err
		}
		for _, h := range strings.Split(d, "|") {
			h = strings.TrimSpace(h)
			if h == "" {
				continue
			}
			name, value, ok := strings.Cut(h, ":")
			name = strings.TrimSpace(name)
			if !ok || !headerName.MatchString(name) {
				return o, fmt.Errorf("option headers must look like Name: value|Name: value, got a bad entry")
			}
			switch strings.ToLower(name) {
			case "host", "content-length", "transfer-encoding", "connection":
				return o, fmt.Errorf("option headers cannot set %s", name)
			}
			o.headers = append(o.headers, name+": "+strings.TrimSpace(value))
		}
	}
	return o, nil
}

// empty reports whether no header was asked for.
func (o httpOpts) empty() bool { return o.referer == "" && o.cookies == "" && len(o.headers) == 0 }

// lines returns every header as "Name: value".
func (o httpOpts) lines() []string {
	var out []string
	if o.referer != "" {
		out = append(out, "Referer: "+o.referer)
	}
	if o.cookies != "" {
		out = append(out, "Cookie: "+o.cookies)
	}
	return append(out, o.headers...)
}

// ffmpegHeaders is the value of FFmpeg's -headers: lines ending in CRLF. FFmpeg also hands it to the segment
// requests of an HLS playlist, which a separate -referer option does not reach on old builds.
func (o httpOpts) ffmpegHeaders() string {
	if o.empty() {
		return ""
	}
	return strings.Join(o.lines(), "\r\n") + "\r\n"
}

// ValidateVariant checks a #variant value.
func ValidateVariant(v string) error {
	if v == "" || v == "best" || v == "worst" {
		return nil
	}
	if _, err := variantHeight(v); err != nil {
		return fmt.Errorf("option variant must be best, worst, a height such as 720 or <=720")
	}
	return nil
}

func variantHeight(v string) (int, error) {
	n, err := strconv.Atoi(strings.TrimPrefix(v, "<="))
	if err != nil || n < 1 || n > 10000 {
		return 0, fmt.Errorf("bad height")
	}
	return n, nil
}

// variant is one rendition of a master playlist.
type variant struct {
	uri       string
	bandwidth int
	height    int
	// separateAudio is set when the rendition takes its audio from another playlist (EXT-X-MEDIA), which a plain
	// media playlist URL would lose.
	separateAudio bool
}

var attrRe = regexp.MustCompile(`([A-Z0-9-]+)=("[^"]*"|[^,]*)`)

// parseMaster reads the renditions of a master playlist. ok is false when the text is not a master playlist.
func parseMaster(text string, base *url.URL) (vs []variant, ok bool) {
	lines := strings.Split(strings.ReplaceAll(text, "\r", ""), "\n")
	if len(lines) == 0 || !strings.HasPrefix(strings.TrimSpace(lines[0]), "#EXTM3U") {
		return nil, false
	}
	audioGroups := map[string]bool{} // groups whose renditions have their own playlist
	for _, l := range lines {
		if strings.HasPrefix(l, "#EXT-X-MEDIA:") {
			attrs := attrs(l)
			if attrs["TYPE"] == "AUDIO" && attrs["URI"] != "" {
				audioGroups[attrs["GROUP-ID"]] = true
			}
		}
	}
	for i := 0; i < len(lines); i++ {
		l := strings.TrimSpace(lines[i])
		if !strings.HasPrefix(l, "#EXT-X-STREAM-INF:") {
			continue
		}
		at := attrs(l)
		v := variant{}
		v.bandwidth, _ = strconv.Atoi(at["BANDWIDTH"])
		if res := at["RESOLUTION"]; res != "" {
			if _, h, found := strings.Cut(strings.ToLower(res), "x"); found {
				v.height, _ = strconv.Atoi(h)
			}
		}
		v.separateAudio = at["AUDIO"] != "" && audioGroups[at["AUDIO"]]
		for i++; i < len(lines); i++ { // the URI is the next line that is not a comment
			next := strings.TrimSpace(lines[i])
			if next == "" || strings.HasPrefix(next, "#") {
				continue
			}
			ref, err := url.Parse(next)
			if err == nil {
				v.uri = base.ResolveReference(ref).String()
			}
			break
		}
		if v.uri != "" {
			vs = append(vs, v)
		}
	}
	return vs, len(vs) > 0
}

func attrs(line string) map[string]string {
	_, rest, _ := strings.Cut(line, ":")
	out := map[string]string{}
	for _, m := range attrRe.FindAllStringSubmatch(rest, -1) {
		out[m[1]] = strings.Trim(m[2], `"`)
	}
	return out
}

// chooseVariant applies the policy; nil when there is nothing to choose.
func chooseVariant(vs []variant, policy string) *variant {
	if len(vs) == 0 {
		return nil
	}
	best := func(cands []variant, lowest bool) *variant {
		var pick *variant
		for i := range cands {
			c := &cands[i]
			if pick == nil || (!lowest && c.bandwidth > pick.bandwidth) || (lowest && c.bandwidth < pick.bandwidth) {
				pick = c
			}
		}
		return pick
	}
	switch policy {
	case "best":
		return best(vs, false)
	case "worst":
		return best(vs, true)
	}
	limit, err := variantHeight(policy)
	if err != nil {
		return nil
	}
	var within, known []variant
	for _, v := range vs {
		if v.height > 0 {
			known = append(known, v)
			if v.height <= limit {
				within = append(within, v)
			}
		}
	}
	if len(within) > 0 {
		return best(within, false)
	}
	if len(known) > 0 { // every rendition is taller than asked: take the smallest
		low := known[0]
		for _, v := range known {
			if v.height < low.height || (v.height == low.height && v.bandwidth < low.bandwidth) {
				low = v
			}
		}
		return &low
	}
	return best(vs, false)
}

// resolveVariant fetches a master playlist and returns the URL of the chosen rendition. It returns "" (and no
// error worth acting on) whenever the original URL should be used as it is: not a master playlist, a rendition that
// needs a separate audio playlist, a failed request. It never makes an input fail.
func resolveVariant(ctx context.Context, raw, policy, ua string, o httpOpts) string {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return ""
	}
	ctx, cancel := context.WithTimeout(ctx, masterTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, raw, nil)
	if err != nil {
		return ""
	}
	if ua != "" {
		req.Header.Set("User-Agent", ua)
	}
	apply := func(r *http.Request) {
		for _, h := range o.lines() {
			name, value, _ := strings.Cut(h, ": ")
			r.Header.Set(name, value)
		}
	}
	apply(req)
	client := &http.Client{CheckRedirect: func(r *http.Request, via []*http.Request) error {
		if len(via) > maxRedirects {
			return fmt.Errorf("too many redirects")
		}
		if r.URL.Scheme != "http" && r.URL.Scheme != "https" {
			return fmt.Errorf("redirect to %s refused", r.URL.Scheme)
		}
		if r.URL.Host != via[0].URL.Host { // credentials and tokens stay with the host they were meant for
			for _, h := range o.lines() {
				name, _, _ := strings.Cut(h, ": ")
				r.Header.Del(name)
			}
		}
		return nil
	}}
	resp, err := client.Do(req)
	if err != nil {
		return ""
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return ""
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxMasterBytes))
	if err != nil {
		return ""
	}
	vs, ok := parseMaster(string(body), resp.Request.URL)
	if !ok {
		return ""
	}
	pick := chooseVariant(vs, policy)
	if pick == nil || pick.separateAudio {
		return ""
	}
	return pick.uri
}
