package service

import (
	"testing"
	"time"

	"nodo/agent/internal/addr"
	"nodo/agent/internal/media"
	"nodo/agent/internal/slate"
)

// A channel the operator builds has a card:// input and plays its own waiting screen, so it must have one.
func TestACardChannelNeedsItsOwnWaitingScreen(t *testing.T) {
	s := testService(1, 2, 3)
	s.Inputs = []Input{{URL: "card://operador"}}
	if s.Validate(media.Config{}) == nil {
		t.Fatal("a card channel without a waiting screen was accepted")
	}
	s.Slate = &slate.Channel{Mode: "off"}
	if s.Validate(media.Config{}) == nil {
		t.Fatal("a card channel with its waiting screen off was accepted")
	}
	s.Slate = &slate.Channel{Mode: "on", Title: "Canal del operador", Text: "Pague en la agencia", AfterSec: slate.MinAfter}
	if err := s.Validate(media.Config{}); err != nil {
		t.Fatal(err)
	}
	a, _ := addr.Parse("card://operador")
	if got := s.Inputs[0].InputTimeout(a); got != time.Second {
		t.Fatalf("a card counts as down after %v", got)
	}
}
