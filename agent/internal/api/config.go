package api

import (
	"encoding/json"
	"io"
	"net/http"
	"time"

	"nodo/agent/internal/audit"
	"nodo/agent/internal/configbundle"
)

const maxConfigImport = 32 << 20

func (s *Server) node() configbundle.Node {
	n := configbundle.Node{Services: s.mgr, Play: s.cfg.PlayStore, Accounts: s.cfg.Accounts, Version: s.cfg.Info.Version}
	n.Extensions = append(n.Extensions, nodeSection{s})
	for _, m := range s.cfg.Modules {
		if e, ok := m.(configbundle.Extension); ok {
			n.Extensions = append(n.Extensions, e)
		}
	}
	return n
}

// configExport sends the whole configuration as a file. Secrets are included unless secrets=0: the file then
// restores the same logins, passwords and tokens on another node. The export is written to the history (who, with or
// without secrets), never the values.
func (s *Server) configExport(w http.ResponseWriter, r *http.Request) {
	secrets := r.URL.Query().Get("secrets") != "0"
	if secrets && !s.confirmed(w, r) {
		return
	}
	user, _, _ := s.principal(r)
	n := s.node()
	if user != "api-token" {
		n.Actor = user
	}
	doc := n.Export(secrets)
	if s.cfg.Audit != nil {
		msg, level := "configuration exported without secrets", "info"
		if secrets {
			msg, level = "configuration exported WITH passwords and secrets", "warn"
		}
		s.cfg.Audit.Add(audit.Entry{Kind: audit.KindChange, Level: level, Actor: user, IP: clientKey(r), Action: "config.export", Message: msg})
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Disposition", `attachment; filename="nodo-config-`+time.Now().UTC().Format("2006-01-02")+`.json"`)
	writeJSON(w, http.StatusOK, doc)
}

// configImport applies a configuration file. dryRun=1 only reports. mode=replace makes the node equal to the file's
// sections and needs confirm=1.
func (s *Server) configImport(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	opt := configbundle.Options{DryRun: q.Get("dryRun") == "1"}
	switch q.Get("mode") {
	case "", "merge":
	case "replace":
		opt.Replace = true
	default:
		writeError(w, http.StatusBadRequest, "mode must be merge or replace")
		return
	}
	if opt.Replace && !opt.DryRun && q.Get("confirm") != "1" {
		writeError(w, http.StatusBadRequest, "replacing the configuration needs confirm=1")
		return
	}
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxConfigImport))
	if err != nil {
		writeError(w, http.StatusBadRequest, "could not read the file: "+err.Error())
		return
	}
	var doc configbundle.Document
	if err := json.Unmarshal(data, &doc); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON: "+err.Error())
		return
	}
	if err := doc.Check(); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	// Accounts in the file (or the lack of them, when replacing) decide who runs this node.
	if !opt.DryRun && (opt.Replace || doc.HasAccounts()) && !s.confirmed(w, r) {
		return
	}
	user, _, _ := s.principal(r)
	if user == "api-token" {
		user = ""
	}
	opt.Actor = user
	setDetail(r, []string{"mode=" + q.Get("mode"), "dryRun=" + q.Get("dryRun")})
	rep := s.node().Import(doc, opt)
	status := http.StatusOK
	if len(rep.Errors) > 0 {
		status = http.StatusUnprocessableEntity
	}
	for _, sec := range rep.Sections {
		if len(sec.Errors) > 0 {
			status = http.StatusUnprocessableEntity
		}
	}
	writeJSON(w, status, rep)
}
