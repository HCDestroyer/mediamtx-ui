package api

import (
	"io"
	"net/http"

	"nodo/agent/internal/module"
)

// importAstraConfig brings what the modules take from an Astra JSON export: receivers (dvb_tune) with the dvb module,
// card servers (softcam) with the descramble module. Existing ids are never overwritten. With dryRun=1 nothing is
// saved. Passwords and keys are never part of the answer. Each module answers under its key ("receivers",
// "servers") with the number created under <key>Created; an edition without the module answers an empty list.
func (s *Server) importAstraConfig(w http.ResponseWriter, r *http.Request) {
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 16<<20))
	if err != nil {
		writeError(w, http.StatusBadRequest, "could not read the file: "+err.Error())
		return
	}
	dry := r.URL.Query().Get("dryRun") == "1"
	out := map[string]any{"dryRun": dry, "receivers": []any{}, "receiversCreated": 0, "servers": []any{}, "serversCreated": 0}
	for _, m := range s.cfg.Modules {
		im, ok := m.(module.AstraImporter)
		if !ok {
			continue
		}
		created, items, err := im.ImportAstraConfig(data, dry)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		out[im.AstraKey()] = items
		out[im.AstraKey()+"Created"] = created
	}
	writeJSON(w, http.StatusOK, out)
}
