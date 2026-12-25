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
	turn    map[[32]byte]*turn // credentials being checked, so the panel's parallel requests pay for one check
	now     func() time.Time
}

type turn struct {
	sync.Mutex
	users int
}

type basicEntry struct {
	user    string
	epoch   int
	expires time.Time
}

func newBasicCache() *basicCache {
	return &basicCache{entries: map[[32]byte]basicEntry{}, turn: map[[32]byte]*turn{}, now: time.Now}
}

func cacheKey(user, pass string) [32]byte { return sha256.Sum256([]byte(user + "\x00" + pass)) }

// wait takes the turn of these credentials; call the result when done.
func (c *basicCache) wait(user, pass string) func() {
	key := cacheKey(user, pass)
	c.mu.Lock()
	t := c.turn[key]
	if t == nil {
		t = &turn{}
		c.turn[key] = t
	}
	t.users++
	c.mu.Unlock()
	t.Lock()
	return func() {
		t.Unlock()
		c.mu.Lock()
		defer c.mu.Unlock()
		if t.users--; t.users == 0 {
			delete(c.turn, key)
		}
	}
}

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
	defer s.basic.wait(user, pass)()
	if s.basic.hit(s.cfg.Accounts, user, pass) { // another request just checked them
		return s.cfg.Accounts.Role(user)
	}
	key := auth.NetKey(clientKey(r))
	wait, leave := s.cfg.Limiter.Enter(key)
	if wait > 0 {
		return ""
	}
	defer leave()
	version, _ := s.cfg.Accounts.Epoch(user)
	if s.cfg.Limiter.KnownBad(key, user, pass, version) {
		return ""
	}
	epoch, err := s.cfg.Accounts.Verify(user, pass)
	if err != nil {
		s.cfg.Limiter.FailAt(key, user, pass, version)
		return ""
	}
	s.cfg.Limiter.SucceedAs(key, user)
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
			pr.Out.Header.Del("Accept-Encoding") // the answer may have to be read (see redactResponse)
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
	hiding := *proxy // the same way there, with the secrets of the answers hidden
	hiding.ModifyResponse = redactResponse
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
		// The path is judged as it will be sent: "/v3/config/paths/../global/patch" must not pass for a path.
		path := strings.TrimPrefix(r.URL.Path, gatewayPrefix)
		if !strings.HasPrefix(path, "/v3/") || hasDotSegment(path) {
			writeError(w, http.StatusNotFound, "only the /v3/ API is available through the gateway")
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead && !managesHost(role) {
			if status, msg := gatewayWriteProblem(w, r, path); status != 0 {
				writeError(w, status, msg)
				return
			}
		}
		if s.roleSeesSecrets(role, "channels") {
			proxy.ServeHTTP(w, r)
			return
		}
		hiding.ServeHTTP(w, r)
	})
}

// hasDotSegment finds "." and ".." segments and empty ones, which a server may resolve to another path.
func hasDotSegment(path string) bool {
	for _, seg := range strings.Split(strings.Trim(path, "/"), "/") {
		if seg == "" || seg == "." || seg == ".." {
			return true
		}
	}
	return false
}

// NewGatewayURL parses the MediaMTX API address ("http://127.0.0.1:9997"); empty disables the gateway.
func NewGatewayURL(raw string) (*url.URL, error) {
	if strings.TrimSpace(raw) == "" {
		return nil, nil
	}
	return url.Parse(strings.TrimRight(strings.TrimSpace(raw), "/"))
}
