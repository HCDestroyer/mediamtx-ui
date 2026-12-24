package iptv

import (
	"strings"
	"testing"
)

// The radios move with the catalog file, each to the package of the same name on the other node.
func TestCatalogCarriesRadios(t *testing.T) {
	a, _ := newModule(t)
	b, _ := newModule(t)
	// Different ids on each node: the package goes by its name.
	if _, err := b.store.PutPackage(Package{Name: "Relleno", Screens: 1}); err != nil {
		t.Fatal(err)
	}
	pa, err := a.store.PutPackage(Package{Name: "Familiar", Screens: 2, Active: true})
	if err != nil {
		t.Fatal(err)
	}
	pb, err := b.store.PutPackage(Package{Name: "Familiar", Screens: 2, Active: true})
	if err != nil || pb.ID == pa.ID {
		t.Fatalf("package ids %d %d %v", pa.ID, pb.ID, err)
	}
	for _, r := range []RadioStation{
		{Name: "Radio Uno", URL: "http://radio.example/uno", Genre: "Noticias", Active: true, Pos: 1},
		{Name: "Radio Familiar", URL: "http://radio.example/fam.m3u8", Kids: true, Packages: []int64{pa.ID}, Active: true, Pos: 2},
	} {
		if _, err := a.store.PutRadio(r); err != nil {
			t.Fatal(err)
		}
	}
	old, _ := b.store.PutRadio(RadioStation{Name: "radio uno", URL: "http://old.example/uno", Active: true})
	gone, _ := b.store.PutRadio(RadioStation{Name: "Local", URL: "http://local.example/", Active: true})

	doc, err := a.store.ExportCatalog(nil)
	if err != nil || len(doc.Radios) != 2 {
		t.Fatalf("export: %d radios %v", len(doc.Radios), err)
	}
	rep, err := b.store.ImportCatalog(doc, map[string]string{}, CatalogOptions{Packages: true})
	if err != nil {
		t.Fatal(err)
	}
	if rep.Radios.Created != 1 || rep.Radios.Updated != 1 || rep.Radios.Removed != 0 {
		t.Fatalf("merge: %+v %v", rep.Radios, rep.Warnings)
	}
	got, _ := b.store.Radios()
	byName := map[string]RadioStation{}
	for _, r := range got {
		byName[r.Name] = r
	}
	if r := byName["Radio Uno"]; r.ID != old.ID || r.URL != "http://radio.example/uno" || r.Genre != "Noticias" {
		t.Errorf("the station of the same name is not updated: %+v", r)
	}
	if r := byName["Radio Familiar"]; !r.Kids || len(r.Packages) != 1 || r.Packages[0] != pb.ID {
		t.Errorf("the package does not go by name: %+v (want package %d)", r, pb.ID)
	}
	// Applying it again changes nothing; replace takes away the station the file does not have.
	rep, _ = b.store.ImportCatalog(doc, map[string]string{}, CatalogOptions{Packages: true, Replace: true})
	if rep.Radios.Unchanged != 2 || rep.Radios.Removed != 1 {
		t.Fatalf("replace: %+v", rep.Radios)
	}
	if _, err := b.store.Radio(gone.ID); err == nil {
		t.Error("the station that is not in the file stays")
	}
	// A file from before the radios leaves them alone, even in replace mode.
	doc.Radios = nil
	if rep, _ = b.store.ImportCatalog(doc, map[string]string{}, CatalogOptions{Packages: true, Replace: true}); rep.Radios != (CatalogCounts{}) {
		t.Errorf("an old file touched the radios: %+v", rep.Radios)
	}
	// A station whose packages are none of the node's is left out, not given to everybody.
	c, _ := newModule(t)
	doc.Radios = []CatalogRadio{{Name: "Solo Familiar", URL: "http://radio.example/x", Packages: []int64{pa.ID}, Active: true}}
	rep, _ = c.store.ImportCatalog(doc, map[string]string{}, CatalogOptions{})
	if rep.Radios.Skipped != 1 || len(rep.Warnings) == 0 || !strings.Contains(rep.Warnings[len(rep.Warnings)-1], "Solo Familiar") {
		t.Errorf("a station without its packages: %+v %v", rep.Radios, rep.Warnings)
	}
}
