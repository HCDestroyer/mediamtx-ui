package multicast

import (
	"bytes"
	"encoding/csv"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"nodo/agent/internal/httpx"
	"nodo/agent/internal/module"
	"nodo/agent/internal/service"
)

// Routes adds the plan's API. Reading is for any signed-in caller; changes go through Auth too (operators and
// administrators, with the API's history of changes), except the site-wide settings, which are for administrators.
func (m *Module) Routes(r module.Router) {
	r.Mux.HandleFunc("GET /api/v1/multicast", r.Auth(m.getPlan))
	r.Mux.HandleFunc("PUT /api/v1/multicast", r.Admin(m.putPlan))
	r.Mux.HandleFunc("PUT /api/v1/multicast/channels/{id}", r.Auth(m.putChannel))
	r.Mux.HandleFunc("POST /api/v1/multicast/all", r.Auth(m.postAll))
	r.Mux.HandleFunc("GET /api/v1/multicast/export.csv", r.Auth(m.exportCSV))
	r.Mux.HandleFunc("GET /api/v1/multicast/playlist.m3u", r.Auth(m.playlist))
	// Network check: listening is harmless and for anyone signed in; sending traffic is for administrators.
	r.Mux.HandleFunc("POST /api/v1/multicast/check", r.Auth(m.postCheck))
	r.Mux.HandleFunc("GET /api/v1/multicast/test", r.Auth(m.getTest))
	r.Mux.HandleFunc("POST /api/v1/multicast/test", r.Admin(m.postTest))
	r.Mux.HandleFunc("DELETE /api/v1/multicast/test", r.Admin(m.deleteTest))
}

func fail(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, ErrInvalid):
		httpx.WriteError(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, ErrTaken):
		httpx.WriteError(w, http.StatusConflict, err.Error())
	case errors.Is(err, service.ErrNotFound):
		httpx.WriteError(w, http.StatusNotFound, err.Error())
	default:
		// a service that refuses the new output (validation) explains why
		httpx.WriteError(w, http.StatusUnprocessableEntity, err.Error())
	}
}

func (m *Module) getPlan(w http.ResponseWriter, _ *http.Request) {
	v, err := m.view()
	if err != nil {
		fail(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, v)
}

func (m *Module) putPlan(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Plan
		Reassign bool `json:"reassign"`
	}
	if !httpx.DecodeBodyMax(w, r, &body, 1<<16) {
		return
	}
	v, err := m.setSettings(body.Plan, body.Reassign)
	if err != nil {
		fail(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, v)
}

func (m *Module) putChannel(w http.ResponseWriter, r *http.Request) {
	var ch ChannelChange
	if !httpx.DecodeBodyMax(w, r, &ch, 1<<12) {
		return
	}
	v, err := m.setChannel(r.PathValue("id"), ch)
	if err != nil {
		fail(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, v)
}

func (m *Module) postAll(w http.ResponseWriter, r *http.Request) {
	var body struct {
		On bool `json:"on"`
	}
	if !httpx.DecodeBodyMax(w, r, &body, 1<<10) {
		return
	}
	v, errs := m.setAll(body.On)
	for _, e := range errs {
		v.Warnings = append(v.Warnings, Warning{Code: WarnUpdateFailed, Value: e})
	}
	httpx.WriteJSON(w, http.StatusOK, v)
}

// exportCSV is the plan for switches, the OLT and the hotel TVs: number, name, service id, group, port, protocol.
// ?on=1 keeps only the channels whose output is on.
func (m *Module) exportCSV(w http.ResponseWriter, r *http.Request) {
	v, err := m.view()
	if err != nil {
		fail(w, err)
		return
	}
	onlyOn := r.URL.Query().Get("on") == "1"
	var buf bytes.Buffer
	cw := csv.NewWriter(&buf)
	proto := "udp"
	if v.RTP {
		proto = "rtp"
	}
	_ = cw.Write([]string{"number", "name", "id", "service_id", "group", "port", "protocol", "on", "url"})
	for _, c := range v.Channels {
		if c.Hidden || c.IP == "" || (onlyOn && !c.On) {
			continue
		}
		num, sid := "", ""
		if c.Number > 0 {
			num = strconv.Itoa(c.Number)
		}
		if c.ServiceID > 0 {
			sid = strconv.Itoa(c.ServiceID)
		}
		_ = cw.Write([]string{num, c.Name, c.ID, sid, c.IP, strconv.Itoa(c.Port), proto, strconv.FormatBool(c.On), fmt.Sprintf("%s://@%s:%d", proto, c.IP, c.Port)})
	}
	cw.Flush()
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="plan-multicast.csv"`)
	_, _ = w.Write(buf.Bytes())
}

// playlist lists the channels that are on as udp://@ (or rtp://@) addresses, for VLC, Kodi or TiviMate in the LAN.
func (m *Module) playlist(w http.ResponseWriter, _ *http.Request) {
	v, err := m.view()
	if err != nil {
		fail(w, err)
		return
	}
	var b strings.Builder
	b.WriteString("#EXTM3U\n")
	proto := "udp"
	if v.RTP {
		proto = "rtp"
	}
	for _, c := range v.Channels {
		if c.Hidden || !c.On {
			continue
		}
		fmt.Fprintf(&b, "#EXTINF:-1 tvg-id=%q", c.ID)
		if c.Number > 0 {
			fmt.Fprintf(&b, " tvg-chno=\"%d\"", c.Number)
		}
		fmt.Fprintf(&b, ",%s\n%s://@%s:%d\n", strings.ReplaceAll(c.Name, "\n", " "), proto, c.IP, c.Port)
	}
	w.Header().Set("Content-Type", "audio/x-mpegurl; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="multicast.m3u"`)
	_, _ = w.Write([]byte(b.String()))
}

func (m *Module) postCheck(w http.ResponseWriter, r *http.Request) {
	var req CheckRequest
	if !httpx.DecodeBodyMax(w, r, &req, 1<<12) {
		return
	}
	res, err := m.check(r.Context(), req)
	if err != nil {
		fail(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, res)
}

func (m *Module) getTest(w http.ResponseWriter, _ *http.Request) {
	httpx.WriteJSON(w, http.StatusOK, m.testStatus())
}

func (m *Module) postTest(w http.ResponseWriter, r *http.Request) {
	var req TestRequest
	if !httpx.DecodeBodyMax(w, r, &req, 1<<12) {
		return
	}
	st, err := m.startTest(req)
	if err != nil {
		fail(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, st)
}

func (m *Module) deleteTest(w http.ResponseWriter, _ *http.Request) {
	m.stopTest()
	httpx.WriteJSON(w, http.StatusOK, m.testStatus())
}
