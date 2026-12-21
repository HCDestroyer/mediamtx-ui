package api

import (
	"bytes"
	"strings"
	"testing"

	"nodo/agent/internal/service"
)

func TestMetricsFormat(t *testing.T) {
	views := []service.View{
		{
			Service: service.Service{ID: `news"1`},
			Status: service.Status{
				State: "running", ActiveInput: 1, UptimeSec: 90, OutKbps: 1500.5, Viewers: 3,
				Inputs:  []service.InputStatus{{Index: 0, Up: false, Kbps: 0}, {Index: 1, Up: true, Kbps: 1490, CCErrors: 4}},
				Outputs: []service.OutputStatus{{Index: 0, Up: true, Dropped: 2}},
				Buffer:  &service.BufferStatus{FillMs: 3000, Underruns: 1},
			},
		},
		{Service: service.Service{ID: "sports"}, Status: service.Status{State: "stopped", ActiveInput: -1}},
	}
	var b bytes.Buffer
	writeMetrics(&b, "v1.2.3", views)
	out := b.String()
	for _, want := range []string{
		`nodo_info{version="v1.2.3"} 1`,
		"nodo_services 2",
		"nodo_services_running 1",
		`nodo_service_up{service="news\"1"} 1`,
		`nodo_service_up{service="sports"} 0`,
		`nodo_service_out_kbps{service="news\"1"} 1500.5`,
		`nodo_service_active_input{service="sports"} -1`,
		`nodo_service_input_up{service="news\"1",input="0"} 0`,
		`nodo_service_input_cc_errors_total{service="news\"1",input="1"} 4`,
		`nodo_service_output_dropped_total{service="news\"1",output="0"} 2`,
		`nodo_service_buffer_underruns_total{service="news\"1"} 1`,
		"# TYPE nodo_service_input_cc_errors_total counter",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
	// A service without a buffer has no buffer samples, and each metric is announced once.
	if strings.Contains(out, `nodo_service_buffer_fill_ms{service="sports"}`) {
		t.Error("buffer sample for a service that has none")
	}
	if n := strings.Count(out, "# TYPE nodo_service_up "); n != 1 {
		t.Errorf("TYPE of nodo_service_up written %d times", n)
	}
	// Every sample of a name must sit together after its own header.
	last := ""
	seen := map[string]bool{}
	for _, line := range strings.Split(out, "\n") {
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		name := line[:strings.IndexAny(line, "{ ")]
		if name != last && seen[name] {
			t.Errorf("samples of %s are not grouped", name)
		}
		seen[name], last = true, name
	}
}

func TestMetricsNeedCredentialsAndHealthzDoesNot(t *testing.T) {
	srv := newServer(t)
	if resp, _ := do(t, srv, "GET", "/metrics", "", ""); resp.StatusCode != 401 {
		t.Fatalf("/metrics without credentials: %d", resp.StatusCode)
	}
	resp, body := do(t, srv, "GET", "/metrics", token, "")
	if resp.StatusCode != 200 || !strings.HasPrefix(resp.Header.Get("Content-Type"), "text/plain; version=0.0.4") {
		t.Fatalf("/metrics: %d %q", resp.StatusCode, resp.Header.Get("Content-Type"))
	}
	if !strings.Contains(body, "nodo_services 0") {
		t.Fatalf("body: %s", body)
	}
	if resp, body := do(t, srv, "GET", "/healthz", "", ""); resp.StatusCode != 200 || body != "ok" {
		t.Fatalf("/healthz: %d %q", resp.StatusCode, body)
	}
}
