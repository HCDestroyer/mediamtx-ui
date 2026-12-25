package api

import (
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"nodo/agent/internal/auth"
)

// Some actions hand over the whole server to whoever does them: taking out every password in a file, putting accounts
// in, setting an administrator's password, turning off someone's second factor. For those a session is not enough (a
// panel left open, a stolen token): the administrator types the password again, and that holds for a few minutes.

const confirmFor = 5 * time.Minute

type confirmations struct {
	mu    sync.Mutex
	until map[string]time.Time // by session id
	now   func() time.Time
}

func newConfirmations() *confirmations {
	return &confirmations{until: map[string]time.Time{}, now: time.Now}
}

func (c *confirmations) add(session string) time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.now()
	for id, t := range c.until {
		if !t.After(now) {
			delete(c.until, id)
		}
	}
	c.until[session] = now.Add(confirmFor)
	return c.until[session]
}

func (c *confirmations) has(session string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return session != "" && c.until[session].After(c.now())
}

// confirmed lets the request go on when its session typed the password a moment ago. Otherwise it answers 403 with
// "confirm": true, which tells the panel to ask for it and try again. The API token has no password to type: whoever
// holds it reads the server's files.
func (s *Server) confirmed(w http.ResponseWriter, r *http.Request) bool {
	got := bearer(r)
	if s.cfg.Accounts != nil {
		if _, id, ok := s.cfg.Accounts.CheckSession(got); ok {
			if s.confirms.has(id) {
				return true
			}
			writeJSON(w, http.StatusForbidden, map[string]any{"error": "confirm this change with your password", "confirm": true})
			return false
		}
	}
	return s.isAPIToken(got)
}

// authConfirm handles POST /api/v1/auth/confirm {"password": "..."}.
func (s *Server) authConfirm(w http.ResponseWriter, r *http.Request) {
	user, ok := s.me(w, r)
	if !ok {
		return
	}
	g, ok := s.limited(w, r, user)
	if !ok {
		return
	}
	defer g.leave()
	var body struct {
		Password string `json:"password"`
	}
	if !decodeBody(w, r, &body) {
		return
	}
	if _, err := s.cfg.Accounts.Verify(user, body.Password); err != nil {
		g.fail()
		s.record(r, user, "auth.confirm.failed", "wrong password when confirming a change", "warn")
		writeError(w, http.StatusUnprocessableEntity, "wrong password") // not 401: the session is fine
		return
	}
	g.succeed()
	_, id, _ := s.cfg.Accounts.CheckSession(bearer(r))
	writeJSON(w, http.StatusOK, map[string]int64{"until": s.confirms.add(id).Unix()})
}

// ---- guessing ----

// guess is one attempt at a secret, counted against the caller's address and, when the password was already right,
// against the account too.
type guess struct {
	l     *auth.Limiter
	net   string // the caller's network, which others may share
	who   string // the account being checked, limited as a whole; empty when there is none
	leave func()
}

func (g guess) fail() {
	g.l.FailAs(g.net, g.who)
	if g.who != "" {
		g.l.Fail(accountKey(g.who))
	}
}

func (g guess) succeed() {
	g.l.SucceedAs(g.net, g.who)
	if g.who != "" {
		g.l.Succeed(accountKey(g.who))
	}
}

func accountKey(account string) string { return "account:" + strings.ToLower(account) }

// limited applies the shared guessing limiter to the second factor and the password checks. account, when given, is
// limited as a whole as well: a six-digit code could otherwise be tried from many addresses at once. When ok, the
// caller must call leave.
func (s *Server) limited(w http.ResponseWriter, r *http.Request, account string) (guess, bool) {
	g := guess{l: s.cfg.Limiter, net: auth.NetKey(clientKey(r)), who: account, leave: func() {}}
	keys := []string{g.net}
	if account != "" {
		keys = append(keys, accountKey(account))
	}
	var leaves []func()
	g.leave = func() {
		for _, f := range leaves {
			f()
		}
	}
	for _, k := range keys {
		wait, leave := g.l.Enter(k)
		if wait > 0 {
			g.leave()
			tooMany(w, wait)
			return g, false
		}
		leaves = append(leaves, leave)
	}
	return g, true
}

func tooMany(w http.ResponseWriter, wait time.Duration) {
	w.Header().Set("Retry-After", strconv.Itoa(int(wait.Seconds())+1))
	writeError(w, http.StatusTooManyRequests, "too many attempts, try again later")
}
