package nodosvc

import (
	"cmp"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"nodo/agent/internal/httpx"
)

// The public API the Nodo call (contract v1). Not behind the panel's sign-in: a Nodo shows its license as Bearer,
// and every 200 answer is signed with the service's key over its exact body (X-Nodo-Firma).

type relayServer struct {
	ID       string `json:"id"`
	Bytes    int64  `json:"bytes,omitempty"`
	Sessions int64  `json:"sessions,omitempty"`
}

type relayRequest struct {
	Nodo    string        `json:"nodo"`
	Version string        `json:"version"`
	Nonce   string        `json:"nonce"`
	Time    int64         `json:"time"`
	ID      string        `json:"id,omitempty"`
	Servers []relayServer `json:"servers,omitempty"`
	Radio   *RadioSeen    `json:"radio,omitempty"`
	Bonding *BondingSeen  `json:"bonding"`
}

type verdict struct {
	ID      string `json:"id"`
	Allowed bool   `json:"allowed"`
	Until   int64  `json:"until,omitempty"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

type catalogItem struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Server string `json:"server"`
	Logo   string `json:"logo,omitempty"`
}

// Why a server is refused, with the words the Nodo's operator reads.
var refusals = map[string]string{
	"licencia_vencida":   "La licencia de Nodo venció o está suspendida.",
	"limite_nodos":       "La licencia ya está en uso en el máximo de equipos Nodo.",
	"limite_servidores":  "El plan de la licencia no admite más servidores.",
	"servidor_bloqueado": "Ese servidor no está disponible.",
	"sin_radio":          "Esta licencia no incluye Nodo Radio.",
	"sin_enlaces":        "Esta licencia no incluye recibir por varias conexiones.",
	"servidor_no_existe": "Ese servidor no está en la lista de esta licencia.",
}

func refuse(id, code string) verdict { return verdict{ID: id, Code: code, Message: refusals[code]} }

func (m *Module) publicRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/v1/relay/catalog", m.relay(m.answerCatalog))
	mux.HandleFunc("POST /api/v1/relay/authorize", m.relay(m.answerAuthorize))
	mux.HandleFunc("POST /api/v1/relay/check", m.relay(m.answerCheck))
	mux.HandleFunc("GET /api/v1/relay/logos/{id}", m.publicLogo)
	mux.HandleFunc("POST /api/v1/radio/check", m.relay(m.answerRadio))
	mux.HandleFunc("POST /api/v1/bonding/check", m.relay(m.answerBonding))
}

// call is one checked request: the license (an index into st.Licenses), the Nodo and where it already stands.
type call struct {
	req     relayRequest
	lic     int
	seen    int
	refused string // a refusal that applies to every server (license expired, too many Nodo)
	base    string // the service's address, for the logo links
	now     time.Time
	// save says the answer changed what the service must not forget (a new Nodo, an authorization): it is written at
	// once. The rest, use and last seen, can wait saveDelay.
	save bool
}

// relay checks a request (license, Nodo, nonce, time), runs the answer under the lock and signs it.
func (m *Module) relay(answer func(c *call) map[string]any) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		key, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if !ok || strings.TrimSpace(key) == "" {
			httpx.WriteError(w, http.StatusUnauthorized, "license required")
			return
		}
		var req relayRequest
		if err := json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&req); err != nil {
			httpx.WriteError(w, http.StatusBadRequest, "bad request")
			return
		}
		if !nodoRe.MatchString(req.Nodo) || !nonceRe.MatchString(req.Nonce) || len(req.Servers) > 50 {
			httpx.WriteError(w, http.StatusBadRequest, "bad nodo, nonce or servers")
			return
		}
		m.mu.Lock()
		now := m.now()
		// The failure limit is for unknown licenses only: a good one behind the same address must still get its answer.
		// The keys are random and long, so telling them apart helps nobody to guess one.
		lic, ok := m.licenseByKey(key)
		if !ok {
			allowed, wait := m.hit("ip:"+clientIP(r), failuresPerMinute, now)
			m.mu.Unlock()
			if !allowed {
				tooMany(w, wait)
				return
			}
			httpx.WriteError(w, http.StatusUnauthorized, "unknown license")
			return
		}
		if d := now.Sub(time.Unix(req.Time, 0)); d > skew || d < -skew {
			m.mu.Unlock()
			httpx.WriteError(w, http.StatusBadRequest, "the clocks of the Nodo and the service differ by more than 10 minutes")
			return
		}
		for n, at := range m.nonces {
			if now.Sub(at) > 2*skew {
				delete(m.nonces, n)
			}
		}
		if _, dup := m.nonces[req.Nonce]; dup {
			m.mu.Unlock()
			httpx.WriteError(w, http.StatusConflict, "nonce already used")
			return
		}
		if allowed, wait := m.hit(licenseRate+m.st.Licenses[lic].ID, licensePerMinute, now); !allowed {
			m.mu.Unlock()
			tooMany(w, wait)
			return
		}
		m.nonces[req.Nonce] = now
		c := &call{req: req, lic: lic, now: now, base: m.base(r)}
		l := m.st.Licenses[lic]
		seen, known := m.seen(l.ID, req.Nodo)
		switch {
		case !l.active(now):
			c.refused = "licencia_vencida"
		case !known && m.nodosOf(l.ID) >= cmp.Or(l.MaxNodos, maxSeen):
			c.refused = "limite_nodos"
		}
		if c.refused == "" {
			if !known {
				m.st.Seen = append(m.st.Seen, Seen{License: l.ID, Nodo: req.Nodo, First: now.Unix()})
				seen = len(m.st.Seen) - 1
				c.save = true
			}
			s := &m.st.Seen[seen]
			s.Last, s.Version = now.Unix(), cleanText(req.Version, 40)
		}
		c.seen = seen
		out := answer(c)
		if !c.save {
			m.saveSoon()
		} else if err := m.save(); err != nil {
			m.log.Warn("could not save the service state", "error", err)
		}
		m.mu.Unlock()

		out["nodo"], out["nonce"], out["time"] = req.Nodo, req.Nonce, now.Unix()
		body, _ := json.Marshal(out)
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Nodo-Firma", base64.StdEncoding.EncodeToString(ed25519.Sign(m.key, body)))
		_, _ = w.Write(body)
	}
}

// base is the service's address for the links it gives.
func (m *Module) base(r *http.Request) string {
	if u := strings.TrimRight(m.st.Settings.PublicURL, "/"); u != "" {
		return u
	}
	scheme := "http"
	if r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https" {
		scheme = "https"
	}
	return scheme + "://" + r.Host
}

func (m *Module) nodosOf(license string) int {
	n := 0
	for _, s := range m.st.Seen {
		if s.License == license {
			n++
		}
	}
	return n
}

func (m *Module) answerCatalog(c *call) map[string]any {
	list := []catalogItem{}
	if c.refused == "" {
		l := m.st.Licenses[c.lic]
		for _, e := range m.st.Catalog {
			if !visible(l, e) {
				continue
			}
			it := catalogItem{ID: e.ID, Name: e.Name, Server: e.Server}
			if e.Logo != "" {
				it.Logo = c.base + "/api/v1/relay/logos/" + e.ID
			}
			list = append(list, it)
		}
	}
	return map[string]any{"catalog": list}
}

// judge decides one server for the Nodo of the call; taken is how many it already has authorized besides this one.
func (m *Module) judge(c *call, id string, taken int) verdict {
	if c.refused != "" {
		return refuse(id, c.refused)
	}
	l := m.st.Licenses[c.lic]
	e, ok := m.entry(id)
	switch {
	case !ok || (len(l.Servers) > 0 && !slices.Contains(l.Servers, id)):
		return refuse(id, "servidor_no_existe")
	case e.Blocked:
		return refuse(id, "servidor_bloqueado")
	case l.MaxServers > 0 && taken >= l.MaxServers:
		return refuse(id, "limite_servidores")
	}
	until := c.now.Add(time.Duration(m.authDays()) * 24 * time.Hour).Unix()
	if l.Until > 0 && l.Until < until {
		until = l.Until
	}
	return verdict{ID: id, Allowed: true, Until: until}
}

func (m *Module) answerAuthorize(c *call) map[string]any {
	id := c.req.ID
	taken := 0
	if c.refused == "" {
		s := &m.st.Seen[c.seen]
		for other, until := range s.Servers {
			if other != id && until > c.now.Unix() {
				taken++
			}
		}
	}
	v := m.judge(c, id, taken)
	if v.Allowed {
		s := &m.st.Seen[c.seen]
		if s.Servers == nil {
			s.Servers = map[string]int64{}
		}
		s.Servers[id] = v.Until
		c.save = true
	}
	out := map[string]any{"id": v.ID, "allowed": v.Allowed, "code": v.Code, "message": v.Message}
	if v.Allowed {
		out["until"] = v.Until
	}
	return out
}

func (m *Module) answerCheck(c *call) map[string]any {
	list := []verdict{}
	now := map[string]int64{}
	var had map[string]int64 // what this Nodo was authorized for until this check
	if c.seen >= 0 {
		had = m.st.Seen[c.seen].Servers
	}
	counted := map[string]bool{}
	for _, s := range c.req.Servers {
		if !idRe.MatchString(s.ID) {
			continue
		}
		v := m.judge(c, s.ID, len(now))
		list = append(list, v)
		if v.Allowed {
			now[s.ID] = v.Until
		}
		// The use counts even when the server is refused now, if it went through while it was authorized; that of any
		// other server is made up. Each server once.
		if _, was := had[s.ID]; (was || v.Allowed) && !counted[s.ID] && (s.Bytes > 0 || s.Sessions > 0) {
			counted[s.ID] = true
			m.addUsage(c, s)
		}
	}
	if c.refused == "" {
		m.st.Seen[c.seen].Servers = now
	}
	return map[string]any{"servers": list}
}

// addUsage adds what a Nodo reports for a server to its day. The caller holds mu.
func (m *Module) addUsage(c *call, s relayServer) {
	// Days in the service's own time zone: what the operator calls "today".
	day := c.now.Format("2006-01-02")
	lic := m.st.Licenses[c.lic].ID
	add := func(u *Usage) {
		u.Bytes += min(max(s.Bytes, 0), maxDayBytes-min(u.Bytes, maxDayBytes))
		u.Sessions += min(max(s.Sessions, 0), maxDaySessions-min(u.Sessions, maxDaySessions))
	}
	for i := len(m.st.Usage) - 1; i >= 0 && m.st.Usage[i].Day >= day; i-- { // today's are the last ones
		u := &m.st.Usage[i]
		if u.Day == day && u.License == lic && u.Nodo == c.req.Nodo && u.Server == s.ID {
			add(u)
			return
		}
	}
	oldest, rows := c.now.AddDate(0, 0, -usageDays).Format("2006-01-02"), 0
	for _, u := range m.st.Usage {
		if u.License == lic {
			rows++
		}
	}
	m.st.Usage = slices.DeleteFunc(m.st.Usage, func(u Usage) bool {
		if u.License == lic && rows >= maxUsage {
			rows--
			return true
		}
		return u.Day < oldest
	})
	u := Usage{Day: day, License: lic, Nodo: c.req.Nodo, Server: s.ID}
	add(&u)
	m.st.Usage = append(m.st.Usage, u)
}

func (m *Module) publicLogo(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	m.mu.Lock()
	e, ok := m.entry(id)
	m.mu.Unlock()
	if !ok || e.Logo == "" || e.Blocked || !idRe.MatchString(id) {
		http.NotFound(w, r)
		return
	}
	data, err := os.ReadFile(filepath.Join(m.dir, logoDir, id))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", e.Logo)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'")
	w.Header().Set("Cache-Control", "max-age=3600")
	_, _ = w.Write(data)
}

// planUntil is how long a plan holds without another answer.
func (m *Module) planUntil(c *call) int64 {
	until := c.now.Add(time.Duration(m.authDays()) * 24 * time.Hour).Unix()
	if l := m.st.Licenses[c.lic]; l.Until > 0 && l.Until < until {
		until = l.Until
	}
	return until
}

// here is what is kept of the Nodo that asks; nil when it is not one of the license's.
func (m *Module) here(c *call) *Seen {
	if c.refused == "limite_nodos" || c.seen < 0 || c.seen >= len(m.st.Seen) {
		return nil
	}
	if s := &m.st.Seen[c.seen]; s.License == m.st.Licenses[c.lic].ID && s.Nodo == c.req.Nodo {
		return s
	}
	return nil
}

// answerRadio is a Nodo Radio's daily check: its plan and how long it holds without another answer. A Nodo Radio
// never takes a station off the air because of it; it only stops making new ones.
func (m *Module) answerRadio(c *call) map[string]any {
	l := m.st.Licenses[c.lic]
	code := c.refused
	if code == "" && l.Radio == nil {
		code = "sin_radio"
	}
	use := RadioSeen{}
	if c.req.Radio != nil {
		use.Stations, use.Listeners = max(c.req.Radio.Stations, 0), max(c.req.Radio.Listeners, 0)
	}
	out := map[string]any{"allowed": code == "", "code": code, "message": refusals[code]}
	if code == "" {
		until := m.planUntil(c)
		out["until"], out["plan"], use.Until = until, *l.Radio, until
	}
	if s := m.here(c); s != nil {
		s.Radio = &use
	}
	return out
}

// answerBonding is the daily check of a Nodo that receives by several links. It never cuts a stream because of it.
func (m *Module) answerBonding(c *call) map[string]any {
	l := m.st.Licenses[c.lic]
	code := c.refused
	if code == "" && l.Bonding == nil {
		code = "sin_enlaces"
	}
	use := BondingSeen{}
	if c.req.Bonding != nil {
		use.Streams = max(c.req.Bonding.Streams, 0)
	}
	out := map[string]any{"allowed": code == "", "code": code, "message": refusals[code]}
	if code == "" {
		use.Until = m.planUntil(c)
		out["until"], out["plan"] = use.Until, *l.Bonding
	}
	if s := m.here(c); s != nil {
		s.Bonding = &use
	}
	return out
}
