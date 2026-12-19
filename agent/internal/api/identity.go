package api

import (
	"encoding/json"
	"net/http"

	"nodo/agent/internal/configbundle"
	"nodo/agent/internal/media"
	"nodo/agent/internal/nodeinfo"
)

// The node's own name ("Hotel Centro", "Headend norte"). An administrator sets it in the panel; every panel that
// opens this Nodo shows it in the server selector and the browser tab, so two tabs on two Nodos never look alike.

type nodeIdentity struct {
	Name string `json:"name"`
}

// nodeName is the saved name, empty when none was set (or the agent keeps no files).
func (s *Server) nodeName() string { return nodeinfo.Name(s.cfg.DataDir) }

// setNodeName handles PUT /api/v1/node {"name": "..."}.
func (s *Server) setNodeName(w http.ResponseWriter, r *http.Request) {
	if s.cfg.DataDir == "" {
		writeError(w, http.StatusServiceUnavailable, "este Nodo no guarda archivos")
		return
	}
	var body nodeIdentity
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "cuerpo inválido")
		return
	}
	name, err := nodeinfo.Clean(body.Name)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	if err := nodeinfo.Save(s.cfg.DataDir, name); err != nil {
		writeError(w, http.StatusInternalServerError, "no se pudo guardar el nombre")
		return
	}
	setDetail(r, []string{"name: " + name})
	writeJSON(w, http.StatusOK, nodeIdentity{Name: name})
}

// nodeSection carries the node's name in the configuration file ("node": {"name": "..."}), so a restored or copied
// node keeps it. It is no secret: it travels with or without them.
type nodeSection struct{ s *Server }

func (n nodeSection) Key() string { return "node" }

func (n nodeSection) Export(bool) any { return nodeIdentity{Name: n.s.nodeName()} }

func (n nodeSection) Plan(raw json.RawMessage, opt configbundle.Options, sec *configbundle.Section, early, _ *[]configbundle.Step) {
	var v nodeIdentity
	if err := json.Unmarshal(raw, &v); err != nil {
		sec.Errors = append(sec.Errors, "node: "+err.Error())
		return
	}
	name, err := nodeinfo.Clean(v.Name)
	if err != nil {
		sec.Errors = append(sec.Errors, "node: "+err.Error())
		return
	}
	// Merging never blanks a name the node already has; replacing makes it equal to the file.
	if (name == "" && !opt.Replace) || name == n.s.nodeName() {
		sec.Skipped++
		return
	}
	dir := n.s.cfg.DataDir
	if dir == "" {
		sec.Warnings = append(sec.Warnings, "this node keeps no files: the name was ignored")
		return
	}
	sec.Updated++
	*early = append(*early, func() error { return nodeinfo.Save(dir, name) })
}

func (nodeSection) PrepareServices(json.RawMessage, configbundle.Options, *media.Config) {}
