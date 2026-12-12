package api

import (
	"errors"
	"net/http"

	"nodo/agent/internal/preview"
	"nodo/agent/internal/service"
)

// previewStart begins (or joins) the browser preview of a running service and answers where its playlist is.
func (s *Server) previewStart(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	switch err := s.cfg.Preview.Start(r.Context(), id); {
	case err == nil:
		writeJSON(w, http.StatusOK, map[string]string{"playlist": "/api/v1/services/" + id + "/preview/index.m3u8"})
	case errors.Is(err, service.ErrNotFound):
		writeError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, service.ErrNotRunning):
		writeError(w, http.StatusConflict, err.Error())
	case errors.Is(err, preview.ErrBusy):
		writeError(w, http.StatusTooManyRequests, err.Error())
	case errors.Is(err, preview.ErrNoFFmpeg):
		writeError(w, http.StatusNotImplemented, err.Error())
	default:
		writeError(w, http.StatusBadGateway, err.Error())
	}
}

func (s *Server) previewFile(w http.ResponseWriter, r *http.Request) {
	s.cfg.Preview.ServeFile(w, r, r.PathValue("id"), r.PathValue("file"))
}

func (s *Server) previewStop(w http.ResponseWriter, r *http.Request) {
	s.cfg.Preview.Stop(r.PathValue("id"))
	w.WriteHeader(http.StatusNoContent)
}
