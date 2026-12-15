package api

import (
	"errors"
	"net/http"

	"nodo/agent/internal/tunnel"
)

// Túneles: WireGuard between this node and remote sites. Administrators only: it changes the host's network (one
// interface owned by Nodo, nodo-wg, and the routes on it) and the answers hold keys and join codes.

func (s *Server) tunnelRoutes() {
	s.mux.HandleFunc("GET /api/v1/tunnels", s.admin(s.tunnelStatus))
	s.mux.HandleFunc("DELETE /api/v1/tunnels", s.admin(s.tunnelDisable))
	s.mux.HandleFunc("POST /api/v1/tunnels/server", s.admin(s.tunnelServer))
	s.mux.HandleFunc("POST /api/v1/tunnels/sites", s.admin(s.tunnelAddSite))
	s.mux.HandleFunc("POST /api/v1/tunnels/sites/{id}/regenerate", s.admin(s.tunnelRegenerate))
	s.mux.HandleFunc("DELETE /api/v1/tunnels/sites/{id}", s.admin(s.tunnelRemoveSite))
	s.mux.HandleFunc("POST /api/v1/tunnels/join", s.admin(s.tunnelJoin))
	s.mux.HandleFunc("PUT /api/v1/tunnels/client/networks", s.admin(s.tunnelAnnounce))
	s.mux.HandleFunc("GET /api/v1/tunnels/local-networks", s.admin(s.tunnelLocal))
	s.mux.HandleFunc("GET /api/v1/tunnels/metrics", s.admin(s.tunnelMetrics))
}

// tunnelMetrics is the consumption history (CPU, memory, network) of this server and of every site.
func (s *Server) tunnelMetrics(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, s.cfg.Tunnels.Metrics())
}

func tunnelFailure(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, tunnel.ErrInvalid), errors.Is(err, tunnel.ErrMode):
		writeError(w, http.StatusUnprocessableEntity, err.Error())
	case errors.Is(err, tunnel.ErrNotFound):
		writeError(w, http.StatusNotFound, err.Error())
	default:
		writeError(w, http.StatusInternalServerError, err.Error())
	}
}

func (s *Server) tunnelStatus(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, s.cfg.Tunnels.Status())
}

func (s *Server) tunnelDisable(w http.ResponseWriter, _ *http.Request) {
	if err := s.cfg.Tunnels.Disable(); err != nil {
		tunnelFailure(w, err)
		return
	}
	writeJSON(w, http.StatusOK, s.cfg.Tunnels.Status())
}

// tunnelServer turns the server on (an empty body chooses everything) or changes its settings.
func (s *Server) tunnelServer(w http.ResponseWriter, r *http.Request) {
	var in tunnel.ServerSettings
	if r.ContentLength != 0 && !decodeBodyMax(w, r, &in, 1<<14) {
		return
	}
	if err := s.cfg.Tunnels.EnableServer(in); err != nil {
		tunnelFailure(w, err)
		return
	}
	writeJSON(w, http.StatusOK, s.cfg.Tunnels.Status())
}

type siteCreated struct {
	Site   tunnel.Site         `json:"site"`
	Config tunnel.RemoteConfig `json:"config"`
}

func (s *Server) tunnelAddSite(w http.ResponseWriter, r *http.Request) {
	var in tunnel.SiteInput
	if !decodeBodyMax(w, r, &in, 1<<14) {
		return
	}
	site, rc, err := s.cfg.Tunnels.AddSite(in)
	if err != nil {
		tunnelFailure(w, err)
		return
	}
	site.TokenHash = ""
	writeJSON(w, http.StatusCreated, siteCreated{Site: site, Config: rc})
}

func (s *Server) tunnelRegenerate(w http.ResponseWriter, r *http.Request) {
	rc, err := s.cfg.Tunnels.RegenerateSite(r.PathValue("id"))
	if err != nil {
		tunnelFailure(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]tunnel.RemoteConfig{"config": rc})
}

func (s *Server) tunnelRemoveSite(w http.ResponseWriter, r *http.Request) {
	if err := s.cfg.Tunnels.RemoveSite(r.PathValue("id")); err != nil {
		tunnelFailure(w, err)
		return
	}
	writeJSON(w, http.StatusOK, s.cfg.Tunnels.Status())
}

func (s *Server) tunnelJoin(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Code     string    `json:"code"`
		Networks *[]string `json:"networks,omitempty"` // nil: this host's LAN subnets
	}
	if !decodeBodyMax(w, r, &in, 1<<14) {
		return
	}
	if err := s.cfg.Tunnels.Join(in.Code, in.Networks); err != nil {
		tunnelFailure(w, err)
		return
	}
	writeJSON(w, http.StatusOK, s.cfg.Tunnels.Status())
}

func (s *Server) tunnelAnnounce(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Networks *[]string `json:"networks"`
	}
	if !decodeBodyMax(w, r, &in, 1<<14) {
		return
	}
	if err := s.cfg.Tunnels.SetAnnounce(in.Networks); err != nil {
		tunnelFailure(w, err)
		return
	}
	writeJSON(w, http.StatusOK, s.cfg.Tunnels.Status())
}

func (s *Server) tunnelLocal(w http.ResponseWriter, _ *http.Request) {
	nets, err := s.cfg.Tunnels.LocalNetworks()
	if err != nil {
		tunnelFailure(w, err)
		return
	}
	if nets == nil {
		nets = []string{}
	}
	writeJSON(w, http.StatusOK, map[string][]string{"networks": nets})
}
