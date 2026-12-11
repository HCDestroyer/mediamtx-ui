package softcam

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestStoreKeepsSecretsOnlyInTheFileAndPreservesThemOnEdit(t *testing.T) {
	dir := t.TempDir()
	st, err := OpenStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Replace([]Setting{{ID: "main", Host: "cards.example.net", Port: 59002, User: "u", Password: "secret-pass"}}); err != nil {
		t.Fatal(err)
	}
	info, _ := os.Stat(filepath.Join(dir, "softcam.json"))
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("mode = %v", info.Mode().Perm())
	}
	pub := st.Public()
	if len(pub) != 1 || !pub[0].HasPassword || !pub[0].HasKey {
		t.Fatalf("public = %+v", pub)
	}
	if got := st.Servers()[0]; got.Key[0] != 0x01 || got.Password != "secret-pass" {
		t.Fatalf("server = %+v", got)
	}
	// Editing the host without resending the password keeps it.
	if err := st.Replace([]Setting{{ID: "main", Host: "other.example.net", Port: 59002, User: "u"}}); err != nil {
		t.Fatal(err)
	}
	if st.Servers()[0].Password != "secret-pass" || st.Servers()[0].Host != "other.example.net" {
		t.Fatal("password was lost")
	}
	re, err := OpenStore(dir)
	if err != nil || re.Servers()[0].Password != "secret-pass" {
		t.Fatalf("reopen: %v", err)
	}
}

func TestStoreValidation(t *testing.T) {
	st, _ := OpenStore(t.TempDir())
	bad := []Setting{
		{ID: "A", Host: "h", Port: 1, User: "u", Password: "p"},
		{ID: "a", Host: "", Port: 1, User: "u", Password: "p"},
		{ID: "a", Host: "h", Port: 0, User: "u", Password: "p"},
		{ID: "a", Host: "h", Port: 1, User: "", Password: "p"},
		{ID: "a", Host: "h", Port: 1, User: "u"},
		{ID: "a", Host: "h", Port: 1, User: "u", Password: "p", Key: "abcd"},
	}
	for i, b := range bad {
		if err := st.Replace([]Setting{b}); err == nil {
			t.Errorf("case %d accepted", i)
		}
	}
	if err := st.Replace([]Setting{{ID: "a", Host: "h", Port: 1, User: "u", Password: "p"}, {ID: "a", Host: "h", Port: 1, User: "u", Password: "p"}}); err == nil || !strings.Contains(err.Error(), "repeated") {
		t.Errorf("duplicate id: %v", err)
	}
}
