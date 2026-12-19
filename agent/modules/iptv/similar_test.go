package iptv

import (
	"strings"
	"testing"
)

func TestSimilarNames(t *testing.T) {
	services := map[string]string{
		"once": "Canal Once HD", "espn": "ESPN", "espn2": "ESPN 2", "c5": "Canal 5", "c7": "Canal 7",
		"dk": "Discovery Kids", "dc": "Discovery Channel", "tele": "Teleantioquia", "hbo": "HBO Family",
	}
	cases := map[string]string{
		"MX: Canal Once":      "once",
		"|MX| CANAL ONCE FHD": "once",
		"ESPN 2 HD":           "espn2",
		"ESPN":                "espn",
		"Canal 5 MX":          "c5",
		"Discovery Kid":       "dk",
		"Tele Antioquia":      "tele",
		"HBO Familia":         "hbo",
		"Canal 9":             "", // the number decides: neither 5 nor 7
		"Discovery":           "", // as much like Kids as like Channel
		"Cartoon Network":     "",
	}
	for name, want := range cases {
		picks := matchSimilar([]string{name}, services)
		got := ""
		if len(picks) == 1 {
			got = picks[0].service
		}
		if got != want {
			t.Errorf("%q: got %q, want %q", name, got, want)
		}
	}
	// Each service goes once, to the stream most like it.
	picks := matchSimilar([]string{"Canal Onc", "MX: Canal Once"}, map[string]string{"once": "Canal Once HD"})
	if len(picks) != 1 || picks[0].stream != 1 {
		t.Fatalf("one service, two streams: %+v", picks)
	}
}

func TestImportReviewsSimilarAndManual(t *testing.T) {
	m, _ := newModule(t)
	data := strings.Replace(dump, "(502,1,'[7]','Canal que no existe','',NULL)", "(502,1,'[7]','MX: Canal Locál','',NULL),(503,1,'[7]','Otro canal','',NULL)", 1)
	rep, err := m.Import(ImportRequest{Data: data, DryRun: true})
	if err != nil {
		t.Fatal(err)
	}
	if rep.Matches["502"] != "canal-local" || len(rep.Unmatched) != 1 || rep.Unmatched[0].ID != "503" {
		t.Fatalf("similar name: %+v", rep)
	}
	if len(rep.Review) != 2 || rep.Review[0].Why != "similar" || rep.Review[0].Score < 75 || rep.Review[1].ID != "503" || rep.Review[1].Service != "" {
		t.Fatalf("review: %+v", rep.Review)
	}
	// By hand: a stream left out ("-") stays out; one given a service is reported as chosen.
	rep, err = m.Import(ImportRequest{Data: data, DryRun: true, Map: map[string]string{"502": "-", "503": "canal-local"}})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := rep.Matches["502"]; ok || rep.Matches["503"] != "canal-local" {
		t.Fatalf("manual: %+v", rep.Matches)
	}
	if len(rep.Review) != 2 || rep.Review[0].Why != "manual" || rep.Review[0].Service != "" || rep.Review[1].Why != "manual" || rep.Review[1].Service != "canal-local" {
		t.Fatalf("manual review: %+v", rep.Review)
	}
}
