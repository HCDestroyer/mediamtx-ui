package main

import (
	"testing"
	"unsafe"
)

func TestAutostart(t *testing.T) {
	a := autostart{value: "NodoRadioCabina-test", args: "window -min"}
	t.Cleanup(func() { _ = a.SetAutostart(false) })
	if a.Autostart() {
		t.Fatal("on before it was set")
	}
	if err := a.SetAutostart(false); err != nil {
		t.Errorf("turning off what is off: %v", err)
	}
	if err := a.SetAutostart(true); err != nil || !a.Autostart() {
		t.Fatalf("not set: %v", err)
	}
	if other := (autostart{value: a.value, args: "window"}); other.Autostart() {
		t.Error("another command counts as this one")
	}
	if err := a.SetAutostart(false); err != nil || a.Autostart() {
		t.Errorf("not taken away: %v", err)
	}
}

// Windows refuses a NOTIFYICONDATAW of another size.
func TestNotifyIconDataSize(t *testing.T) {
	if n := unsafe.Sizeof(notifyIconData{}); unsafe.Sizeof(uintptr(0)) == 8 && n != 976 {
		t.Errorf("%d bytes, want 976", n)
	}
}
