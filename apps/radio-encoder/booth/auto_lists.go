package booth

import (
	"mime"
	"net/http"
	"strings"

	"nodo/radioenc/playout"
)

// listsAPI answers the saved lists' and the advertising's routes.
func listsAPI(w http.ResponseWriter, r *http.Request, p *playout.Player, fail func(error)) bool {
	lists := func(err error) {
		if err != nil {
			fail(err)
			return
		}
		writeJSON(w, map[string][]playout.ListView{"lists": p.Lists()})
	}
	download := func(name, kind string, b []byte) {
		w.Header().Set("Content-Type", kind)
		w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name}))
		_, _ = w.Write(b)
	}
	switch r.Method + " " + r.URL.Path {
	case "GET /api/lists":
		lists(nil)
	case "PUT /api/lists":
		var v struct {
			playout.List
			Queue bool `json:"queue"` // what the operator queued, instead of the paths
		}
		if !readJSON(w, r, &v) {
			return true
		}
		if v.Queue {
			v.Paths = p.QueuePaths()
		}
		_, err := p.SaveList(v.List)
		lists(err)
	case "DELETE /api/lists":
		var v struct {
			ID string `json:"id"`
		}
		if !readJSON(w, r, &v) {
			return true
		}
		lists(p.DeleteList(v.ID))
	case "POST /api/lists/import":
		var v struct {
			Path string `json:"path"`
		}
		if !readJSON(w, r, &v) {
			return true
		}
		_, err := p.ImportList(v.Path)
		lists(err)
	case "POST /api/lists/queue":
		var v struct {
			ID   string `json:"id"`
			Next bool   `json:"next"`
		}
		if !readJSON(w, r, &v) {
			return true
		}
		if err := p.QueueList(v.ID, v.Next); err != nil {
			fail(err)
			return true
		}
		writeJSON(w, p.Status())
	case "GET /api/lists/file":
		name, b, err := p.ExportList(r.URL.Query().Get("id"))
		if err != nil {
			fail(err)
			return true
		}
		download(fileName(name)+".m3u8", "audio/x-mpegurl; charset=utf-8", b)
	case "DELETE /api/auto/queue/all":
		p.ClearQueue()
		writeJSON(w, p.Status())
	case "GET /api/ads":
		writeJSON(w, p.AdsView())
	case "PUT /api/ads":
		var v playout.Ads
		if !readJSON(w, r, &v) {
			return true
		}
		if err := p.SetAds(v); err != nil {
			fail(err)
			return true
		}
		writeJSON(w, p.AdsView())
	case "POST /api/ads/play":
		var v struct {
			ID string `json:"id"`
		}
		if !readJSON(w, r, &v) {
			return true
		}
		if err := p.PlayBreak(v.ID); err != nil {
			fail(err)
			return true
		}
		writeJSON(w, p.AdsView())
	case "GET /api/ads/report", "GET /api/ads/report.csv":
		q := r.URL.Query()
		rep, err := p.Report(q.Get("from"), q.Get("to"), q.Get("advertiser"))
		if err != nil {
			fail(err)
			return true
		}
		if strings.HasSuffix(r.URL.Path, ".csv") {
			name := "cuñas"
			if a := q.Get("advertiser"); a != "" {
				name += "-" + fileName(a)
			}
			download(name+"-"+rep.From+"-"+rep.To+".csv", "text/csv; charset=utf-8", rep.CSV())
			return true
		}
		writeJSON(w, rep)
	default:
		return false
	}
	return true
}

// fileName is a name without what a file name cannot have.
func fileName(s string) string {
	return strings.Map(func(r rune) rune {
		if r < 32 || strings.ContainsRune(`\/:*?"<>|`, r) {
			return '_'
		}
		return r
	}, s)
}
