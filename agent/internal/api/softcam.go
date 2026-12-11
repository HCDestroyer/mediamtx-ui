package api

import (
	"net/http"

	"nodo/agent/internal/softcam"
)

// SoftcamBackend ties the saved card servers to the connections the services use.
type SoftcamBackend struct {
	Store  *softcam.Store
	Holder *softcam.Holder
}

// Apply connects to the saved servers (replacing the previous connections).
func (b *SoftcamBackend) Apply(log interface{ Info(string, ...any) }) {
	servers := b.Store.Servers()
	if len(servers) == 0 {
		b.Holder.Set(nil)
		return
	}
	b.Holder.Set(softcam.NewPool(servers, nil))
}

type softcamView struct {
	Servers []softcam.Public `json:"servers"`
	Status  []softcam.Status `json:"status"`
}

func (s *Server) softcamView() softcamView {
	b := s.cfg.Softcam
	v := softcamView{Servers: b.Store.Public(), Status: b.Holder.Status()}
	if v.Status == nil {
		v.Status = []softcam.Status{}
	}
	return v
}

// softcamGet never returns passwords or keys.
func (s *Server) softcamGet(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, s.softcamView())
}

// softcamPut replaces the list of servers. A password or key left empty keeps the saved one.
func (s *Server) softcamPut(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Servers []softcam.Setting `json:"servers"`
	}
	if !decodeBodyMax(w, r, &body, 1<<16) {
		return
	}
	if err := s.cfg.Softcam.Store.Replace(body.Servers); err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	s.cfg.Softcam.Apply(nil)
	writeJSON(w, http.StatusOK, s.softcamView())
}
