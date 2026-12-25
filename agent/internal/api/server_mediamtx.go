package api

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"time"

	"nodo/agent/internal/binaries"
	"nodo/agent/internal/host"
	"nodo/agent/internal/mtxconf"
	"nodo/agent/internal/play"
	"nodo/agent/internal/supervisor"
)

// ---- MediaMTX configuration (additional file) ----

type overlayBody struct {
	Overlay string `json:"overlay"`
}

func (s *Server) mtxEnabled(w http.ResponseWriter) bool {
	if s.cfg.MediaMTX == nil {
		writeError(w, http.StatusNotFound, "MediaMTX configuration management is not enabled on this agent")
		return false
	}
	return true
}

func mtxFailure(w http.ResponseWriter, err error) {
	var invalid *mtxconf.InvalidError
	if errors.As(err, &invalid) {
		writeError(w, http.StatusUnprocessableEntity, invalid.Message)
		return
	}
	writeError(w, http.StatusInternalServerError, err.Error())
}

func (s *Server) mtxState(w http.ResponseWriter, _ *http.Request) {
	if !s.mtxEnabled(w) {
		return
	}
	st, err := s.cfg.MediaMTX.State()
	if err != nil {
		mtxFailure(w, err)
		return
	}
	writeJSON(w, http.StatusOK, st)
}

// mtxValidate checks a candidate without saving it: {ok, error} or {ok, merged} (secrets masked).
func (s *Server) mtxValidate(w http.ResponseWriter, r *http.Request) {
	if !s.mtxEnabled(w) {
		return
	}
	var body overlayBody
	if !decodeBodyMax(w, r, &body, 2<<20) {
		return
	}
	merged, err := s.cfg.MediaMTX.Preview(body.Overlay)
	var invalid *mtxconf.InvalidError
	switch {
	case errors.As(err, &invalid):
		writeJSON(w, http.StatusOK, map[string]any{"ok": false, "error": invalid.Message})
	case err != nil:
		mtxFailure(w, err)
	default:
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "merged": merged})
	}
}

// mtxApply validates and applies; an invalid configuration is answered with 422 and changes nothing.
func (s *Server) mtxApply(w http.ResponseWriter, r *http.Request) {
	if !s.mtxEnabled(w) {
		return
	}
	var body overlayBody
	if !decodeBodyMax(w, r, &body, 2<<20) {
		return
	}
	if err := s.cfg.MediaMTX.Apply(body.Overlay); err != nil {
		mtxFailure(w, err)
		return
	}
	s.mtxState(w, r)
}

func (s *Server) mtxUndo(w http.ResponseWriter, r *http.Request) {
	if !s.mtxEnabled(w) {
		return
	}
	if err := s.cfg.MediaMTX.Undo(); err != nil {
		var invalid *mtxconf.InvalidError
		if errors.As(err, &invalid) {
			mtxFailure(w, err)
		} else {
			writeError(w, http.StatusConflict, err.Error())
		}
		return
	}
	s.mtxState(w, r)
}

// mtxPath keeps a path of the MediaMTX configuration in the additional file, so a channel created or
// changed from the panel survives a restart. The body is {"conf": {...}} (not used for removal).
func (s *Server) mtxPath(op string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !s.mtxEnabled(w) {
			return
		}
		name := r.PathValue("name")
		var err error
		if op == "remove" {
			err = s.cfg.MediaMTX.RemovePath(name)
		} else {
			var body struct {
				Conf map[string]any `json:"conf"`
			}
			if !decodeBodyMax(w, r, &body, 1<<20) {
				return
			}
			if body.Conf == nil {
				writeError(w, http.StatusBadRequest, "conf is required")
				return
			}
			if _, role, _ := s.principal(r); !managesHost(role) {
				if msg := pathConfProblem(body.Conf); msg != "" {
					writeError(w, http.StatusForbidden, msg)
					return
				}
			}
			if op == "set" {
				err = s.cfg.MediaMTX.SetPath(name, body.Conf)
			} else {
				err = s.cfg.MediaMTX.PatchPath(name, body.Conf)
			}
		}
		if err != nil {
			mtxFailure(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
}

// ---- binaries and the MediaMTX process ----

func (s *Server) binEnabled(w http.ResponseWriter) bool {
	if s.cfg.Binaries == nil {
		writeError(w, http.StatusNotFound, "binary management is not enabled on this agent")
		return false
	}
	return true
}

func binFailure(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, binaries.ErrBadVersion):
		writeError(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, binaries.ErrNotFound):
		writeError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, binaries.ErrBusy), errors.Is(err, binaries.ErrInUse), errors.Is(err, supervisor.ErrNoBinary):
		writeError(w, http.StatusConflict, err.Error())
	default:
		writeError(w, http.StatusBadGateway, err.Error())
	}
}

type mediamtxBinaries struct {
	Installed []string           `json:"installed"`
	Current   string             `json:"current"`
	Process   *supervisor.Status `json:"process,omitempty"`
}

func (s *Server) binSnapshot() mediamtxBinaries {
	out := mediamtxBinaries{Installed: s.cfg.Binaries.Installed(), Current: s.cfg.Binaries.Current()}
	if out.Installed == nil {
		out.Installed = []string{}
	}
	if s.cfg.Supervisor != nil {
		st := s.cfg.Supervisor.Status()
		out.Process = &st
	}
	return out
}

func (s *Server) binList(w http.ResponseWriter, _ *http.Request) {
	if !s.binEnabled(w) {
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"mediamtx": s.binSnapshot(), "tools": binaries.Tools(s.cfg.FFmpeg)})
}

func (s *Server) binLatest(w http.ResponseWriter, r *http.Request) {
	if !s.binEnabled(w) {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	tag, err := s.cfg.Binaries.Latest(ctx)
	if err != nil {
		binFailure(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"version": tag})
}

type versionBody struct {
	Version string `json:"version"`
}

// binInstall downloads and verifies a version ("latest" or a tag). It can take a while, so it holds the
// request open; the panel shows a spinner.
func (s *Server) binInstall(w http.ResponseWriter, r *http.Request) {
	if !s.binEnabled(w) {
		return
	}
	var body versionBody
	if !decodeBody(w, r, &body) {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Minute)
	defer cancel()
	if _, err := s.cfg.Binaries.Install(ctx, body.Version); err != nil {
		binFailure(w, err)
		return
	}
	writeJSON(w, http.StatusOK, s.binSnapshot())
}

// binUse selects a version and, when MediaMTX is running under the agent, restarts it on that version.
func (s *Server) binUse(w http.ResponseWriter, r *http.Request) {
	if !s.binEnabled(w) {
		return
	}
	var body versionBody
	if !decodeBody(w, r, &body) {
		return
	}
	if err := s.cfg.Binaries.Use(body.Version); err != nil {
		binFailure(w, err)
		return
	}
	if s.cfg.Supervisor != nil && s.cfg.Supervisor.Status().Enabled {
		if err := s.cfg.Supervisor.Restart(); err != nil {
			binFailure(w, err)
			return
		}
	}
	writeJSON(w, http.StatusOK, s.binSnapshot())
}

func (s *Server) binRemove(w http.ResponseWriter, r *http.Request) {
	if !s.binEnabled(w) {
		return
	}
	if err := s.cfg.Binaries.Remove(r.PathValue("version")); err != nil {
		binFailure(w, err)
		return
	}
	writeJSON(w, http.StatusOK, s.binSnapshot())
}

func (s *Server) procEnabled(w http.ResponseWriter) bool {
	if s.cfg.Supervisor == nil {
		writeError(w, http.StatusNotFound, "running MediaMTX from the agent needs -mediamtx-conf and binary management")
		return false
	}
	return true
}

func (s *Server) procStatus(w http.ResponseWriter, r *http.Request) {
	if !s.procEnabled(w) {
		return
	}
	lines, _ := strconv.Atoi(r.URL.Query().Get("lines"))
	if lines <= 0 || lines > 500 {
		lines = 200
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": s.cfg.Supervisor.Status(), "logs": s.cfg.Supervisor.Logs(lines)})
}

func (s *Server) procAction(w http.ResponseWriter, r *http.Request) {
	if !s.procEnabled(w) {
		return
	}
	var err error
	switch r.PathValue("action") {
	case "start":
		err = s.cfg.Supervisor.Start()
	case "stop":
		s.cfg.Supervisor.Stop()
	case "restart":
		err = s.cfg.Supervisor.Restart()
	default:
		writeError(w, http.StatusNotFound, "unknown action")
		return
	}
	if err != nil {
		binFailure(w, err)
		return
	}
	s.procStatus(w, r)
}

// hostView answers with the latest sample of the machine; the monitor refreshes it in the background.
func (s *Server) hostView(w http.ResponseWriter, _ *http.Request) {
	if s.cfg.Host == nil {
		writeError(w, http.StatusNotFound, "host monitoring is not enabled on this agent")
		return
	}
	writeJSON(w, http.StatusOK, s.cfg.Host.View())
}

// hostBenchmark stresses the machine for a few seconds (CPU, disk of the data directory, UDP loopback).
// Running it next to live channels takes resources from them, so the panel asks first.
func (s *Server) hostBenchmark(w http.ResponseWriter, r *http.Request) {
	secs, _ := strconv.Atoi(r.URL.Query().Get("seconds"))
	if secs == 0 {
		secs = 9
	}
	res, err := host.Benchmark(r.Context(), s.cfg.DataDir, secs)
	switch {
	case errors.Is(err, host.ErrBenchBusy):
		writeError(w, http.StatusConflict, err.Error())
	case err != nil && r.Context().Err() == nil:
		writeError(w, http.StatusInternalServerError, err.Error())
	default:
		if res.Notes == nil {
			res.Notes = []string{}
		}
		writeJSON(w, http.StatusOK, res)
	}
}

// hostTune applies the one-click fix of a recommendation (CPU governor, rp_filter, UDP buffers) and remembers it so the
// agent applies it again at every start.
func (s *Server) hostTune(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !host.Tunable(id) {
		writeError(w, http.StatusNotFound, "that recommendation has no automatic fix")
		return
	}
	n, err := host.Tune("/", s.cfg.DataDir, id)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"id": id, "changed": n})
}

// ---- HTTP play ----

func (s *Server) playConfig(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, s.cfg.PlayStore.Get())
}

// playSetConfig validates and applies the access configuration; an invalid one is answered with 422 and changes nothing.
func (s *Server) playSetConfig(w http.ResponseWriter, r *http.Request) {
	var c play.Config
	if !decodeBodyMax(w, r, &c, 1<<20) {
		return
	}
	saved, err := s.cfg.PlayStore.Set(c)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

func (s *Server) playClients(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, s.cfg.Play.Clients())
}
