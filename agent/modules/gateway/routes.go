package gateway

import (
	"errors"
	"net/http"

	"nodo/agent/internal/httpx"
	"nodo/agent/internal/module"
)

// Routes adds the gateway's settings and status to the panel's API.
func (m *Module) Routes(r module.Router) {
	r.Mux.HandleFunc("GET /api/v1/gateway", r.Operator(m.getConfig))
	r.Mux.HandleFunc("PUT /api/v1/gateway", r.Admin(m.putConfig))
	r.Mux.HandleFunc("POST /api/v1/gateway/token", r.Admin(m.postToken))
	r.Mux.HandleFunc("GET /api/v1/gateway/status", r.Auth(m.getStatus))
}

// View is the settings as the panel reads them: the token only says whether there is one.
type View struct {
	Config
	HasToken  bool `json:"hasToken"`
	Listening bool `json:"listening"`
	// Plan is true when the edition has the multicast plan, so its groups can be opened.
	Plan bool `json:"plan"`
}

func (m *Module) viewOf(c Config) View {
	m.mu.Lock()
	listening := m.server != nil
	m.mu.Unlock()
	v := View{Config: c, HasToken: c.Token != "", Listening: listening, Plan: m.source != nil}
	v.Token = ""
	return v
}

func (m *Module) getConfig(w http.ResponseWriter, _ *http.Request) {
	httpx.WriteJSON(w, http.StatusOK, m.viewOf(m.config()))
}

func (m *Module) putConfig(w http.ResponseWriter, r *http.Request) {
	var c Config
	if !httpx.DecodeBodyMax(w, r, &c, 1<<16) {
		return
	}
	c, err := m.setConfig(c)
	if err != nil {
		status := http.StatusInternalServerError
		if errors.Is(err, ErrInvalid) {
			status = http.StatusBadRequest
		}
		httpx.WriteError(w, status, err.Error())
		return
	}
	httpx.WriteJSON(w, http.StatusOK, m.viewOf(c))
}

// postToken makes a new token, shown this once; the old one stops working.
func (m *Module) postToken(w http.ResponseWriter, _ *http.Request) {
	tok, err := m.rotateToken()
	if err != nil {
		httpx.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]string{"token": tok})
}

func (m *Module) getStatus(w http.ResponseWriter, _ *http.Request) {
	httpx.WriteJSON(w, http.StatusOK, m.status())
}
