package keep

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestDamagedFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sub", "a.json")
	var v []string
	parse := func(b []byte) error { v = nil; return json.Unmarshal(b, &v) }
	if err := Read(path, parse); !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	if err := Write(path, []byte(`["one"]`)); err != nil {
		t.Fatal(err)
	}
	if err := Read(path, parse); err != nil || len(v) != 1 {
		t.Fatal(err, v)
	}
	for _, bad := range []string{"", "\x00\x00\x00", `["on`} {
		_ = os.WriteFile(path, []byte(bad), 0o600)
		if err := Read(path, parse); err != nil || len(v) != 1 || v[0] != "one" {
			t.Fatalf("%q: %v %v", bad, err, v)
		}
		if b, _ := os.ReadFile(path); string(b) != `["one"]` {
			t.Fatalf("not put back: %q", b)
		}
		if b, _ := os.ReadFile(path + ".bad"); string(b) != bad {
			t.Fatalf("not put aside: %q", b)
		}
	}
	_ = os.WriteFile(path, nil, 0o600)
	_ = os.Remove(path + ".bak")
	if err := Read(path, parse); !errors.Is(err, ErrDamaged) {
		t.Fatal(err)
	}
	if err := Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := Remove(path); err != nil {
		t.Fatal(err)
	}
}
