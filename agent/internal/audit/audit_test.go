package audit

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPersistsAndFilters(t *testing.T) {
	dir := t.TempDir()
	l, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	l.Add(Entry{Kind: KindChange, Actor: "ana", Service: "a", Message: "edited\nchannel"})
	l.Add(Entry{Kind: KindService, Level: "error", Service: "b", Message: "input lost"})
	l.Add(Entry{Kind: KindAuth, Level: "warn", Message: "failed login"})
	_ = l.Close()

	l, err = Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	all := l.List(Query{})
	if len(all) != 3 || all[0].Message != "failed login" || all[2].Message != "edited channel" {
		t.Fatalf("reload: %+v", all)
	}
	if got := l.List(Query{Service: "b"}); len(got) != 1 {
		t.Fatalf("service filter: %+v", got)
	}
	if got := l.List(Query{Level: "warn"}); len(got) != 2 {
		t.Fatalf("level filter: %+v", got)
	}
	if got := l.List(Query{Search: "ANA"}); len(got) != 1 {
		t.Fatalf("search: %+v", got)
	}
	l.Add(Entry{Message: "next"})
	if got := l.List(Query{Limit: 1}); got[0].ID != 4 {
		t.Fatalf("ids must continue after reload: %+v", got)
	}
	if got := l.List(Query{Before: 3}); len(got) != 2 || got[0].ID != 2 {
		t.Fatalf("paging: %+v", got)
	}
}

func TestRotationAndCorruptLine(t *testing.T) {
	old := maxFile
	maxFile = 64 << 10
	defer func() { maxFile = old }()
	dir := t.TempDir()
	l, _ := Open(dir)
	big := strings.Repeat("x", 400)
	for i := 0; i < 400; i++ {
		l.Add(Entry{Message: big})
	}
	_ = l.Close()
	if _, err := os.Stat(filepath.Join(dir, "audit.jsonl.1")); err != nil {
		t.Fatalf("expected a rotated file: %v", err)
	}
	f, _ := os.OpenFile(filepath.Join(dir, "audit.jsonl"), os.O_APPEND|os.O_WRONLY, 0o600)
	_, _ = f.WriteString("{\"id\":9,\"at\"")
	_ = f.Close()
	l, err := Open(dir)
	if err != nil || len(l.List(Query{})) == 0 {
		t.Fatalf("a torn line must not break loading: %v", err)
	}
	l.Close()
}

func TestNilLogIsSafe(t *testing.T) {
	var l *Log
	l.Add(Entry{Message: "x"})
	if l.List(Query{}) != nil || l.Close() != nil {
		t.Fatal("nil log must be a no-op")
	}
}

func TestKeepingTheRecentWindowIsCheapAndBounded(t *testing.T) {
	l, _ := Open("")
	for i := 0; i < 3*memoryKept; i++ {
		l.Add(Entry{Message: "x"})
	}
	if n := len(l.recent); n > 2*memoryKept {
		t.Fatalf("kept %d entries in memory", n)
	}
	got := l.List(Query{Limit: 500})
	if len(got) > 500 {
		t.Fatalf("a query sees %d entries, the window is %d", len(got), memoryKept)
	}
	if len(got) == 0 || got[0].ID != int64(3*memoryKept) {
		t.Fatalf("newest first expected, got %+v", got[:1])
	}
}

func BenchmarkAddWhenFull(b *testing.B) {
	l, _ := Open("")
	for i := 0; i < 2*memoryKept; i++ {
		l.Add(Entry{Message: "x"})
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		l.Add(Entry{Message: "x"})
	}
}
