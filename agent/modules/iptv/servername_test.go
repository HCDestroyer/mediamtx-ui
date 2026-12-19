package iptv

import (
	"testing"

	"nodo/agent/internal/nodeinfo"
)

func TestPlayersSeeTheNodeNameWhenTheIPTVHasNone(t *testing.T) {
	m, _ := newModule(t)
	if got := m.serverName(Config{}); got != "" {
		t.Fatalf("no names at all: %q", got)
	}
	if err := nodeinfo.Save(m.dir, "Hotel Centro"); err != nil {
		t.Fatal(err)
	}
	if got := m.serverName(Config{}); got != "Hotel Centro" {
		t.Fatalf("the node's name stands in: %q", got)
	}
	if got := m.serverName(Config{ServerName: "Utz Go"}); got != "Utz Go" {
		t.Fatalf("the IPTV name wins: %q", got)
	}
}
