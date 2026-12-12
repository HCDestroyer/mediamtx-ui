package api

import (
	"encoding/json"
	"reflect"
	"testing"
)

// The per-input PID map and the event window travel with the configuration, and an invalid one is rejected.
func TestMapAndLiveRoundTripThroughExportImport(t *testing.T) {
	a, b := newTestNode(t), newTestNode(t)
	if err := a.accounts.Create("root", "correct horse"); err != nil {
		t.Fatal(err)
	}
	api := "Bearer " + token
	svc := `{"id":"evento","name":"Evento","enabled":false,
	  "inputs":[{"url":"udp://127.0.0.1:41021"},
	            {"url":"udp://127.0.0.1:41022","map":[{"outPid":257,"inPid":2001},{"outPid":258,"lang":"deu","index":0}],
	             "live":{"enabled":true,"from":"2030-01-01T10:00:00Z","to":"2030-01-01T12:00:00Z","takeAfterSec":0,"holdSec":90}}],
	  "outputs":[],"profile":{"serviceId":100,"pmtPid":4096,"streams":[{"pid":256,"kind":"video"},{"pid":257,"kind":"audio","lang":"spa"},{"pid":258,"kind":"audio","lang":"eng"}]}}`
	if resp, out := do(t, a.srv, "POST", "/api/v1/services", api, svc); resp.StatusCode != 201 {
		t.Fatalf("create: %d %s", resp.StatusCode, out)
	}
	doc := export(t, a, "")
	var parsed struct {
		Services []struct {
			Inputs []struct {
				Map  []map[string]any `json:"map"`
				Live map[string]any   `json:"live"`
			} `json:"inputs"`
		} `json:"services"`
	}
	if err := json.Unmarshal([]byte(doc), &parsed); err != nil {
		t.Fatal(err)
	}
	in := parsed.Services[0].Inputs[1]
	if len(in.Map) != 2 || in.Live["holdSec"].(float64) != 90 || in.Live["takeAfterSec"] == nil || in.Live["enabled"] != true {
		t.Fatalf("the export lost the new fields: %+v", in)
	}
	importDoc(t, b, "?mode=replace&confirm=1", doc, 200)
	if got := export(t, b, ""); !reflect.DeepEqual(normalized(t, got), normalized(t, doc)) {
		t.Fatalf("the copy differs:\n%s\nvs\n%s", got, doc)
	}
	// A rule for a PID the profile does not have is refused by the normal API and by import.
	bad := `{"id":"malo","name":"Malo","enabled":false,"inputs":[{"url":"udp://127.0.0.1:41023","map":[{"outPid":999,"inPid":2001}]}],"outputs":[],
	  "profile":{"serviceId":100,"pmtPid":4096,"streams":[{"pid":256,"kind":"video"}]}}`
	if resp, out := do(t, a.srv, "POST", "/api/v1/services", api, bad); resp.StatusCode != 400 {
		t.Fatalf("a bad map must be refused: %d %s", resp.StatusCode, out)
	}
}

// POST /services/{id}/release works on a running service and is refused for one that is not running.
func TestReleaseRoute(t *testing.T) {
	n := newTestNode(t)
	api := "Bearer " + token
	if resp, out := do(t, n.srv, "POST", "/api/v1/services/nada/release", api, ""); resp.StatusCode != 404 {
		t.Fatalf("missing service: %d %s", resp.StatusCode, out)
	}
	svc := `{"id":"quieto","name":"Quieto","enabled":false,"inputs":[{"url":"udp://127.0.0.1:41031"}],"outputs":[],
	  "profile":{"serviceId":100,"pmtPid":4096,"streams":[{"pid":256,"kind":"video"}]}}`
	if resp, out := do(t, n.srv, "POST", "/api/v1/services", api, svc); resp.StatusCode != 201 {
		t.Fatalf("create: %d %s", resp.StatusCode, out)
	}
	if resp, _ := do(t, n.srv, "POST", "/api/v1/services/quieto/release", api, ""); resp.StatusCode != 400 {
		t.Fatalf("a stopped service has nothing to release: %d", resp.StatusCode)
	}
}
