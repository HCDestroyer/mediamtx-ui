package api

import (
	"crypto/sha256"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strings"
	"sync"
	"time"

	"nodo/agent/internal/auth"
)

// The gateway lets the panel reach MediaMTX's Control API through the agent: one address and one login,
// and MediaMTX's API can stay bound to localhost. Only /v3/ is forwarded (not /metrics or pprof).

const (
	gatewayPrefix  = "/mediamtx"
	basicCacheTTL  = 10 * time.Minute
	basicCacheSize = 1000
)

// basicCache remembers successful user:password logins so a panel polling every two seconds does not pay
// for a password hash each time. An entry stops working the moment the password changes (the epoch moves).
type basicCache struct {
	mu      sync.Mutex
	entries map[[32]byte]basicEntry
	now     func() time.Time
}

type basicEntry struct {
	user    string
	epoch   int
	expires time.Time
}

func newBasicCache() *basicCache {
	return &basicCache{entries: map[[32]byte]basicEntry{}, now: time.Now}
}

func cacheKey(user, pass string) [32]byte { return sha256.Sum256([]byte(user + "\x00" + pass)) }

func (c *basicCache) hit(accounts *auth.Store, user, pass string) bool {
	c.mu.Lock()
	e, ok := c.entries[cacheKey(user, pass)]
	c.mu.Unlock()
	if !ok || c.now().After(e.expires) || e.user != user {
		return false
	}
	epoch, exists := accounts.Epoch(user)
	return exists && epoch == e.epoch
}

func (c *basicCache) store(user, pass string, epoch int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.entries) >= basicCacheSize {
		c.entries = map[[32]byte]basicEntry{} // bounded memory under a flood of distinct logins
	}
	c.entries[cacheKey(user, pass)] = basicEntry{user: user, epoch: epoch, expires: c.now().Add(basicCacheTTL)}
}

// gatewayRole accepts a session or API token as Bearer, or HTTP Basic (what the panel already sends to
// MediaMTX): the password may be the API token, or the account's password. It returns the caller's role, or "".
// Basic with an account password is refused for accounts with two-factor on: it would skip the second factor.
func (s *Server) gatewayRole(r *http.Request) string {
	if got := bearer(r); got != "" {
		if user, ok := s.sessionUser(got); ok {
			return s.cfg.Accounts.Role(user)
		}
		if s.isAPIToken(got) {
			return auth.RoleAdmin
		}
	}
	user, pass, ok := r.BasicAuth()
	if !ok {
		return ""
	}
	if s.isAPIToken(pass) {
		return auth.RoleAdmin
	}
	if s.cfg.Accounts == nil {
		return ""
	}
	if u, found := s.cfg.Accounts.Get(user); !found || u.Disabled || u.TwoFactor {
		return ""
	}
	if s.basic.hit(s.cfg.Accounts, user, pass) {
		return s.cfg.Accounts.Role(user)
	}
	key := clientKey(r)
	if s.cfg.Limiter.Wait(key) > 0 {
		return ""
	}
	epoch, err := s.cfg.Accounts.Verify(user, pass)
	if err != nil {
		s.cfg.Limiter.FailGuess(key, user, pass)
		return ""
	}
	s.cfg.Limiter.Succeed(key)
	s.basic.store(user, pass, epoch)
	return s.cfg.Accounts.Role(user)
}

// gateway builds the handler, or nil when no upstream is configured.
func (s *Server) gateway() http.Handler {
	up := s.cfg.MediaMTXAPI
	if up == nil {
		return nil
	}
	proxy := &httputil.ReverseProxy{
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.SetURL(up)
			pr.Out.URL.Path = strings.TrimPrefix(pr.In.URL.Path, gatewayPrefix)
			pr.Out.URL.RawPath = ""
			// The caller's credentials are for the agent; MediaMTX gets its own, if it needs any.
			pr.Out.Header.Del("Authorization")
			pr.Out.Header.Del("Cookie")
			if s.cfg.MediaMTXAPIUser != "" {
				pr.Out.SetBasicAuth(s.cfg.MediaMTXAPIUser, s.cfg.MediaMTXAPIPass)
			}
			pr.Out.Header.Set("X-Forwarded-For", clientKey(pr.In))
		},
		Transport: &http.Transport{
			DialContext:           (&net.Dialer{Timeout: 3 * time.Second}).DialContext,
			ResponseHeaderTimeout: 15 * time.Second,
			MaxIdleConns:          4,
			IdleConnTimeout:       30 * time.Second,
		},
		ErrorHandler: func(w http.ResponseWriter, _ *http.Request, _ error) {
			writeError(w, http.StatusBadGateway, "MediaMTX no responde: ¿está en marcha y con la API activada?")
		},
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		role := s.gatewayRole(r)
		if role == "" {
			time.Sleep(200 * time.Millisecond) // slows down guessing
			w.Header().Set("WWW-Authenticate", `Basic realm="Nodo"`)
			writeError(w, http.StatusUnauthorized, "missing or wrong credentials")
			return
		}
		if role == auth.RoleReseller {
			writeError(w, http.StatusForbidden, "your role cannot do this")
			return
		}
		if strings.HasPrefix(role, auth.CustomPrefix) {
			// A custom role reads the live state; changing it (kicking a connection, editing a path) needs the
			// connections or the channels area open for writing.
			custom, found := s.cfg.Accounts.CustomRoleOf(role)
			write := r.Method != http.MethodGet && r.Method != http.MethodHead
			if !found || (write && custom.Areas["connections"] != auth.AccessWrite && custom.Areas["channels"] != auth.AccessWrite) {
				writeError(w, http.StatusForbidden, "your role cannot do this")
				return
			}
		} else if r.Method != http.MethodGet && r.Method != http.MethodHead && auth.RoleRank(role) < auth.RoleRank(auth.RoleOperator) {
			writeError(w, http.StatusForbidden, "your role is read only")
			return
		}
		if !strings.HasPrefix(strings.TrimPrefix(r.URL.Path, gatewayPrefix), "/v3/") {
			writeError(w, http.StatusNotFound, "only the /v3/ API is available through the gateway")
			return
		}
		proxy.ServeHTTP(w, r)
	})
}

// NewGatewayURL parses the MediaMTX API address ("http://127.0.0.1:9997"); empty disables the gateway.
func NewGatewayURL(raw string) (*url.URL, error) {
	if strings.TrimSpace(raw) == "" {
		return nil, nil
	}
	return url.Parse(strings.TrimRight(strings.TrimSpace(raw), "/"))
}
