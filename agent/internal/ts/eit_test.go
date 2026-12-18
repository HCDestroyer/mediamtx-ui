package ts

import (
	"testing"
	"time"
)

// buildEIT makes a present/following section of one event, as a broadcaster sends it.
func buildEIT(service uint16, version, number byte, start time.Time, dur time.Duration, name, text []byte) []byte {
	toBCD := func(v int) byte { return byte(v/10<<4 | v%10) }
	mjd := int(start.Unix()/86400) + 40587
	desc := append([]byte{0x4D, 0, 's', 'p', 'a', byte(len(name))}, name...)
	desc = append(append(desc, byte(len(text))), text...)
	desc[1] = byte(len(desc) - 2)
	ev := []byte{0x12, 0x34, byte(mjd >> 8), byte(mjd), toBCD(start.Hour()), toBCD(start.Minute()), toBCD(start.Second()),
		toBCD(int(dur.Hours())), toBCD(int(dur.Minutes()) % 60), toBCD(int(dur.Seconds()) % 60), 0x80 | byte(len(desc)>>8), byte(len(desc))}
	ev = append(ev, desc...)
	sec := []byte{TableEITPF, 0, 0, byte(service >> 8), byte(service), 0xC1 | version<<1, number, 1, 0, 1, 0, 2, 1, TableEITPF}
	sec = append(sec, ev...)
	return withCRC(sec)
}

func TestParseEIT(t *testing.T) {
	start := time.Date(2026, 12, 17, 21, 30, 0, 0, time.UTC)
	sec := buildEIT(7, 3, 0, start, 95*time.Minute, []byte("Pel\xC2icula de la noche"), []byte("\x15Acción en Espa\xc3\xb1a"))
	s, err := ParseEIT(sec)
	if err != nil {
		t.Fatal(err)
	}
	if s.Service != 7 || s.Version != 3 || s.Number != 0 || len(s.Events) != 1 {
		t.Fatalf("%+v", s)
	}
	e := s.Events[0]
	if !e.Start.Equal(start) || e.Duration != 95*time.Minute || e.Lang != "spa" || e.Name != "Película de la noche" || e.Text != "Acción en España" {
		t.Fatalf("%+v", e)
	}
}

func TestDVBText(t *testing.T) {
	for _, c := range []struct {
		in   string
		want string
	}{
		{"Espa\xC4na: f\xC3utbol", "España: fûtbol"},
		{"Ni\xC4no \xC8u", "Niño ü"},
		{"\x05Fran\xe7ais", "Français"},                       // ISO 8859-9
		{"\x10\x00\x01Ca\xf1\xf3n", "Cañón"},                  // ISO 8859-1 by number
		{"Primera\x8Alinea\x86 \x87fin", "Primera linea fin"}, // line break, emphasis codes
		{"\x11\x00A\x00\xf1", "Añ"},
		{"El Chapul\xedn Colorado", "El Chapulín Colorado"}, // Latin-1 sent without its table byte
		{"Pel\xedcula: Mam\xe1 y pap\xe1", "Película: Mamá y papá"},
		{"CAF\xc9 \xc1RABE", "CAFÉ ÁRABE"},             // 0xC1 followed by a letter-less space: not a 6937 accent
		{"\xC1rea grande", "\u00c1rea grande"},         // Latin-1 Á before a consonant: no letter "r with grave"
		{"\xC2Area y m\xC2as", "\u00c1rea y m\u00e1s"}, // 6937 acute accents
		{"", ""},
	} {
		if got := DVBText([]byte(c.in)); got != c.want {
			t.Errorf("%q: %q, want %q", c.in, got, c.want)
		}
	}
}

func TestEITReaderFollowsItsService(t *testing.T) {
	now := time.Date(2026, 12, 17, 20, 0, 0, 0, time.UTC)
	r := NewEITReader(7)
	var cc byte
	feed := func(sec []byte) bool {
		changed := false
		for _, p := range SectionPackets(PIDEIT, sec, &cc) {
			changed = r.Feed(p) || changed
		}
		return changed
	}
	long := make([]byte, 240) // the section spans two packets
	for i := range long {
		long[i] = 'a' + byte(i%26)
	}
	if feed(buildEIT(9, 0, 0, now, time.Hour, []byte("Otro canal"), nil)) {
		t.Fatal("another service's event changed this one")
	}
	if !feed(buildEIT(7, 0, 0, now, time.Hour, []byte("Noticias"), long)) || !feed(buildEIT(7, 0, 1, now.Add(time.Hour), time.Hour, []byte("Deportes"), nil)) {
		t.Fatal("no change")
	}
	if feed(buildEIT(7, 0, 0, now, time.Hour, []byte("Noticias"), long)) {
		t.Fatal("the same version again is no change")
	}
	nn := r.Current()
	if nn.Now == nil || nn.Now.Name != "Noticias" || len(nn.Now.Text) != 240 || nn.Next == nil || nn.Next.Name != "Deportes" {
		t.Fatalf("%+v %+v", nn.Now, nn.Next)
	}
	if !feed(buildEIT(7, 1, 0, now.Add(time.Hour), time.Hour, []byte("Deportes"), nil)) || r.Current().Now.Name != "Deportes" {
		t.Fatal("a new version did not replace the present event")
	}
}
