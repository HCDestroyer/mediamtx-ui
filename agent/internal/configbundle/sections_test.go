package configbundle

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestDocumentKeepsModuleSectionsAtTheTopLevel(t *testing.T) {
	in := `{"format":"nodo-config","version":1,"exportedAt":"2026-12-16T00:00:00Z","containsSecrets":false,` +
		`"play":{"enabled":true},"softcam":{"servers":[{"id":"main"}]},"dvb":[{"id":"rx1"}],"future":null}`
	var doc Document
	if err := json.Unmarshal([]byte(in), &doc); err != nil {
		t.Fatal(err)
	}
	if doc.Format != Format || doc.Play == nil || !doc.Play.Enabled {
		t.Fatalf("core fields: %+v", doc)
	}
	if len(doc.Sections) != 2 || string(doc.Sections["dvb"]) != `[{"id":"rx1"}]` || !strings.Contains(string(doc.Sections["softcam"]), `"main"`) {
		t.Fatalf("sections: %v", doc.Sections)
	}
	if _, ok := doc.Sections["play"]; ok {
		t.Fatal("a core field must not also be a section")
	}

	out, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	s := string(out)
	if !strings.HasPrefix(s, `{"format":"nodo-config"`) || !strings.HasSuffix(s, `"dvb":[{"id":"rx1"}],"softcam":{"servers":[{"id":"main"}]}}`) {
		t.Fatalf("core fields first, then the sections by key: %s", s)
	}
	var back Document
	if err := json.Unmarshal(out, &back); err != nil || len(back.Sections) != 2 {
		t.Fatalf("round trip: %v %v", err, back.Sections)
	}
}

func TestDocumentWithoutSectionsIsPlainJSON(t *testing.T) {
	out, err := json.Marshal(Document{Format: Format, Version: Version})
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(out, &m); err != nil || m["format"] != Format {
		t.Fatalf("%s %v", out, err)
	}
}

func TestImportWarnsAboutSectionsNoModuleHandles(t *testing.T) {
	doc := Document{Format: Format, Version: Version, Sections: map[string]json.RawMessage{
		"dvb":   json.RawMessage(`[]`),
		"other": json.RawMessage(`{}`),
	}}
	rep := Node{}.Import(doc, Options{DryRun: true})
	if len(rep.Errors) != 0 {
		t.Fatalf("errors: %v", rep.Errors)
	}
	if w := rep.Sections["dvb"].Warnings; len(w) != 1 || !strings.Contains(w[0], "satellite receivers") {
		t.Fatalf("dvb: %v", w)
	}
	if w := rep.Sections["other"].Warnings; len(w) != 1 || !strings.Contains(w[0], "other") {
		t.Fatalf("other: %v", w)
	}
}
