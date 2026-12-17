package iptv

import (
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// TestOpenAPIMatchesRoutes keeps the published description in step with the routes Argos calls.
func TestOpenAPIMatchesRoutes(t *testing.T) {
	var doc struct {
		OpenAPI string                    `yaml:"openapi"`
		Paths   map[string]map[string]any `yaml:"paths"`
	}
	if err := yaml.Unmarshal(openAPI, &doc); err != nil || doc.OpenAPI != "3.1.0" {
		t.Fatalf("openapi.yaml does not parse: %v", err)
	}
	src, err := os.ReadFile("integration.go")
	if err != nil {
		t.Fatal(err)
	}
	routes := regexp.MustCompile(`HandleFunc\("([A-Z]+) (/integracion/[^"]+)"`).FindAllStringSubmatch(string(src), -1)
	if len(routes) < 7 {
		t.Fatalf("found %d routes", len(routes))
	}
	described := 0
	for _, r := range routes {
		path := strings.NewReplacer("{servicio}", "{servicio_id}", "{plan}", "{plan_id}").Replace(r[2])
		if path == "/integracion/openapi.yaml" {
			continue
		}
		if _, ok := doc.Paths[path][strings.ToLower(r[1])]; !ok {
			t.Errorf("%s %s is not in openapi.yaml", r[1], path)
		}
		described++
	}
	var ops int
	for _, item := range doc.Paths {
		for k := range item {
			if k != "parameters" {
				ops++
			}
		}
	}
	if ops != described {
		t.Errorf("openapi.yaml has %d operations, the code %d", ops, described)
	}
}

func TestOpenAPIServedOnlyWhenOn(t *testing.T) {
	m, _ := newModule(t)
	get := func() *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		m.Handler().ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/integracion/openapi.yaml", nil))
		return w
	}
	if get().Code != http.StatusNotFound {
		t.Fatal("served while the integration is off")
	}
	newArgos(t, m)
	if w := get(); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "openapi: 3.1.0") {
		t.Fatalf("%d", w.Code)
	}
}
