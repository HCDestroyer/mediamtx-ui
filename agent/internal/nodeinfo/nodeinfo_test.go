package nodeinfo

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCleanFoldsBlanksAndRefusesBadNames(t *testing.T) {
	if got, err := Clean("  Hotel \t  Centro \n"); err != nil || got != "Hotel Centro" {
		t.Fatalf("%q %v", got, err)
	}
	if got, err := Clean("   "); err != nil || got != "" {
		t.Fatalf("an empty name clears it: %q %v", got, err)
	}
	if _, err := Clean("bad\x00name"); err == nil {
		t.Error("control character accepted")
	}
	if _, err := Clean("bad\xffname"); err == nil {
		t.Error("invalid UTF-8 accepted")
	}
	if _, err := Clean(strings.Repeat("ñ", MaxName+1)); err == nil {
		t.Error("a name over the limit was accepted")
	}
	if _, err := Clean(strings.Repeat("ñ", MaxName)); err != nil {
		t.Errorf("a name at the limit was refused: %v", err)
	}
}

func TestSaveAndNameRoundTrip(t *testing.T) {
	dir := t.TempDir()
	if Name(dir) != "" {
		t.Fatal("no name before saving")
	}
	if err := Save(dir, "Headend norte"); err != nil {
		t.Fatal(err)
	}
	if got := Name(dir); got != "Headend norte" {
		t.Fatalf("got %q", got)
	}
	if err := Save(dir, ""); err != nil || Name(dir) != "" {
		t.Fatalf("clearing: %v %q", err, Name(dir))
	}
	left, _ := filepath.Glob(filepath.Join(dir, ".node-*"))
	if len(left) != 0 {
		t.Fatalf("temporary files left: %v", left)
	}
}

func TestEdgeCases(t *testing.T) {
	if Name("") != "" {
		t.Error("no folder, no name")
	}
	if err := Save("", "x"); err == nil {
		t.Error("saving without a folder")
	}
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, file), []byte("not json"), 0o600)
	if Name(dir) != "" {
		t.Error("a damaged file reads as no name")
	}
	if err := Save(filepath.Join(dir, "missing"), "x"); err == nil {
		t.Error("saving into a missing folder")
	}
}
