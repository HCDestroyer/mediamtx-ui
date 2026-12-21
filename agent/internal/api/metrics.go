package api

import (
	"fmt"
	"io"
	"net/http"
	"strings"

	"nodo/agent/internal/service"
)

// metrics answers GET /metrics in the Prometheus text format (version 0.0.4) with what the panel shows for the
// services: whether each runs, its rates, its inputs and the errors counted so far. It needs the same credentials as
// the rest of the API (a bearer token or HTTP Basic), so a scraper is given an account.
func (s *Server) metrics(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	writeMetrics(w, s.cfg.Info.Version, s.mgr.List())
}

// labelValue escapes a label value as the exposition format asks.
var labelValue = strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`)

type metricWriter struct {
	w     io.Writer
	typed map[string]bool
}

// sample writes one sample; the first sample of a metric is preceded by its HELP and TYPE lines.
func (m *metricWriter) sample(name, kind, help string, value float64, labels ...string) {
	if !m.typed[name] {
		m.typed[name] = true
		fmt.Fprintf(m.w, "# HELP %s %s\n# TYPE %s %s\n", name, help, name, kind)
	}
	var b strings.Builder
	for i := 0; i+1 < len(labels); i += 2 {
		if b.Len() > 0 {
			b.WriteByte(',')
		}
		fmt.Fprintf(&b, `%s="%s"`, labels[i], labelValue.Replace(labels[i+1]))
	}
	if b.Len() > 0 {
		fmt.Fprintf(m.w, "%s{%s} %g\n", name, b.String(), value)
	} else {
		fmt.Fprintf(m.w, "%s %g\n", name, value)
	}
}

func b2f(b bool) float64 {
	if b {
		return 1
	}
	return 0
}

// writeMetrics renders the exposition for the given services. Metrics are grouped (every sample of one name together),
// as the format requires, so each is written for all services before the next.
func writeMetrics(w io.Writer, version string, views []service.View) {
	m := &metricWriter{w: w, typed: map[string]bool{}}
	m.sample("nodo_info", "gauge", "Version of the agent.", 1, "version", version)
	running := 0
	for _, v := range views {
		if v.Status.State == "running" {
			running++
		}
	}
	m.sample("nodo_services", "gauge", "Services defined.", float64(len(views)))
	m.sample("nodo_services_running", "gauge", "Services running.", float64(running))
	for _, v := range views {
		m.sample("nodo_service_up", "gauge", "1 while the service runs.", b2f(v.Status.State == "running"), "service", v.Service.ID)
	}
	for _, v := range views {
		m.sample("nodo_service_uptime_seconds", "gauge", "Seconds the service has been running.", float64(v.Status.UptimeSec), "service", v.Service.ID)
	}
	for _, v := range views {
		m.sample("nodo_service_out_kbps", "gauge", "Output bitrate in kbit/s.", v.Status.OutKbps, "service", v.Service.ID)
	}
	for _, v := range views {
		m.sample("nodo_service_active_input", "gauge", "Index of the input being played, -1 when none.", float64(v.Status.ActiveInput), "service", v.Service.ID)
	}
	for _, v := range views {
		m.sample("nodo_service_viewers", "gauge", "HTTP viewers watching now.", float64(v.Status.Viewers), "service", v.Service.ID)
	}
	for _, v := range views {
		for _, in := range v.Status.Inputs {
			m.sample("nodo_service_input_up", "gauge", "1 while the input delivers data.", b2f(in.Up), "service", v.Service.ID, "input", fmt.Sprint(in.Index))
		}
	}
	for _, v := range views {
		for _, in := range v.Status.Inputs {
			m.sample("nodo_service_input_kbps", "gauge", "Input bitrate in kbit/s.", in.Kbps, "service", v.Service.ID, "input", fmt.Sprint(in.Index))
		}
	}
	for _, v := range views {
		for _, in := range v.Status.Inputs {
			m.sample("nodo_service_input_cc_errors_total", "counter", "Continuity counter errors seen on the input.", float64(in.CCErrors), "service", v.Service.ID, "input", fmt.Sprint(in.Index))
		}
	}
	for _, v := range views {
		for _, out := range v.Status.Outputs {
			m.sample("nodo_service_output_up", "gauge", "1 while the output is connected.", b2f(out.Up), "service", v.Service.ID, "output", fmt.Sprint(out.Index))
		}
	}
	for _, v := range views {
		for _, out := range v.Status.Outputs {
			m.sample("nodo_service_output_dropped_total", "counter", "Batches the output dropped because it was too slow.", float64(out.Dropped), "service", v.Service.ID, "output", fmt.Sprint(out.Index))
		}
	}
	for _, v := range views {
		if b := v.Status.Buffer; b != nil {
			m.sample("nodo_service_buffer_fill_ms", "gauge", "Milliseconds waiting in the continuity buffer.", float64(b.FillMs), "service", v.Service.ID)
		}
	}
	for _, v := range views {
		if b := v.Status.Buffer; b != nil {
			m.sample("nodo_service_buffer_underruns_total", "counter", "Times the continuity buffer ran dry.", float64(b.Underruns), "service", v.Service.ID)
		}
	}
}
