package iptv

import "testing"

func TestCategoryKidsFlag(t *testing.T) {
	m, _ := newModule(t)
	c, err := m.store.PutCategory(Category{Name: "Infantiles", Kids: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.store.PutCategory(Category{Name: "Noticias"}); err != nil {
		t.Fatal(err)
	}
	got, err := m.store.Categories()
	if err != nil {
		t.Fatal(err)
	}
	kids := map[string]bool{}
	for _, x := range got {
		kids[x.Name] = x.Kids
	}
	if !kids["Infantiles"] || kids["Noticias"] {
		t.Fatalf("kids flags: %v", kids)
	}
	c.Kids = false
	if _, err := m.store.PutCategory(c); err != nil {
		t.Fatal(err)
	}
	got, _ = m.store.Categories()
	for _, x := range got {
		if x.Kids {
			t.Fatalf("%s still marked for kids", x.Name)
		}
	}
}
