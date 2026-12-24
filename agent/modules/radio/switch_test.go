package radio

import (
	"context"
	"io"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"testing"

	"nodo/agent/internal/module"
)

func setupIn(t *testing.T, edition, dir string) *Module {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	m := &Module{addr: func(int) string { return "127.0.0.1:0" }, recFree: func(string) (uint64, bool) { return 1 << 40, true }}
	if err := m.Setup(&module.Host{Ctx: ctx, Log: slog.New(slog.NewTextHandler(io.Discard, nil)), DataDir: dir, Edition: edition}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { m.Close(); cancel() })
	return m
}

// The radio is an extra of the TV edition: it opens nothing until it is turned on, and it does not ask for
// MediaMTX's SRT port.
func TestRadioStartsOffBesideTV(t *testing.T) {
	tv := setupIn(t, "tv", t.TempDir())
	if !tv.Off() || tv.srv != nil || tv.settings().SRTPort == 8890 {
		t.Fatalf("a new radio in the TV edition: off %v, port open %v, settings %+v", tv.Off(), tv.srv != nil, tv.settings())
	}
	if got := module.SwitchedOff([]module.Module{tv}); len(got) != 1 || got[0] != "radio" {
		t.Fatalf("SwitchedOff = %v", got)
	}
	alone := setupIn(t, "radio", t.TempDir())
	if alone.Off() || alone.srv == nil || alone.settings().SRTPort != 8890 {
		t.Fatalf("the Radio edition: off %v, port open %v, settings %+v", alone.Off(), alone.srv != nil, alone.settings())
	}
}

// A radio that had its own server and moves to the TV edition stays on the air: its file says nothing of the switch.
func TestRadioFromItsEditionStaysOn(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, stateFile), []byte(`{"settings":{"port":8000,"shoutcastPort":0,"burstMs":2000,"metaInt":16000,"maxListeners":0,"srtPort":8890},"stations":[{"id":"live","name":"Live","inputs":[]}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	m := setupIn(t, "tv", dir)
	if m.Off() || m.srv == nil || m.mounts["live"] == nil || m.settings().SRTPort != 8890 {
		t.Fatalf("off %v, port open %v, stations running %d, settings %+v", m.Off(), m.srv != nil, len(m.mounts), m.settings())
	}
}

func TestRadioSwitch(t *testing.T) {
	s := newSuite(t)
	s.station("live", Input{ID: "a", Name: "A", Password: "secret-a"})
	addr, _ := s.addrs()
	put := func(off bool) settingsView {
		t.Helper()
		var v settingsView
		set := s.m.settings()
		set.Off = off
		body := map[string]any{"port": set.Port, "shoutcastPort": set.ShoutcastPort, "burstMs": set.BurstMs, "metaInt": set.MetaInt, "srtPort": 0, "off": off}
		if code := s.call("PUT", "/api/v1/radio/settings", body, &v); code != 200 {
			t.Fatalf("settings: %d", code)
		}
		return v
	}

	if v := put(true); !v.Off || len(v.Listening) != 0 || v.Error != "" {
		t.Fatalf("turned off: %+v", v)
	}
	if c, err := net.Dial("tcp", addr); err == nil {
		c.Close()
		t.Fatal("the radio port still answers")
	}
	if _, _, ok := s.m.lookup("live"); ok {
		t.Fatal("the station still runs")
	}
	// A station may be prepared while the radio is off; it does not run, and nor does one that is edited.
	st := s.station("second", Input{ID: "b", Name: "B", Password: "secret-b"})
	if code := s.call("PUT", "/api/v1/radio/stations/second", st, nil); code != 200 {
		t.Fatalf("edit while off: %d", code)
	}
	if len(s.m.mounts) != 0 {
		t.Fatalf("%d stations run while the radio is off", len(s.m.mounts))
	}
	// A panel that does not know the switch must not turn the radio on by saving another setting.
	if code := s.call("PUT", "/api/v1/radio/settings", map[string]any{"port": 8000, "burstMs": 1000}, nil); code != 200 || !s.m.Off() {
		t.Fatalf("saved without the switch: %d, off %v", code, s.m.Off())
	}

	if v := put(false); v.Off || len(v.Listening) == 0 {
		t.Fatalf("turned on: %+v", v)
	}
	for _, id := range []string{"live", "second"} {
		if _, _, ok := s.m.lookup(id); !ok {
			t.Fatalf("station %s does not run after turning the radio on", id)
		}
	}
	addr, _ = s.addrs()
	src := startSource(t, addr, "live", "secret-a", 1)
	defer src.close()
	waitFor(t, "the source on the air", func() bool { return s.live("live").OnAir })
}
