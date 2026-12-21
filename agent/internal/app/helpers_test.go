package app

import (
	"bytes"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
)

func quietLog() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

func TestSplitList(t *testing.T) {
	for in, want := range map[string][]string{
		"":             nil,
		" , ,":         nil,
		"a":            {"a"},
		" a, b ,,c ":   {"a", "b", "c"},
		"x.y,z-1,  w ": {"x.y", "z-1", "w"},
	} {
		if got := splitList(in); !reflect.DeepEqual(got, want) {
			t.Errorf("splitList(%q) = %v, want %v", in, got, want)
		}
	}
}

func TestLoadTokenPrefersEnvironment(t *testing.T) {
	t.Setenv("NODO_TOKEN", "  from-env  ")
	got, err := loadToken(t.TempDir(), quietLog())
	if err != nil || got != "from-env" {
		t.Fatalf("got %q, %v", got, err)
	}
}

func TestLoadTokenCreatesThenReusesTheFile(t *testing.T) {
	t.Setenv("NODO_TOKEN", "")
	dir := t.TempDir()
	first, err := loadToken(dir, quietLog())
	if err != nil {
		t.Fatal(err)
	}
	if len(first) != 64 {
		t.Fatalf("token length %d, want 64 hex characters", len(first))
	}
	if runtime.GOOS != "windows" {
		if st, err := os.Stat(filepath.Join(dir, "token")); err != nil || st.Mode().Perm() != 0o600 {
			t.Fatalf("token file: %v, %v", st, err)
		}
	}
	second, err := loadToken(dir, quietLog())
	if err != nil || second != first {
		t.Fatalf("second read %q, %v; want %q", second, err, first)
	}
}

func TestLoadTokenReplacesAnEmptyFile(t *testing.T) {
	t.Setenv("NODO_TOKEN", "")
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "token"), []byte("\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := loadToken(dir, quietLog())
	if err != nil || len(got) != 64 {
		t.Fatalf("got %q, %v", got, err)
	}
}

func TestLoadTokenFailsWhenTheDirectoryIsNotWritable(t *testing.T) {
	t.Setenv("NODO_TOKEN", "")
	if _, err := loadToken(filepath.Join(t.TempDir(), "missing"), quietLog()); err == nil {
		t.Fatal("expected an error")
	}
}

func TestRollbackWithoutPreviousBinary(t *testing.T) {
	exe := filepath.Join(t.TempDir(), "nodo-agent")
	if err := os.WriteFile(exe, []byte("new"), 0o755); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	err := rollback(exe, "nodo-test-none", &out)
	if err == nil || !strings.Contains(err.Error(), "no previous version") {
		t.Fatalf("err = %v", err)
	}
	if b, _ := os.ReadFile(exe); string(b) != "new" {
		t.Fatal("the binary was touched")
	}
}

func TestRollbackRestoresThePreviousBinary(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("replacing a file in place is checked on Linux")
	}
	dir := t.TempDir()
	exe := filepath.Join(dir, "nodo-agent")
	os.WriteFile(exe, []byte("new"), 0o755)
	os.WriteFile(exe+".prev", []byte("old"), 0o755)
	var out bytes.Buffer
	if err := rollback(exe, "nodo-test-none", &out); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(exe); string(b) != "old" {
		t.Fatalf("binary = %q, want old", b)
	}
	if !strings.Contains(out.String(), "Previous binary restored.") {
		t.Fatalf("output: %s", out.String())
	}
}

func TestDataDirOfUnknownService(t *testing.T) {
	if d := dataDirOf("nodo-test-does-not-exist"); d != "" {
		t.Fatalf("got %q", d)
	}
}

func TestFFmpegVersionOfMissingBinary(t *testing.T) {
	if v := ffmpegVersion(filepath.Join(t.TempDir(), "nope")); v != "" {
		t.Fatalf("got %q", v)
	}
}
