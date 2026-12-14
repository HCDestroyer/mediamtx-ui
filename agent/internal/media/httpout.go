package media

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"nodo/agent/internal/addr"
)

// HTTP output, compatible with Astra's "http://ip:port/path" outputs: the service's transport stream is served as
// video/mp2t to every client that does a GET on that path, whatever the path looks like (play.m3u8 included: it is the
// stream, not a playlist). Several services may share one ip:port with different paths. A client that cannot keep up
// loses batches instead of slowing the others down. There is no authentication: bind it to the address your IPTV
// server reaches.

const (
	httpClientQueue  = 256
	httpWriteTimeout = 10 * time.Second
)

type httpOutput struct {
	listen string // ip:port
	path   string
}

func newHTTPOutput(a addr.Address) (Output, error) {
	body := a.Rest
	hostport, path, _ := strings.Cut(body, "/")
	path = "/" + path
	host, port, err := net.SplitHostPort(hostport)
	if err != nil {
		return nil, fmt.Errorf("an HTTP output must look like http://ip:port/path, got %q", a.Raw)
	}
	if n, err := strconv.Atoi(port); err != nil || n < 1 || n > 65535 {
		return nil, fmt.Errorf("invalid HTTP output port %q", port)
	}
	if host != "" && net.ParseIP(host) == nil {
		return nil, fmt.Errorf("an HTTP output listens on an IP address, not on %q", host)
	}
	if strings.ContainsAny(path, " \t\r\n") {
		return nil, fmt.Errorf("invalid HTTP output path %q", path)
	}
	return &httpOutput{listen: net.JoinHostPort(host, port), path: path}, nil
}

// httpHub is one listening socket shared by every output on the same ip:port.
type httpHub struct {
	addr   string
	srv    *http.Server
	mu     sync.Mutex
	routes map[string]*httpRoute
}

type httpRoute struct {
	mu      sync.Mutex
	clients map[chan []byte]struct{}
}

var (
	hubsMu sync.Mutex
	hubs   = map[string]*httpHub{}
)

func (r *httpRoute) broadcast(b []byte) {
	r.mu.Lock()
	for c := range r.clients {
		select {
		case c <- b:
		default: // slow client: this batch is lost for it
		}
	}
	r.mu.Unlock()
}

func (h *httpHub) serve(w http.ResponseWriter, req *http.Request) {
	h.mu.Lock()
	route := h.routes[req.URL.Path]
	h.mu.Unlock()
	if route == nil || (req.Method != http.MethodGet && req.Method != http.MethodHead) {
		http.NotFound(w, req)
		return
	}
	w.Header().Set("Content-Type", "video/mp2t")
	w.Header().Set("Cache-Control", "no-cache, no-store")
	w.Header().Set("Connection", "close")
	w.Header().Set("Transfer-Encoding", "identity") // raw until the connection closes, as Astra sends it: no chunks
	w.WriteHeader(http.StatusOK)
	if req.Method == http.MethodHead {
		return
	}
	rc := http.NewResponseController(w)
	_ = rc.Flush()
	c := make(chan []byte, httpClientQueue)
	route.mu.Lock()
	route.clients[c] = struct{}{}
	route.mu.Unlock()
	defer func() {
		route.mu.Lock()
		delete(route.clients, c)
		route.mu.Unlock()
	}()
	for {
		select {
		case <-req.Context().Done():
			return
		case b := <-c:
			_ = rc.SetWriteDeadline(time.Now().Add(httpWriteTimeout))
			if _, err := w.Write(b); err != nil {
				return
			}
			_ = rc.Flush()
		}
	}
}

// acquire registers a path on the listener of addr, starting it if it is the first one.
func acquireHTTP(listen, path string) (*httpHub, *httpRoute, error) {
	hubsMu.Lock()
	defer hubsMu.Unlock()
	h := hubs[listen]
	if h == nil {
		ln, err := net.Listen("tcp", listen)
		if err != nil {
			return nil, nil, fmt.Errorf("HTTP output cannot listen on %s: %w", listen, err)
		}
		h = &httpHub{addr: listen, routes: map[string]*httpRoute{}}
		h.srv = &http.Server{Handler: http.HandlerFunc(h.serve), ReadHeaderTimeout: 10 * time.Second}
		hubs[listen] = h
		go func() { _ = h.srv.Serve(ln) }()
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if _, taken := h.routes[path]; taken {
		return nil, nil, fmt.Errorf("another service already serves http://%s%s", listen, path)
	}
	r := &httpRoute{clients: map[chan []byte]struct{}{}}
	h.routes[path] = r
	return h, r, nil
}

func releaseHTTP(h *httpHub, path string) {
	hubsMu.Lock()
	defer hubsMu.Unlock()
	h.mu.Lock()
	delete(h.routes, path)
	empty := len(h.routes) == 0
	h.mu.Unlock()
	if empty {
		delete(hubs, h.addr)
		_ = h.srv.Close()
	}
}

func (o *httpOutput) Run(ctx context.Context, in <-chan []byte) error {
	h, route, err := acquireHTTP(o.listen, o.path)
	if err != nil {
		return err
	}
	defer releaseHTTP(h, o.path)
	for {
		select {
		case <-ctx.Done():
			return nil
		case b, ok := <-in:
			if !ok {
				return nil
			}
			route.broadcast(b)
		}
	}
}
