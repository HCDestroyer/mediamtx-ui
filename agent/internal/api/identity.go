package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"nodo/agent/internal/configbundle"
	"nodo/agent/internal/media"
)

// The node's own name ("Hotel Centro", "Headend norte"). An administrator sets it in the panel; every panel that
// opens this Nodo shows it in the server selector and the browser tab, so two tabs on two Nodos never look alike.

const (
	nodeFile    = "node.json"
	maxNodeName = 60
)

type nodeIdentity struct {
	Name string `json:"name"`
}

var nodeMu sync.Mutex

func (s *Server) nodePath() string {
	if s.cfg.DataDir == "" {
		return ""
	}
	return filepath.Join(s.cfg.DataDir, nodeFile)
}

// nodeName is the saved name, empty when none was set (or the agent keeps no files).
func (s *Server) nodeName() string {
	p := s.nodePath()
	if p == "" {
		return ""
	}
	nodeMu.Lock()
	defer nodeMu.Unlock()
	b, err := os.ReadFile(p)
	if err != nil {
		return ""
	}
	var v nodeIdentity
	if json.Unmarshal(b, &v) != nil {
		return ""
	}
	return v.Name
}

// cleanNodeName trims the name and folds runs of blanks into one space; it refuses control characters and names
// longer than maxNodeName characters. An empty name clears it.
func cleanNodeName(raw string) (string, error) {
	if !utf8.ValidString(raw) {
		return "", errors.New("el nombre no es texto válido")
	}
	for _, r := range raw {
		if unicode.IsControl(r) && !unicode.IsSpace(r) {
			return "", errors.New("el nombre tiene caracteres no permitidos")
		}
	}
	name := strings.Join(strings.Fields(raw), " ")
	if utf8.RuneCountInString(name) > maxNodeName {
		return "", errors.New("el nombre admite hasta 60 caracteres")
	}
	return name, nil
}

// setNodeName handles PUT /api/v1/node {"name": "..."}.
func (s *Server) setNodeName(w http.ResponseWriter, r *http.Request) {
	p := s.nodePath()
	if p == "" {
		writeError(w, http.StatusServiceUnavailable, "este Nodo no guarda archivos")
		return
	}
	var body nodeIdentity
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "cuerpo inválido")
		return
	}
	name, err := cleanNodeName(body.Name)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	b, _ := json.Marshal(nodeIdentity{Name: name})
	nodeMu.Lock()
	err = writeNodeFile(p, b)
	nodeMu.Unlock()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "no se pudo guardar el nombre")
		return
	}
	setDetail(r, []string{"name: " + name})
	writeJSON(w, http.StatusOK, nodeIdentity{Name: name})
}

func writeNodeFile(path string, data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".node-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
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
	name, err := cleanNodeName(v.Name)
	if err != nil {
		sec.Errors = append(sec.Errors, "node: "+err.Error())
		return
	}
	// Merging never blanks a name the node already has; replacing makes it equal to the file.
	if name == "" && !opt.Replace {
		sec.Skipped++
		return
	}
	if name == n.s.nodeName() {
		sec.Skipped++
		return
	}
	p := n.s.nodePath()
	if p == "" {
		sec.Warnings = append(sec.Warnings, "this node keeps no files: the name was ignored")
		return
	}
	sec.Updated++
	b, _ := json.Marshal(nodeIdentity{Name: name})
	*early = append(*early, func() error {
		nodeMu.Lock()
		defer nodeMu.Unlock()
		return writeNodeFile(p, b)
	})
}

func (nodeSection) PrepareServices(json.RawMessage, configbundle.Options, *media.Config) {}
