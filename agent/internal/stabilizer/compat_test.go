package stabilizer

import (
	"strings"
	"testing"

	"nodo/agent/internal/ts"
)

func prog(streams ...ts.Stream) *ts.Program {
	return &ts.Program{Number: 1, PMTPID: 4000, Streams: streams}
}

func profile3() Profile {
	return Profile{ServiceID: 100, PMTPID: 4096, Streams: []OutStream{
		{PID: 256, Selector: Selector{Kind: ts.KindVideo}},
		{PID: 257, Selector: Selector{Kind: ts.KindAudio, Lang: "spa"}},
		{PID: 258, Selector: Selector{Kind: ts.KindAudio, Lang: "eng"}},
	}}
}

func TestCheckClasses(t *testing.T) {
	v := ts.Stream{PID: 1000, Kind: ts.KindVideo}
	spa := ts.Stream{PID: 1001, Kind: ts.KindAudio, Lang: "spa"}
	eng := ts.Stream{PID: 1002, Kind: ts.KindAudio, Lang: "eng"}
	fra := ts.Stream{PID: 1003, Kind: ts.KindAudio, Lang: "fra"}

	if c := Check(profile3(), nil, nil); c.State != CompatUnknown {
		t.Fatalf("no program: %+v", c)
	}
	c := Check(profile3(), prog(v, spa, eng), nil)
	if c.State != CompatOK || c.Fed != 3 || len(c.Missing) != 0 || len(c.Map) != 3 {
		t.Fatalf("full input: %+v", c)
	}
	c = Check(profile3(), prog(v, spa), nil)
	if c.State != CompatMissing || c.Fed != 2 || len(c.Missing) != 1 || c.Missing[0].OutPID != 258 || c.Missing[0].Lang != "eng" {
		t.Fatalf("one audio missing must be partial and name it: %+v", c)
	}
	c = Check(profile3(), prog(spa, eng), nil)
	if c.State != CompatMissing || len(c.Missing) != 1 || c.Missing[0].OutPID != 256 {
		t.Fatalf("no video is just a missing stream, not a different class: %+v", c)
	}
	if c = Check(profile3(), prog(ts.Stream{PID: 5, Kind: ts.KindData}), nil); c.State != CompatEmpty || c.Fed != 0 {
		t.Fatalf("nothing to feed: %+v", c)
	}
	// PID numbers and the order of the streams never matter: the stabilizer rewrites them.
	odd := prog(ts.Stream{PID: 8000, Kind: ts.KindAudio, Lang: "eng"}, ts.Stream{PID: 33, Kind: ts.KindAudio, Lang: "spa"}, ts.Stream{PID: 7000, Kind: ts.KindVideo})
	if c = Check(profile3(), odd, nil); c.State != CompatOK {
		t.Fatalf("other PIDs and another order must be ok: %+v", c)
	}
	// Other languages are not a match, but the rules can name the PIDs.
	c = Check(profile3(), prog(v, fra, ts.Stream{PID: 1004, Kind: ts.KindAudio, Lang: "deu"}), nil)
	if c.State != CompatMissing {
		t.Fatalf("other languages: %+v", c)
	}
	rules := []MapRule{{OutPID: 257, InPID: 1003}, {OutPID: 258, InPID: 1004}}
	c = Check(profile3(), prog(v, fra, ts.Stream{PID: 1004, Kind: ts.KindAudio, Lang: "deu"}), rules)
	if c.State != CompatOK {
		t.Fatalf("rules by PID must fit it: %+v", c)
	}
	byOut := map[uint16]uint16{}
	for _, l := range c.Map {
		byOut[l.OutPID] = l.InPID
	}
	if byOut[257] != 1003 || byOut[258] != 1004 || byOut[256] != 1000 {
		t.Fatalf("wrong links: %v", byOut)
	}
	// A rule by kind, language and index.
	two := prog(v, ts.Stream{PID: 1001, Kind: ts.KindAudio, Lang: "eng"}, ts.Stream{PID: 1002, Kind: ts.KindAudio, Lang: "eng"})
	c = Check(profile3(), two, []MapRule{{OutPID: 257, Lang: "eng", Index: 1}, {OutPID: 258, Lang: "eng", Index: 0}})
	if c.State != CompatOK {
		t.Fatalf("selector rules: %+v", c)
	}
	// A rule whose PID the input does not carry leaves the PID empty.
	c = Check(profile3(), prog(v, spa, eng), []MapRule{{OutPID: 257, InPID: 9999}})
	if c.State != CompatMissing || c.Missing[0].OutPID != 257 {
		t.Fatalf("a rule to a PID that is not there: %+v", c)
	}
	// Audio only profile.
	radio := Profile{ServiceID: 1, PMTPID: 4096, Streams: []OutStream{
		{PID: 257, Selector: Selector{Kind: ts.KindAudio, Lang: "spa"}}, {PID: 258, Selector: Selector{Kind: ts.KindAudio, Lang: "eng"}}}}
	if c = Check(radio, prog(spa), nil); c.State != CompatMissing {
		t.Fatalf("radio: %+v", c)
	}
}

func TestValidateRules(t *testing.T) {
	p := profile3()
	good := []MapRule{{OutPID: 257, InPID: 1003}, {OutPID: 258, Lang: "deu"}, {OutPID: 256, Kind: ts.KindVideo, Index: 1}}
	if err := ValidateRules(good, p); err != nil {
		t.Fatal(err)
	}
	bad := map[string][]MapRule{
		"not in profile": {{OutPID: 999, InPID: 1003}},
		"twice":          {{OutPID: 257, InPID: 1003}, {OutPID: 257, InPID: 1004}},
		"same input pid": {{OutPID: 257, InPID: 1003}, {OutPID: 258, InPID: 1003}},
		"pid range":      {{OutPID: 257, InPID: 9000}},
		"both":           {{OutPID: 257, InPID: 1003, Lang: "eng"}},
		"empty":          {{OutPID: 257}},
		"kind":           {{OutPID: 257, Kind: "x"}},
		"lang":           {{OutPID: 257, Lang: "english"}},
		"index":          {{OutPID: 257, Lang: "eng", Index: 99}},
	}
	for name, rules := range bad {
		if err := ValidateRules(rules, p); err == nil {
			t.Errorf("%s: must be rejected", name)
		} else if strings.Contains(err.Error(), "http") {
			t.Errorf("%s: odd message %v", name, err)
		}
	}
}
