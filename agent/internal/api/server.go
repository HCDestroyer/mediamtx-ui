// Package api serves the agent's HTTP API: JSON over HTTP with a bearer token.
package api

import (
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"nodo/agent/internal/audit"
	"nodo/agent/internal/module"
	"regexp"
	"strings"
	"time"

	"nodo/agent/internal/auth"
	"nodo/agent/internal/binaries"
	"nodo/agent/internal/host"
	"nodo/agent/internal/mtxconf"
	"nodo/agent/internal/play"
	"nodo/agent/internal/preview"
	"nodo/agent/internal/service"
	"nodo/agent/internal/slate"
	"nodo/agent/internal/supervisor"
	"nodo/agent/internal/tunnel"
	"nodo/agent/internal/videos"
)

// Info is shown by GET /api/v1/info.
type Info struct {
	Version   string `json:"version"`
	FFmpeg    string `json:"ffmpeg"` // version line, empty when not found
	MediaMTX  bool   `json:"mediamtx"`
	StartedAt int64  `json:"startedAt"`
	// Edition is the build of the agent ("full", "site"...); Modules its optional parts. The panel shows only the
	// pages of the modules present.
	Edition string   `json:"edition,omitempty"`
	Modules []string `json:"modules"`
	// Off lists the modules that are there but turned off (Nodo Radio in the TV edition, until it is turned on).
	Off []string `json:"off,omitempty"`
	// Name is the node's own name, set by an administrator (PUT /api/v1/node); empty when none was set.
	Name string `json:"name,omitempty"`
}

// Config wires the server.
type Config struct {
	Token string
	// AllowOrigins lists the origins allowed by CORS; "*" allows any (the token is in a header, not a cookie).
	AllowOrigins []string
	Info         Info
	// Panel serves the web interface at "/" (embedded in the binary); nil serves the API only.
	Panel http.Handler
	// Accounts enables user and password login (session tokens). Nil leaves only the API token.
	Accounts *auth.Store
	// Limiter slows down password guessing per client address; defaults to 5 free failures, then 2 s doubling to 10 min.
	Limiter *auth.Limiter
	// MediaMTX manages the additional MediaMTX configuration file; nil disables /api/v1/mediamtx.
	MediaMTX *mtxconf.Manager
	// Binaries installs MediaMTX versions; Supervisor runs the selected one. Either may be nil.
	Binaries   *binaries.Manager
	Supervisor *supervisor.Supervisor
	// Host reports resources, network, hardware and recommendations; nil disables /api/v1/host.
	Host *host.Monitor
	// Play is HTTP play (/play/<id>, /play/playlist.m3u); PlayStore holds its access configuration.
	Play      *play.Handler
	PlayStore *play.Store
	// MediaMTXAPI is where MediaMTX's Control API listens (normally http://127.0.0.1:9997); the agent forwards
	// /mediamtx/v3/... to it for authenticated callers. Nil disables the gateway.
	MediaMTXAPI     *url.URL
	MediaMTXAPIUser string
	MediaMTXAPIPass string
	// FFmpeg is the FFmpeg binary (or name) reported by /binaries.
	FFmpeg string
	// Audit records changes and events; nil keeps no history.
	Audit *audit.Log
	// Preview turns a running service into a small HLS stream for the panel; nil disables the preview routes.
	Preview *preview.Manager
	// DataDir is where the agent keeps its files; the benchmark measures the disk there.
	DataDir string
	// Slate builds the waiting screens and keeps their pictures; nil disables /api/v1/slate.
	Slate *slate.Store
	// Videos keeps and converts the videos that channels play in a loop; nil disables /api/v1/videos.
	Videos *videos.Store
	// Tunnels runs the WireGuard tunnels to remote sites; nil disables /api/v1/tunnels.
	Tunnels *tunnel.Manager
	// Modules are the optional parts of this edition, already set up; each adds its routes.
	Modules []module.Module
}

// Server holds the routes.
type Server struct {
	basic    *basicCache
	confirms *confirmations
	cfg      Config
	mgr      *service.Manager
	mux      *http.ServeMux
}

const maxBody = 1 << 20

// New creates the handler tree.
func New(cfg Config, mgr *service.Manager) http.Handler {
	if cfg.Limiter == nil {
		cfg.Limiter = auth.NewLimiter(5, 2*time.Second, 10*time.Minute)
	}
	s := &Server{cfg: cfg, mgr: mgr, mux: http.NewServeMux(), basic: newBasicCache(), confirms: newConfirmations()}
	if gw := s.gateway(); gw != nil {
		s.mux.Handle(gatewayPrefix+"/", gw)
	} else {
		// No MediaMTX on this Nodo: say so in JSON instead of letting the panel's index.html answer.
		s.mux.HandleFunc(gatewayPrefix+"/", func(w http.ResponseWriter, _ *http.Request) {
			writeError(w, http.StatusServiceUnavailable, "este Nodo no tiene MediaMTX configurado")
		})
	}
	s.mux.HandleFunc("GET /api/v1/mediamtx/config", s.operator(s.mtxState))
	s.mux.HandleFunc("PUT /api/v1/mediamtx/config", s.admin(s.mtxApply))
	s.mux.HandleFunc("POST /api/v1/mediamtx/validate", s.admin(s.mtxValidate))
	s.mux.HandleFunc("POST /api/v1/mediamtx/undo", s.admin(s.mtxUndo))
	s.mux.HandleFunc("PUT /api/v1/mediamtx/paths/{name...}", s.auth(s.mtxPath("set")))
	s.mux.HandleFunc("PATCH /api/v1/mediamtx/paths/{name...}", s.auth(s.mtxPath("patch")))
	s.mux.HandleFunc("DELETE /api/v1/mediamtx/paths/{name...}", s.auth(s.mtxPath("remove")))
	for _, m := range cfg.Modules {
		m.Routes(module.Router{Mux: s.mux, Auth: s.auth, Operator: s.operator, Admin: s.admin, Support: s.support, Tech: s.tech,
			Reseller: s.reseller})
	}
	if cfg.Play != nil {
		// Not behind s.auth: viewers are not panel users. The handler applies address rules and tokens itself.
		s.mux.Handle("/play/", cfg.Play)
		s.mux.HandleFunc("GET /api/v1/play/clients", s.auth(s.playClients))
	}
	if cfg.PlayStore != nil {
		s.mux.HandleFunc("GET /api/v1/play/config", s.operator(s.playConfig))
		s.mux.HandleFunc("PUT /api/v1/play/config", s.auth(s.playSetConfig))
	}
	if cfg.Slate != nil {
		s.mux.HandleFunc("GET /api/v1/slate", s.auth(s.slateGet))
		s.mux.HandleFunc("PUT /api/v1/slate", s.admin(s.slatePut))
		s.mux.HandleFunc("POST /api/v1/slate/images", s.auth(s.slateUpload))
		s.mux.HandleFunc("POST /api/v1/slate/preview", s.auth(s.slatePreview))
		s.mux.HandleFunc("GET /api/v1/slate/images/{id}", s.auth(s.slateImage))
		s.mux.HandleFunc("DELETE /api/v1/slate/images/{id}", s.auth(s.slateDeleteImage))
	}
	if cfg.Videos != nil {
		s.videoRoutes()
	}
	if cfg.Tunnels != nil {
		s.tunnelRoutes()
	}
	s.mux.HandleFunc("GET /api/v1/host", s.auth(s.hostView))
	s.mux.HandleFunc("POST /api/v1/host/benchmark", s.auth(s.hostBenchmark))
	s.mux.HandleFunc("POST /api/v1/host/tune/{id}", s.auth(s.hostTune))
	s.mux.HandleFunc("GET /api/v1/binaries", s.auth(s.binList))
	s.mux.HandleFunc("GET /api/v1/binaries/mediamtx/latest", s.auth(s.binLatest))
	s.mux.HandleFunc("POST /api/v1/binaries/mediamtx/install", s.admin(s.binInstall))
	s.mux.HandleFunc("POST /api/v1/binaries/mediamtx/use", s.admin(s.binUse))
	s.mux.HandleFunc("DELETE /api/v1/binaries/mediamtx/{version}", s.admin(s.binRemove))
	s.mux.HandleFunc("GET /api/v1/mediamtx/process", s.auth(s.procStatus))
	s.mux.HandleFunc("POST /api/v1/mediamtx/process/{action}", s.admin(s.procAction))
	s.mux.HandleFunc("GET /api/v1/auth/status", s.authStatus)
	s.mux.HandleFunc("POST /api/v1/auth/setup", s.authSetup)
	s.mux.HandleFunc("POST /api/v1/auth/login", s.authLogin)
	s.mux.HandleFunc("POST /api/v1/auth/password", s.authPassword)
	s.accountRoutes()
	s.mux.HandleFunc("GET /api/v1/audit", s.operator(s.auditList))
	s.mux.HandleFunc("GET /metrics", s.auth(s.metrics))
	s.mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "ok") })
	s.mux.HandleFunc("GET /api/v1/info", s.auth(s.info))
	s.mux.HandleFunc("PUT /api/v1/node", s.admin(s.setNodeName))
	s.mux.HandleFunc("GET /api/v1/services", s.auth(s.list))
	s.mux.HandleFunc("POST /api/v1/services", s.auth(s.create))
	s.mux.HandleFunc("POST /api/v1/services/import/astra", s.auth(s.importAstra))
	s.mux.HandleFunc("POST /api/v1/import/astra-config", s.admin(s.importAstraConfig))
	s.mux.HandleFunc("GET /api/v1/config/export", s.admin(s.configExport))
	s.mux.HandleFunc("POST /api/v1/config/import", s.admin(s.configImport))
	s.mux.HandleFunc("GET /api/v1/debug/cpu", s.admin(s.cpuProfile))
	s.mux.HandleFunc("GET /api/v1/services/{id}", s.auth(s.get))
	s.mux.HandleFunc("PUT /api/v1/services/{id}", s.auth(s.update))
	s.mux.HandleFunc("DELETE /api/v1/services/{id}", s.auth(s.remove))
	s.mux.HandleFunc("POST /api/v1/services/{id}/enable", s.auth(s.setEnabled(true)))
	s.mux.HandleFunc("POST /api/v1/services/{id}/disable", s.auth(s.setEnabled(false)))
	s.mux.HandleFunc("POST /api/v1/probe", s.operator(s.probe))
	s.mux.HandleFunc("POST /api/v1/services/{id}/switch", s.auth(s.switchInput))
	s.mux.HandleFunc("POST /api/v1/services/{id}/release", s.auth(s.releaseInput))
	if cfg.Preview != nil {
		s.mux.HandleFunc("POST /api/v1/services/{id}/preview", s.auth(s.previewStart))
		s.mux.HandleFunc("GET /api/v1/services/{id}/preview/{file}", s.auth(s.previewFile))
		s.mux.HandleFunc("DELETE /api/v1/services/{id}/preview", s.auth(s.previewStop))
	}
	// Unknown API paths answer JSON, never the panel's index.html.
	s.mux.HandleFunc("/api/", func(w http.ResponseWriter, _ *http.Request) { writeError(w, http.StatusNotFound, "not found") })
	if cfg.Panel != nil {
		s.mux.Handle("/", cfg.Panel)
	}
	return s.cors(s.mux)
}

// ---- middleware ----

func (s *Server) cors(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		if origin != "" && s.originAllowed(origin) {
			h := w.Header()
			if len(s.cfg.AllowOrigins) == 1 && s.cfg.AllowOrigins[0] == "*" {
				h.Set("Access-Control-Allow-Origin", "*")
			} else {
				h.Set("Access-Control-Allow-Origin", origin)
				h.Add("Vary", "Origin")
			}
			h.Set("Access-Control-Allow-Headers", "Authorization, Content-Type")
			h.Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
			h.Set("Access-Control-Max-Age", "600")
		}
		if r.Method == http.MethodOptions { // preflight carries no credentials
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) originAllowed(origin string) bool {
	for _, o := range s.cfg.AllowOrigins {
		if o == "*" || strings.EqualFold(o, origin) {
			return true
		}
	}
	return false
}

// bearer extracts the credential of a request.
func bearer(r *http.Request) string {
	got, _ := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	return got
}

func (s *Server) isAPIToken(got string) bool {
	return got != "" && s.cfg.Token != "" && subtle.ConstantTimeCompare([]byte(got), []byte(s.cfg.Token)) == 1
}

// sessionUser returns the account of a valid session token.
func (s *Server) sessionUser(got string) (string, bool) {
	if s.cfg.Accounts == nil || got == "" {
		return "", false
	}
	return s.cfg.Accounts.Check(got)
}

// principal identifies the caller: the API token is an administrator; a session token belongs to an account
// with a role. ok is false for anything else.
func (s *Server) principal(r *http.Request) (user, role string, ok bool) {
	got := bearer(r)
	if u, found := s.sessionUser(got); found {
		if role := s.cfg.Accounts.Role(u); role != "" {
			return u, role, true
		}
		return "", "", false
	}
	if s.isAPIToken(got) {
		return "api-token", auth.RoleAdmin, true
	}
	return "", "", false
}

// auth lets any signed-in caller read and operators change things; viewers are read only.
func (s *Server) auth(next http.HandlerFunc) http.HandlerFunc { return s.guard("", next) }

// operator is auth for routes whose content is sensitive even to read (tokens, configuration, history).
func (s *Server) operator(next http.HandlerFunc) http.HandlerFunc {
	return s.guard(auth.RoleOperator, next)
}

// support is for the front desk's routes (subscribers and their TVs): support, operators and admins, reading or
// changing.
func (s *Server) support(next http.HandlerFunc) http.HandlerFunc {
	return s.guard(auth.RoleSupport, next)
}

// tech is for the routes of the TVs (enable, configure, quality, who is watching): technicians, the front desk,
// operators and admins.
func (s *Server) tech(next http.HandlerFunc) http.HandlerFunc {
	return s.guard(auth.RoleTech, next)
}

// admin is for user management, MediaMTX configuration and process control, and binaries.
func (s *Server) admin(next http.HandlerFunc) http.HandlerFunc { return s.guard(auth.RoleAdmin, next) }

// reseller is for a reseller's own lines and credits; no other role passes.
func (s *Server) reseller(next http.HandlerFunc) http.HandlerFunc {
	return s.guard(auth.RoleReseller, next)
}

func (s *Server) guard(min string, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user, role, ok := s.principal(r)
		if !ok {
			time.Sleep(200 * time.Millisecond) // slows down guessing
			writeError(w, http.StatusUnauthorized, "missing or wrong credentials")
			return
		}
		need := min
		if need == "" && r.Method != http.MethodGet && r.Method != http.MethodHead {
			need = auth.RoleOperator
		}
		if role == auth.RoleReseller || min == auth.RoleReseller {
			if role != auth.RoleReseller || !auth.ResellerAllows(min, r.Method, r.URL.Path) {
				writeError(w, http.StatusForbidden, "your role cannot do this")
				return
			}
		} else if strings.HasPrefix(role, auth.CustomPrefix) {
			// A custom role: its areas decide, whatever rank the route asks of the fixed roles.
			custom, found := s.cfg.Accounts.CustomRoleOf(role)
			if !found || !auth.CustomAllows(custom, min, r.Method, r.URL.Path) {
				writeError(w, http.StatusForbidden, "your role cannot do this")
				return
			}
		} else if need != "" && !auth.Allows(role, need) {
			writeError(w, http.StatusForbidden, "your role ("+role+") cannot do this")
			return
		}
		r = r.WithContext(module.WithRole(module.WithActor(r.Context(), user), role))
		if r.Method == http.MethodGet || r.Method == http.MethodHead || s.cfg.Audit == nil {
			next(w, r)
			return
		}
		s.recorded(user, next, w, r)
	}
}

// ---- helpers ----

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

func decodeService(w http.ResponseWriter, r *http.Request) (service.Service, bool) {
	var svc service.Service
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&svc); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON: "+err.Error())
		return svc, false
	}
	return svc, true
}

func failure(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, service.ErrNotFound):
		writeError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, service.ErrExists):
		writeError(w, http.StatusConflict, err.Error())
	default:
		writeError(w, http.StatusBadRequest, err.Error())
	}
}

var nonSlug = regexp.MustCompile(`[^a-z0-9]+`)

// slug makes an id from a name: "Deportes HD" becomes "deportes-hd".
func slug(name string) string {
	s := strings.Trim(nonSlug.ReplaceAllString(strings.ToLower(name), "-"), "-")
	if len(s) > 40 {
		s = strings.Trim(s[:40], "-")
	}
	return s
}
