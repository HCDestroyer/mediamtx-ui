package api

import (
	"io"
	"net/http"

	"nodo/agent/internal/astra"
	"nodo/agent/internal/softcam"
)

// importAstraConfig brings the receivers (dvb_tune) and card servers (softcam) of an Astra JSON export. Existing
// ids are never overwritten. With dryRun=1 nothing is saved. Passwords and keys are never part of the answer.
func (s *Server) importAstraConfig(w http.ResponseWriter, r *http.Request) {
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 16<<20))
	if err != nil {
		writeError(w, http.StatusBadRequest, "could not read the file: "+err.Error())
		return
	}
	dry := r.URL.Query().Get("dryRun") == "1"
	recv, err := astra.ConvertReceivers(data)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	cards, err := astra.ConvertSoftcams(data)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if recv == nil {
		recv = []astra.ReceiverItem{}
	}
	if cards == nil {
		cards = []astra.CardItem{}
	}
	createdR, createdC := 0, 0
	for i := range recv {
		it := &recv[i]
		if it.Status != astra.StatusOK {
			continue
		}
		if s.cfg.DVB == nil {
			it.Status, it.Error = astra.StatusError, "this agent has no satellite support"
			continue
		}
		if s.cfg.DVB.Has(it.Adapter.ID) {
			it.Status = astra.StatusSkipped
			it.Warnings = append(it.Warnings, "a receiver with this id already exists")
			continue
		}
		if dry {
			continue
		}
		if _, err := s.cfg.DVB.Create(*it.Adapter); err != nil {
			it.Status, it.Error = astra.StatusError, err.Error()
			continue
		}
		createdR++
	}
	// Card servers: keep the saved ones (their secrets stay, since an empty password keeps the saved one) and add the new.
	var keep []softcam.Setting
	have := map[string]bool{}
	if s.cfg.Softcam != nil {
		for _, p := range s.cfg.Softcam.Store.Public() {
			keep = append(keep, softcam.Setting{ID: p.ID, Name: p.Name, Host: p.Host, Port: p.Port, User: p.User})
			have[p.ID] = true
		}
	}
	var add []int
	for i := range cards {
		it := &cards[i]
		if it.Status != astra.StatusOK {
			continue
		}
		if s.cfg.Softcam == nil {
			it.Status, it.Error = astra.StatusError, "this agent has no softcam support"
			continue
		}
		if have[it.Setting.ID] {
			it.Status = astra.StatusSkipped
			it.Warnings = append(it.Warnings, "a server with this id already exists")
			continue
		}
		add = append(add, i)
	}
	if len(add) > 0 {
		next := keep
		for _, i := range add {
			next = append(next, *cards[i].Setting)
		}
		if err := s.cfg.Softcam.Store.Validate(next); err != nil {
			for _, i := range add {
				cards[i].Status, cards[i].Error = astra.StatusError, err.Error()
			}
		} else if !dry {
			if err := s.cfg.Softcam.Store.Replace(next); err != nil {
				for _, i := range add {
					cards[i].Status, cards[i].Error = astra.StatusError, err.Error()
				}
			} else {
				createdC = len(add)
				s.cfg.Softcam.Apply(nil)
			}
		}
	}
	for i := range cards {
		if st := cards[i].Setting; st != nil {
			cards[i].Public = &softcam.Public{ID: st.ID, Name: st.Name, Host: st.Host, Port: st.Port, User: st.User,
				HasPassword: st.Password != "", HasKey: st.Key != ""}
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"dryRun": dry, "receiversCreated": createdR, "serversCreated": createdC,
		"receivers": recv, "servers": cards})
}
