package main

import (
	"testing"
	"unsafe"
)

func TestDialogFilter(t *testing.T) {
	got := dialogFilter("Texto", "*.txt", "Todo", "*.*")
	want := "Texto\x00*.txt\x00Todo\x00*.*\x00\x00"
	if len(got) != len(want) {
		t.Fatalf("%d units, want %d", len(got), len(want))
	}
	for i, r := range want {
		if got[i] != uint16(r) {
			t.Fatalf("unit %d: %d, want %d", i, got[i], r)
		}
	}
	// OPENFILENAMEW is 152 bytes on 64-bit Windows: a wrong layout makes the dialog refuse to open.
	if n := unsafe.Sizeof(openFileName{}); unsafe.Sizeof(uintptr(0)) == 8 && n != 152 {
		t.Fatalf("OPENFILENAMEW is %d bytes", n)
	}
}
