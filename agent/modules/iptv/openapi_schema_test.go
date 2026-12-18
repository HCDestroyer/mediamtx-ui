package iptv

import (
	"reflect"
	"sort"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// TestDeviceSchemasMatchCode checks the fields of every documented answer and body against the Go types the server
// writes and reads, both ways: a field the server sends must be described, and a described field must exist.
func TestDeviceSchemasMatchCode(t *testing.T) {
	var doc map[string]any
	if err := yaml.Unmarshal(deviceOpenAPI, &doc); err != nil {
		t.Fatal(err)
	}
	schemas := dig(doc, "components", "schemas")
	op := func(path, method string) map[string]any { return dig(doc, "paths", path, method) }
	jsonBody := func(m map[string]any) map[string]any { return dig(m, "content", "application/json", "schema") }
	cases := []struct {
		name   string
		schema map[string]any
		typ    any
		skip   []string // set by the server, not part of this direction
	}{
		{"Sitio", schemas["Sitio"].(map[string]any), SiteDescriptor{}, nil},
		{"Registro", schemas["Registro"].(map[string]any), Registration{}, nil},
		{"EstadoEquipo", schemas["EstadoEquipo"].(map[string]any), DeviceStatus{}, nil},
		{"EstadoCuenta", schemas["EstadoCuenta"].(map[string]any), Statement{}, nil},
		{"Lineup", schemas["Lineup"].(map[string]any), AppLineup{}, nil},
		{"Guia", schemas["Guia"].(map[string]any), AppGuide{}, nil},
		{"GuiaCanal", schemas["GuiaCanal"].(map[string]any), ChannelGuide{}, nil},
		{"POST /equipo/red", jsonBody(dig(op("/equipo/red", "post"), "requestBody")), NetReport{}, []string{"at"}},
		{"GET /mensajes", jsonBody(dig(op("/mensajes", "get"), "responses", "200")), struct {
			Messages []TVMessage `json:"messages"`
		}{}, nil},
	}
	for _, c := range cases {
		if c.schema == nil {
			t.Errorf("%s: no schema in device_openapi.yaml", c.name)
			continue
		}
		compareSchema(t, c.name, c.schema, reflect.TypeOf(c.typ), schemas, c.skip)
	}
}

func dig(m map[string]any, keys ...string) map[string]any {
	for _, k := range keys {
		next, _ := m[k].(map[string]any)
		if next == nil {
			return nil
		}
		m = next
	}
	return m
}

// schemaRef follows a $ref to the component schemas.
func schemaRef(s map[string]any, schemas map[string]any) map[string]any {
	if ref, ok := s["$ref"].(string); ok {
		r, _ := schemas[strings.TrimPrefix(ref, "#/components/schemas/")].(map[string]any)
		return r
	}
	return s
}

func compareSchema(t *testing.T, where string, s map[string]any, typ reflect.Type, schemas map[string]any, skip []string) {
	t.Helper()
	s = schemaRef(s, schemas)
	for typ.Kind() == reflect.Pointer || typ.Kind() == reflect.Slice {
		typ = typ.Elem()
	}
	if items, ok := s["items"].(map[string]any); ok {
		s = schemaRef(items, schemas)
	}
	props, _ := s["properties"].(map[string]any)
	if props == nil || typ.Kind() != reflect.Struct {
		return
	}
	fields := map[string]reflect.Type{}
	for i := range typ.NumField() {
		f := typ.Field(i)
		name, _, _ := strings.Cut(f.Tag.Get("json"), ",")
		if !f.IsExported() || name == "-" || name == "" {
			continue
		}
		fields[name] = f.Type
	}
	for _, k := range skip {
		delete(fields, k)
	}
	var notDoc, notCode []string
	for name := range fields {
		if _, ok := props[name]; !ok {
			notDoc = append(notDoc, name)
		}
	}
	for name := range props {
		if _, ok := fields[name]; !ok {
			notCode = append(notCode, name)
		}
	}
	sort.Strings(notDoc)
	sort.Strings(notCode)
	if len(notDoc) > 0 {
		t.Errorf("%s: the server sends %v, not in device_openapi.yaml", where, notDoc)
	}
	if len(notCode) > 0 {
		t.Errorf("%s: device_openapi.yaml describes %v, the server has no such field", where, notCode)
	}
	for name, ft := range fields {
		if p, ok := props[name].(map[string]any); ok {
			compareSchema(t, where+"."+name, p, ft, schemas, nil)
		}
	}
}

// TestArgosSchemasMatchCode does the same for the contract with Argos (/integracion).
func TestArgosSchemasMatchCode(t *testing.T) {
	var doc map[string]any
	if err := yaml.Unmarshal(openAPI, &doc); err != nil {
		t.Fatal(err)
	}
	schemas := dig(doc, "components", "schemas")
	for name, typ := range map[string]any{
		"Credenciales": credentials{},
		"Abonado":      intSubscriber{},
		"Vista":        intView{},
		"Equipo":       intDevice{},
		"AvisoEquipo":  deviceReport{},
	} {
		s, _ := schemas[name].(map[string]any)
		if s == nil {
			t.Errorf("%s: no schema in openapi.yaml", name)
			continue
		}
		compareSchema(t, name, s, reflect.TypeOf(typ), schemas, nil)
	}
}
