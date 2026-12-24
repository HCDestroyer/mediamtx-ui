package radio

import (
	"encoding/base64"
	"os"
	"slices"
	"testing"
)

func upload(name string, data []byte) map[string]string {
	return map[string]string{"name": name, "data": base64.StdEncoding.EncodeToString(data)}
}

// A list plays its files one after another with their names, and changes without leaving the air.
func TestHoldList(t *testing.T) {
	s := newSuite(t)
	st := s.station("live")
	const url = "/api/v1/radio/stations/live/holds"
	var list []HoldFile
	for i, name := range []string{"Uno.mp3", "temas/Grupo_-_Dos.mp3", "Tres.mp3"} {
		if code := s.call("POST", url, upload(name, mp3Frames(byte(i+1), 40)), &list); code != 200 || len(list) != i+1 { // about a second
			t.Fatalf("add %s: %d %v", name, code, list)
		}
	}
	if code := s.call("POST", url, upload("x.aac", aacTrack()), nil); code != 400 {
		t.Fatalf("another format: %d", code)
	}
	waitFor(t, "on the air", func() bool { return s.live("live").Input == "hold" })
	addr, _ := s.addrs()
	p := listen(t, addr, "live", false)
	for _, b := range []byte{1, 2, 3, 1} {
		p.until(t, b)
	}
	if v := s.live("live"); v.Switches != 1 {
		t.Fatalf("the air was cut: %+v", v)
	}
	waitFor(t, "the second one's title", func() bool { return s.live("live").Title == "Grupo - Dos" })

	// The one that plays leaves the list: the next follows at once, on the same air.
	if code := s.call("DELETE", url+"/"+list[1].ID, nil, nil); code != 204 {
		t.Fatalf("delete: %d", code)
	}
	waitFor(t, "the third one", func() bool { return s.live("live").Title == "Tres" })
	if _, err := os.Stat(s.m.holdPath("live", list[1].ID)); err == nil {
		t.Fatal("the file is still there")
	}
	if code := s.call("PUT", url, map[string]any{"order": []string{list[2].ID}}, nil); code != 400 {
		t.Fatalf("an order without all: %d", code)
	}
	var out []HoldFile
	if code := s.call("PUT", url, map[string]any{"order": []string{list[2].ID, list[0].ID}}, &out); code != 200 || out[0].ID != list[2].ID {
		t.Fatalf("order: %d %v", code, out)
	}
	// Saving the station keeps the list, whatever the body says.
	st.HoldTitle, st.Holds = "Ya volvemos", nil
	var saved Station
	if code := s.call("PUT", "/api/v1/radio/stations/live", st, &saved); code != 200 || len(saved.Holds) != 2 || saved.Hold != "Uno.mp3" {
		t.Fatalf("save: %d %+v", code, saved)
	}
	waitFor(t, "the station's own title", func() bool { return s.live("live").Title == "Ya volvemos" })
	if v := s.live("live"); v.Switches != 1 {
		t.Fatalf("the air was cut: %+v", v)
	}
	if code := s.call("DELETE", "/api/v1/radio/stations/live", nil, nil); code != 204 {
		t.Fatal(code)
	}
	for _, f := range out {
		if _, err := os.Stat(s.m.holdPath("live", f.ID)); err == nil {
			t.Fatal("a file outlives its station")
		}
	}
}

func aacTrack() []byte {
	var b []byte
	for range 60 {
		b = append(b, adtsFrame(200, 7)...)
	}
	return b
}

func TestHoldShuffle(t *testing.T) {
	h := &holdRun{at: -1}
	st := Station{HoldShuffle: true, Holds: []HoldFile{{ID: "a"}, {ID: "b"}, {ID: "c"}, {ID: "d"}}}
	h.set(st)
	last := ""
	for range 50 {
		var round []string
		for range st.Holds {
			f, _ := h.next()
			if f.ID == last {
				t.Fatal("the same one twice in a row")
			}
			last = f.ID
			round = append(round, f.ID)
		}
		slices.Sort(round)
		if len(slices.Compact(round)) != 4 {
			t.Fatalf("a round without all: %v", round)
		}
	}
}

// The single waiting audio of older agents becomes the list's first file, where they still find it.
func TestHoldFromOlderAgent(t *testing.T) {
	m := &Module{dir: t.TempDir()}
	if err := writeHold(m.holdPath("live", holdFirst), mp3Frames(4, 80)); err != nil {
		t.Fatal(err)
	}
	m.st.Stations = []Station{{ID: "live", Hold: "espera.mp3"}, {ID: "other"}}
	m.adoptHoldsLocked()
	h := m.st.Stations[0].Holds
	if len(h) != 1 || h[0].Name != "espera.mp3" || h[0].Format != FormatMP3 || h[0].Seconds < 1 || m.st.Stations[1].Holds != nil {
		t.Fatalf("%+v", m.st.Stations)
	}
	if (HoldFile{Name: `C:\musica\Grupo_-_Tema 2.0.mp3`}).title() != "Grupo - Tema 2.0" {
		t.Fatal("title")
	}
}
