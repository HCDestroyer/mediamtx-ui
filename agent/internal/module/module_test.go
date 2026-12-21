package module

import (
	"context"
	"reflect"
	"testing"
)

type fake string

func (f fake) Name() string    { return string(f) }
func (fake) Setup(*Host) error { return nil }
func (fake) Routes(Router)     {}

func TestRegisterListsByNameAndRefusesDuplicates(t *testing.T) {
	mu.Lock()
	saved := registry
	registry = map[string]Module{}
	mu.Unlock()
	defer func() { mu.Lock(); registry = saved; mu.Unlock() }()

	Register(fake("zeta"))
	Register(fake("alfa"))
	if got := Names(All()); !reflect.DeepEqual(got, []string{"alfa", "zeta"}) {
		t.Fatalf("names: %v", got)
	}
	defer func() {
		if recover() == nil {
			t.Fatal("registering a module twice must panic")
		}
	}()
	Register(fake("alfa"))
}

func TestNamesOfNothing(t *testing.T) {
	if got := Names(nil); len(got) != 0 {
		t.Fatalf("%v", got)
	}
}

func TestActor(t *testing.T) {
	if Actor(context.Background()) != "" {
		t.Error("no actor by default")
	}
	if got := Actor(WithActor(context.Background(), "olga")); got != "olga" {
		t.Errorf("actor %q", got)
	}
}
