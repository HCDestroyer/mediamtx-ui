package hls

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const maxRedirects = 5

// fetcher makes the reader's HTTP requests with the address's headers.
type fetcher struct {
	client *http.Client
	ua     string
	header http.Header
}

func newFetcher(ua string, h http.Header) *fetcher {
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.MaxIdleConnsPerHost = 2
	tr.ResponseHeaderTimeout = 8 * time.Second
	tr.TLSHandshakeTimeout = 8 * time.Second
	tr.DialContext = (&net.Dialer{Timeout: 8 * time.Second, KeepAlive: 30 * time.Second}).DialContext
	f := &fetcher{ua: ua, header: h.Clone()}
	f.client = &http.Client{Transport: tr, CheckRedirect: f.checkRedirect}
	return f
}

// checkRedirect follows at most a few redirects, only to http(s), and drops the address's headers (cookies,
// tokens) when the host changes: they belong to the host they were written for.
func (f *fetcher) checkRedirect(r *http.Request, via []*http.Request) error {
	if len(via) > maxRedirects {
		return newErr(KindNetwork, "too many redirects")
	}
	if r.URL.Scheme != "http" && r.URL.Scheme != "https" {
		return newErr(KindBadPlaylist, "redirect to a non-http address refused")
	}
	if r.URL.Host != via[0].URL.Host {
		for name := range f.header {
			r.Header.Del(name)
		}
	}
	return nil
}

func (f *fetcher) close() { f.client.CloseIdleConnections() }

// response is what a request brought back.
type response struct {
	body   []byte
	final  *url.URL // after redirects: the base for relative addresses
	etag   string
	lastMo string
	notMod bool
}

// httpError is a non-2xx answer.
type httpError struct {
	status     int
	retryAfter time.Duration
}

func (e *httpError) Error() string { return fmt.Sprintf("HTTP %d", e.status) }

func statusOf(err error) int {
	var h *httpError
	if errors.As(err, &h) {
		return h.status
	}
	return 0
}

// get downloads a resource whole, refusing more than limit bytes. etag/lastMo make the request conditional; a 304
// comes back as notMod. length > 0 asks for a byte range.
func (f *fetcher) get(ctx context.Context, raw string, limit int64, timeout time.Duration, etag, lastMo string, offset, length int64) (*response, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, raw, nil)
	if err != nil {
		return nil, newErr(KindBadPlaylist, "an address cannot be requested")
	}
	for name, vs := range f.header {
		for _, v := range vs {
			req.Header.Add(name, v)
		}
	}
	req.Header.Set("User-Agent", f.ua)
	if etag != "" {
		req.Header.Set("If-None-Match", etag)
	} else if lastMo != "" {
		req.Header.Set("If-Modified-Since", lastMo)
	}
	if length > 0 {
		req.Header.Set("Range", fmt.Sprintf("bytes=%d-%d", offset, offset+length-1))
	}
	resp, err := f.client.Do(req)
	if err != nil {
		var he *Error
		if errors.As(err, &he) {
			return nil, he
		}
		return nil, err // network: the caller decides; the text may hold the URL and is never shown as is
	}
	defer resp.Body.Close()
	out := &response{final: resp.Request.URL, etag: resp.Header.Get("ETag"), lastMo: resp.Header.Get("Last-Modified")}
	switch {
	case resp.StatusCode == http.StatusNotModified && (etag != "" || lastMo != ""):
		out.notMod = true
		return out, nil
	case resp.StatusCode == http.StatusPartialContent && length > 0, resp.StatusCode == http.StatusOK:
	default:
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096)) // lets the connection be reused
		return nil, &httpError{status: resp.StatusCode, retryAfter: retryAfter(resp.Header.Get("Retry-After"))}
	}
	if resp.ContentLength > limit {
		return nil, newErr(KindTooLarge, "a response is larger than %d MiB", limit>>20)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(body)) > limit {
		return nil, newErr(KindTooLarge, "a response is larger than %d MiB", limit>>20)
	}
	if resp.ContentLength >= 0 && int64(len(body)) != resp.ContentLength && !resp.Uncompressed {
		return nil, io.ErrUnexpectedEOF
	}
	if resp.StatusCode == http.StatusOK && length > 0 {
		// The server ignored the range and sent the whole resource: cut the piece ourselves.
		if offset+length > int64(len(body)) {
			return nil, io.ErrUnexpectedEOF
		}
		body = body[offset : offset+length]
	}
	out.body = body
	return out, nil
}

// retryAfter reads Retry-After in seconds or as a date, capped at 30 s.
func retryAfter(v string) time.Duration {
	v = strings.TrimSpace(v)
	if v == "" {
		return 0
	}
	var d time.Duration
	if n, err := strconv.Atoi(v); err == nil && n >= 0 {
		d = time.Duration(n) * time.Second
	} else if t, err := http.ParseTime(v); err == nil {
		d = time.Until(t)
	}
	return min(max(d, 0), 30*time.Second)
}
