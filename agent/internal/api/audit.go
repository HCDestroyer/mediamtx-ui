package api

import (
	"context"
	"encoding/json"
	"net/http"
	"reflect"
	"sort"
	"strconv"
	"strings"

	"nodo/agent/internal/audit"
)

type detailKey struct{}

type extra struct {
	service string
	detail  []string
}

// setDetail lets a handler attach the changed fields to the entry the middleware writes.
func setDetail(r *http.Request, d []string) {
	if p, ok := r.Context().Value(detailKey{}).(*extra); ok {
		p.detail = d
	}
}

// setService names the service of a request whose path does not carry it (creation).
func setService(r *http.Request, id string) {
	if p, ok := r.Context().Value(detailKey{}).(*extra); ok {
		p.service = id
	}
}

type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) WriteHeader(code int) {
	if w.status == 0 {
		w.status = code
	}
	w.ResponseWriter.WriteHeader(code)
}

func (w *statusWriter) Write(b []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	return w.ResponseWriter.Write(b)
}

func (w *statusWriter) Flush() {
	if f, ok := w.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

// recorded runs a mutating request and writes it to the history with who did it and whether it worked.
func (s *Server) recorded(user string, next http.HandlerFunc, w http.ResponseWriter, r *http.Request) {
	ex := &extra{}
	r = r.WithContext(context.WithValue(r.Context(), detailKey{}, ex))
	sw := &statusWriter{ResponseWriter: w}
	next(sw, r)
	if sw.status == 0 {
		sw.status = http.StatusOK
	}
	action, svc, msg := describe(r.Method, r.URL.Path)
	if action == "" {
		return
	}
	if svc == "" {
		svc = ex.service
	}
	e := audit.Entry{Kind: audit.KindChange, Actor: user, IP: clientKey(r), Service: svc, Action: action, Message: msg, Detail: ex.detail,
		Target: auditTarget(r.URL.Path)}
	if sw.status >= 400 {
		e.Level = "warn"
		e.Message += " (failed: HTTP " + strconv.Itoa(sw.status) + ")"
		e.Action += ".failed"
	}
	s.cfg.Audit.Add(e)
}

// auditTarget is the IPTV item a change is about: the id or user after the collection in the path (the line's id for
// a reseller's own lines). Other areas name their item in the service field or the message.
func auditTarget(path string) string {
	parts := strings.Split(strings.Trim(strings.TrimPrefix(path, "/api/v1/"), "/"), "/")
	if len(parts) < 3 || parts[0] != "iptv" {
		return ""
	}
	rest := parts[1:]
	if rest[0] == "reseller" {
		if len(rest) >= 3 && rest[1] == "lines" {
			return rest[2]
		}
		return ""
	}
	switch rest[0] {
	case "subscribers", "packages", "bouquets", "categories", "channels", "devices", "sites", "logos", "messages", "sessions", "resellers":
		if rest[1] != "import" && rest[1] != "auto" {
			return rest[1]
		}
	}
	return ""
}

// describe turns a mutating request into an action code, the service it concerns and a readable line.
// Passwords and the like never reach it: only the method and path are used.
func describe(method, path string) (action, service, msg string) {
	p := strings.Trim(strings.TrimPrefix(path, "/api/v1/"), "/")
	parts := strings.Split(p, "/")
	switch {
	case p == "services" && method == http.MethodPost:
		return "service.create", "", "service created"
	case p == "services/import/astra":
		return "service.import", "", "Astra import"
	case p == "import/astra-config":
		return "config.import", "", "Astra receivers and card servers import"
	case p == "config/import":
		return "config.restore", "", "node configuration imported from a file"
	case parts[0] == "services" && len(parts) >= 2:
		id := parts[1]
		switch {
		case len(parts) == 2 && method == http.MethodPut:
			return "service.update", id, "service edited"
		case len(parts) == 2 && method == http.MethodDelete:
			return "service.delete", id, "service deleted"
		case len(parts) == 3 && parts[2] == "enable":
			return "service.enable", id, "service enabled"
		case len(parts) == 3 && parts[2] == "disable":
			return "service.disable", id, "service disabled"
		case len(parts) == 3 && parts[2] == "switch":
			return "service.switch", id, "input switched by hand"
		case len(parts) == 3 && parts[2] == "release":
			return "service.release", id, "manual input choice released"
		}
	case parts[0] == "multicast":
		switch {
		case len(parts) == 1 && method == http.MethodPut:
			return "multicast.config", "", "multicast plan saved"
		case len(parts) == 3 && parts[1] == "channels":
			return "multicast.channel", parts[2], "multicast output of a channel changed"
		case len(parts) == 2 && parts[1] == "all":
			return "multicast.all", "", "multicast output turned on or off for every channel"
		}
	case parts[0] == "gateway":
		switch {
		case len(parts) == 1 && method == http.MethodPut:
			return "gateway.config", "", "udpxy gateway settings saved"
		case len(parts) == 2 && parts[1] == "token":
			return "gateway.token", "", "new udpxy gateway token"
		}
	case parts[0] == "restream":
		return describeRestream(method, parts[1:])
	case parts[0] == "slate":
		switch {
		case len(parts) == 1 && method == http.MethodPut:
			return "slate.config", "", "replacement picture settings saved"
		case len(parts) == 2 && parts[1] == "images" && method == http.MethodPost:
			return "slate.image.add", "", "replacement picture uploaded"
		case len(parts) == 3 && parts[1] == "images" && method == http.MethodDelete:
			return "slate.image.delete", "", "replacement picture " + parts[2] + " deleted"
		}
	case parts[0] == "videos":
		switch {
		case len(parts) == 1:
			return "video.add", "", "video uploaded to play in a loop"
		case len(parts) == 2:
			return "video.delete", "", "video " + parts[1] + " deleted"
		}
		return "", "", "" // its pieces: one line for the video is enough
	case parts[0] == "host" && len(parts) == 3 && parts[1] == "tune":
		return "host.tune", "", "system tuning applied: " + parts[2]
	case parts[0] == "auth" && len(parts) >= 2 && parts[1] == "roles":
		switch {
		case len(parts) == 2 && method == http.MethodPost:
			return "roles.create", "", "custom role created"
		case len(parts) == 3 && method == http.MethodPut:
			return "roles.update", "", "custom role " + parts[2] + " changed"
		case len(parts) == 3 && method == http.MethodDelete:
			return "roles.delete", "", "custom role " + parts[2] + " deleted"
		}
	case parts[0] == "mediamtx" && len(parts) >= 2:
		switch parts[1] {
		case "config":
			return "mediamtx.apply", "", "MediaMTX configuration applied"
		case "validate":
			return "", "", ""
		case "undo":
			return "mediamtx.undo", "", "MediaMTX configuration reverted"
		case "paths":
			name := strings.Join(parts[2:], "/")
			return "mediamtx.path." + map[string]string{"PUT": "set", "PATCH": "patch", "DELETE": "remove"}[method], "", "MediaMTX path " + name
		case "process":
			return "mediamtx.process", "", "MediaMTX " + parts[len(parts)-1]
		}
	case p == "node":
		return "node.rename", "", "Node name changed"
	case parts[0] == "binaries":
		return "binaries." + strings.ToLower(method), "", "MediaMTX versions: " + strings.Join(parts[1:], "/")
	case parts[0] == "play" && len(parts) >= 2 && parts[1] == "config":
		return "play.config", "", "HTTP Play settings saved"
	case parts[0] == "tunnels":
		switch {
		case len(parts) == 1:
			return "tunnel.disable", "", "WireGuard tunnels turned off"
		case parts[1] == "server":
			return "tunnel.server", "", "tunnel server turned on or changed"
		case parts[1] == "sites" && len(parts) == 2:
			return "tunnel.site.create", "", "tunnel site added"
		case parts[1] == "sites" && len(parts) == 4:
			return "tunnel.site.regenerate", "", "tunnel site " + parts[2] + ": new key"
		case parts[1] == "sites" && len(parts) == 3:
			return "tunnel.site.delete", "", "tunnel site " + parts[2] + " deleted"
		case parts[1] == "join":
			return "tunnel.join", "", "joined a tunnel server"
		case parts[1] == "client":
			return "tunnel.client", "", "networks offered to the tunnel server changed"
		}
	case parts[0] == "softcam":
		return "softcam.config", "", "softcam servers saved"
	case parts[0] == "dvb":
		return "dvb." + strings.ToLower(method), "", "satellite adapter: " + strings.Join(parts[1:], "/")
	case parts[0] == "iptv" && len(parts) >= 2:
		return describeIPTV(method, parts[1:])
	case parts[0] == "landing" && len(parts) >= 2:
		return describeLanding(method, parts[1:])
	case parts[0] == "auth" && len(parts) == 2 && parts[1] == "password":
		return "auth.password", "", "password changed"
	case parts[0] == "auth" && len(parts) >= 2 && parts[1] == "users":
		switch {
		case len(parts) == 2:
			return "users.create", "", "user created"
		case len(parts) == 3 && method == http.MethodPut:
			return "users.update", "", "user " + parts[2] + " changed"
		case len(parts) == 3 && method == http.MethodDelete:
			return "users.delete", "", "user " + parts[2] + " deleted"
		case len(parts) == 4 && parts[3] == "password":
			return "users.password", "", "password of " + parts[2] + " reset"
		case len(parts) == 5 && parts[3] == "2fa":
			return "users.2fa.reset", "", "two-factor of " + parts[2] + " reset"
		}
	}
	return "", "", ""
}

// describeRestream names what is done to the broadcasts and their destinations. Looking at a channel changes nothing.
func describeRestream(method string, parts []string) (action, service, msg string) {
	verb := map[string]string{http.MethodPost: "create", http.MethodPut: "update", http.MethodDelete: "delete"}[method]
	switch {
	case len(parts) == 0 || verb == "":
	case parts[0] == "destinations" && len(parts) == 3 && parts[2] == "people":
		return "restream.destination.share", "", "who may use a restream destination changed"
	case parts[0] == "destinations" && len(parts) <= 2:
		return "restream.destination." + verb, "", "restream destination " + verb + "d"
	case parts[0] == "broadcasts" && len(parts) <= 2:
		return "restream.broadcast." + verb, "", "restream broadcast " + verb + "d"
	case parts[0] == "broadcasts" && len(parts) == 3 && parts[2] == "start":
		return "restream.start", "", "restream broadcast started"
	case parts[0] == "broadcasts" && len(parts) == 3 && parts[2] == "stop":
		return "restream.stop", "", "restream broadcast stopped"
	case parts[0] == "broadcasts" && len(parts) == 4 && parts[2] == "targets":
		return "restream.target", "", "restream destination turned on or off"
	case parts[0] == "apps":
		return "restream.apps", "", "restream platform applications changed"
	case parts[0] == "accounts" && method == http.MethodDelete:
		return "restream.account.delete", "", "restream account disconnected"
	case parts[0] == "accounts" || parts[0] == "connect":
		return "restream.account.connect", "", "restream account connected"
	}
	return "", "", ""
}

// changedFields lists the top-level fields that differ, so a history line says what an edit touched.
func changedFields(before, after any) []string {
	a, b := toMap(before), toMap(after)
	var out []string
	for k, v := range b {
		if !reflect.DeepEqual(a[k], v) {
			out = append(out, k)
		}
	}
	for k := range a {
		if _, ok := b[k]; !ok {
			out = append(out, k)
		}
	}
	sort.Strings(out)
	return out
}

func toMap(v any) map[string]any {
	raw, _ := json.Marshal(v)
	m := map[string]any{}
	_ = json.Unmarshal(raw, &m)
	return m
}

func (s *Server) auditList(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	lim, _ := strconv.Atoi(q.Get("limit"))
	before, _ := strconv.ParseInt(q.Get("before"), 10, 64)
	writeJSON(w, http.StatusOK, map[string]any{"entries": s.cfg.Audit.List(audit.Query{
		Service: q.Get("service"), Kind: q.Get("kind"), Level: q.Get("level"), Search: q.Get("q"), Before: before, Limit: lim,
	})})
}

// describeReseller names what the operator does to a reseller (resellers/...) and what a reseller does to its own
// lines (reseller/...). The line's id goes in the message, never in the action code.
func describeReseller(method string, parts []string) (action, service, msg string) {
	if parts[0] == "resellers" && len(parts) >= 2 {
		who := parts[1]
		switch {
		case len(parts) == 2 && method == http.MethodPut:
			return "iptv.reseller.save", "", "reseller " + who + " saved"
		case len(parts) == 2 && method == http.MethodDelete:
			return "iptv.reseller.delete", "", "reseller " + who + " removed"
		case len(parts) == 3 && parts[2] == "credits":
			return "iptv.reseller.credits", "", "credits of reseller " + who + " changed"
		}
		return "", "", ""
	}
	switch {
	case len(parts) == 2 && parts[1] == "lines" && method == http.MethodPost:
		return "iptv.reseller.sale", "", "line sold by a reseller"
	case len(parts) == 2 && parts[1] == "trials" && method == http.MethodPost:
		return "iptv.reseller.trial", "", "24-hour trial line opened by a reseller"
	case len(parts) == 3 && parts[1] == "lines" && method == http.MethodPut:
		return "iptv.reseller.line_edit", "", "reseller line " + parts[2] + " changed"
	case len(parts) == 3 && parts[1] == "lines" && method == http.MethodDelete:
		return "iptv.reseller.line_delete", "", "reseller line " + parts[2] + " deleted"
	case len(parts) == 4 && parts[1] == "lines" && parts[3] == "extend":
		return "iptv.reseller.extend", "", "reseller line " + parts[2] + " renewed"
	case len(parts) == 4 && parts[1] == "lines" && parts[3] == "password":
		return "iptv.reseller.line_password", "", "user or password of reseller line " + parts[2] + " changed (***)"
	case len(parts) == 4 && parts[1] == "lines" && parts[3] == "screens" && method == http.MethodPost:
		return "iptv.reseller.screen_add", "", "screen activated on reseller line " + parts[2]
	case len(parts) == 5 && parts[1] == "lines" && parts[3] == "screens" && method == http.MethodDelete:
		return "iptv.reseller.screen_remove", "", "screen " + parts[4] + " removed from reseller line " + parts[2]
	}
	return "", "", ""
}

// describeIPTV names a change made in the IPTV pages. Passwords never reach the history: only that one changed.
func describeIPTV(method string, parts []string) (action, service, msg string) {
	what := map[string]string{"subscribers": "subscriber", "packages": "package", "bouquets": "channel group", "categories": "category",
		"channels": "channel", "devices": "device", "sites": "site", "config": "IPTV settings", "site-key": "site key", "radios": "radio station"}
	verb := map[string]string{http.MethodPost: "created", http.MethodPut: "changed", http.MethodPatch: "changed", http.MethodDelete: "deleted"}[method]
	noun := what[parts[0]]
	if noun == "" {
		noun = parts[0]
	}
	id := ""
	if len(parts) >= 2 {
		id = " " + parts[1]
	}
	switch {
	case parts[0] == "subscribers" && len(parts) == 3 && parts[2] == "password":
		return "iptv.subscriber.password", "", "password of subscriber" + id + " changed (***)"
	case parts[0] == "subscribers" && len(parts) == 3 && parts[2] == "argos-password":
		return "iptv.subscriber.argos_password", "", "new password of subscriber" + id + " asked to Argos"
	case parts[0] == "subscribers" && len(parts) == 3 && parts[2] == "link":
		return "iptv.subscriber.link", "", "subscriber" + id + " linked to Argos"
	case parts[0] == "subscribers" && len(parts) == 3 && parts[2] == "owner":
		return "iptv.subscriber.hand_over", "", "subscriber" + id + " handed to a reseller or back to the operator"
	case parts[0] == "resellers" || parts[0] == "reseller":
		return describeReseller(method, parts)
	case parts[0] == "argos" && len(parts) >= 2:
		return "iptv.argos." + parts[1], "", "Argos: " + strings.Join(parts[1:], " ")
	case parts[0] == "catalog":
		return "", "", "" // the module writes its own entry, with what changed (a dry run changes nothing)
	case parts[0] == "import" || (len(parts) == 2 && parts[1] == "import"):
		return "iptv." + parts[0] + ".import", "", "IPTV import: " + strings.Join(parts, " ")
	case len(parts) >= 3:
		return "iptv." + strings.ReplaceAll(parts[0], "-", "_") + "." + parts[2], "", noun + id + ": " + strings.Join(parts[2:], " ")
	case verb == "":
		return "", "", ""
	}
	if len(parts) == 1 && method == http.MethodPost {
		return "iptv." + strings.ReplaceAll(parts[0], "-", "_") + ".create", "", noun + " created"
	}
	return "iptv." + strings.ReplaceAll(parts[0], "-", "_") + "." + strings.ToLower(method), "", noun + id + " " + verb
}

// describeLanding names a change made in the «Sitio web» pages (module landing).
func describeLanding(method string, parts []string) (action, service, msg string) {
	id := ""
	if len(parts) >= 2 {
		id = " " + parts[1]
	}
	switch {
	case len(parts) == 1 && method == http.MethodPut && (parts[0] == "content" || parts[0] == "plans" || parts[0] == "settings" || parts[0] == "downloads"):
		return "landing." + parts[0], "", "website " + parts[0] + " saved"
	case len(parts) == 3 && parts[0] == "downloads" && parts[2] == "files":
		return "landing.release.upload", "", "website download" + id + ": new version uploaded"
	case len(parts) == 4 && parts[0] == "downloads" && parts[2] == "files":
		return "landing.release.delete", "", "website download" + id + ": version " + parts[3] + " deleted"
	case len(parts) == 2 && parts[0] == "settings" && parts[1] == "test":
		return "landing.notify_test", "", "website test notice sent"
	case len(parts) == 2 && parts[0] == "leads" && method == http.MethodPut:
		return "landing.lead.update", "", "website request" + id + " changed"
	case len(parts) == 2 && parts[0] == "leads" && method == http.MethodDelete:
		return "landing.lead.delete", "", "website request" + id + " deleted"
	case len(parts) == 2 && parts[0] == "orders" && method == http.MethodPut:
		return "landing.order.update", "", "website order" + id + " changed"
	case len(parts) == 2 && parts[0] == "orders" && method == http.MethodDelete:
		return "landing.order.delete", "", "website order" + id + " deleted"
	case len(parts) == 1 && parts[0] == "media" && method == http.MethodPost:
		return "landing.media.upload", "", "website image uploaded"
	case len(parts) == 2 && parts[0] == "media" && method == http.MethodDelete:
		return "landing.media.delete", "", "website image" + id + " deleted"
	case len(parts) == 1 && parts[0] == "reset":
		return "landing.reset", "", "website content or plans back to the factory ones"
	}
	return "", "", ""
}
