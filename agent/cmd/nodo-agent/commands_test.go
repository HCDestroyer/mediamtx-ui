package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestUnknownCommandShowsTheList(t *testing.T) {
	if code := runCommand("frobnicate", nil); code != 2 {
		t.Fatalf("unknown command: exit %d", code)
	}
	if code := runCommand("restart", []string{"-h"}); code != 0 {
		t.Fatalf("help of a command: exit %d", code)
	}
	var b bytes.Buffer
	usage(&b)
	for _, c := range commands() {
		if !strings.Contains(b.String(), "nodo-agent "+c.name) {
			t.Errorf("usage lacks %s", c.name)
		}
	}
}
