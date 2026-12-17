package stabilizer

import (
	"bytes"
	"testing"

	"nodo/agent/internal/ts"
)

// untagged is an audio stream without any language, as ffmpeg muxes a file whose track has none.
func untagged(pid uint16) ts.Stream {
	return ts.Stream{PID: pid, Type: 0x0F, Kind: ts.KindAudio, Codec: "aac"}
}

// ac3NoLang is an AC-3 audio that carries its own descriptor but no language.
func ac3NoLang(pid uint16) ts.Stream {
	return ts.Stream{PID: pid, Type: 0x06, Kind: ts.KindAudio, Codec: "ac3", Descriptors: []byte{0x6A, 0x01, 0x00}}
}

// oneAudio is a profile with a video and an audio that takes whatever audio comes.
func oneAudio(outLang string) Profile {
	return Profile{ServiceID: 100, PMTPID: 4096, Streams: []OutStream{
		{PID: 256, Selector: Selector{Kind: ts.KindVideo}},
		{PID: 257, Selector: Selector{Kind: ts.KindAudio}, OutLang: outLang},
	}}
}

func pmtDesc(t *testing.T, r *run, pid uint16) []byte {
	t.Helper()
	r.advance(psiInterval)
	for _, es := range r.lastPMT(t).Streams {
		if es.PID == pid {
			return es.Descriptors
		}
	}
	t.Fatalf("pid %d not in the PMT", pid)
	return nil
}

func mapping(r *run, pid uint16) MapEntry {
	for _, m := range r.s.Mapping() {
		if m.OutPID == pid {
			return m
		}
	}
	return MapEntry{}
}

func TestChosenLanguageIsWrittenForAnUntaggedAudio(t *testing.T) {
	r := newRun(t, oneAudio("spa"))
	r.s.SetProgram(program(1331, video(1331), untagged(1332)), false)
	if got := ts.Language(pmtDesc(t, r, 257)); got != "spa" {
		t.Fatalf("PMT language %q, want spa", got)
	}
	if m := mapping(r, 257); m.Lang != "spa" || m.SrcLang != "" || m.InPID != 1332 {
		t.Fatalf("mapping %+v", m)
	}
}

func TestChosenLanguageReplacesTheSourceOne(t *testing.T) {
	r := newRun(t, oneAudio("spa"))
	r.s.SetProgram(program(1331, video(1331), audio(1332, "eng")), false)
	d := pmtDesc(t, r, 257)
	if got := ts.Language(d); got != "spa" {
		t.Fatalf("PMT language %q, want spa", got)
	}
	if bytes.Count(d, []byte{0x0A}) != 1 {
		t.Fatalf("one language descriptor expected: %x", d)
	}
	if m := mapping(r, 257); m.Lang != "spa" || m.SrcLang != "eng" {
		t.Fatalf("mapping %+v", m)
	}
}

func TestOtherDescriptorsSurviveTheLanguage(t *testing.T) {
	r := newRun(t, oneAudio("por"))
	r.s.SetProgram(program(1331, video(1331), ac3NoLang(1332)), false)
	d := pmtDesc(t, r, 257)
	if ts.Language(d) != "por" || !bytes.Contains(d, []byte{0x6A, 0x01, 0x00}) {
		t.Fatalf("descriptors %x: want the AC-3 descriptor and por", d)
	}
}

func TestNoLanguageRemovesTheSourceOne(t *testing.T) {
	r := newRun(t, oneAudio(LangNone))
	r.s.SetProgram(program(1331, video(1331), audio(1332, "eng")), false)
	if d := pmtDesc(t, r, 257); ts.Language(d) != "" {
		t.Fatalf("language must be gone: %x", d)
	}
	if m := mapping(r, 257); m.Lang != "" || m.SrcLang != "eng" {
		t.Fatalf("mapping %+v", m)
	}
}

func TestEmptyOutputLanguageFollowsTheSource(t *testing.T) {
	r := newRun(t, oneAudio(""))
	r.s.SetProgram(program(1331, video(1331), audio(1332, "ita")), false)
	if got := ts.Language(pmtDesc(t, r, 257)); got != "ita" {
		t.Fatalf("PMT language %q, want the source's ita", got)
	}
	r.s.SetProgram(program(1331, video(1331), untagged(1333)), false)
	if d := pmtDesc(t, r, 257); len(d) != 0 {
		t.Fatalf("an untagged source with nothing chosen stays untagged: %x", d)
	}
}

func TestSelectorLanguageFillsASourceWithoutOne(t *testing.T) {
	// The profile asks for "spa" with fallback: an AC-3 track without language takes 257 and goes out as spa, even
	// though it has a descriptor of its own (before, only a track with no descriptor at all got the language).
	r := newRun(t, profile)
	r.s.SetProgram(program(1331, video(1331), ac3NoLang(1332)), false)
	if d := pmtDesc(t, r, 257); ts.Language(d) != "spa" || !bytes.Contains(d, []byte{0x6A, 0x01, 0x00}) {
		t.Fatalf("descriptors %x", d)
	}
}

func TestInputRuleLanguageWinsOverTheProfile(t *testing.T) {
	r := newRun(t, oneAudio("spa"))
	r.s.SetRules([]MapRule{{OutPID: 257, OutLang: "eng"}})
	r.s.SetProgram(program(1331, video(1331), untagged(1332)), false)
	if got := ts.Language(pmtDesc(t, r, 257)); got != "eng" {
		t.Fatalf("PMT language %q, want the input's eng", got)
	}
	// A rule that only names the language leaves the choice of stream to the profile.
	if m := mapping(r, 257); m.InPID != 1332 || m.State != StateOK {
		t.Fatalf("mapping %+v", m)
	}
	// Another input without that rule: back to the profile's language.
	r.s.SetRules(nil)
	r.s.SetProgram(program(1331, video(1331), untagged(1332)), true)
	if got := ts.Language(pmtDesc(t, r, 257)); got != "spa" {
		t.Fatalf("PMT language %q, want the profile's spa", got)
	}
}

func TestLanguageOnlyRuleDoesNotChangeTheChoice(t *testing.T) {
	p := profile3()
	prog := prog(video(1001), audio(1002, "spa"), audio(1003, "eng"))
	without := Check(p, prog, nil)
	with := Check(p, prog, []MapRule{{OutPID: 257, OutLang: "cat"}})
	if len(without.Map) != len(with.Map) {
		t.Fatalf("%+v vs %+v", without, with)
	}
	for i := range without.Map {
		if without.Map[i] != with.Map[i] {
			t.Fatalf("%+v vs %+v", without.Map, with.Map)
		}
	}
}

func TestChangingTheLanguageBumpsThePMTVersion(t *testing.T) {
	r := newRun(t, oneAudio("spa"))
	r.s.SetProgram(program(1331, video(1331), untagged(1332)), false)
	pmtDesc(t, r, 257)
	v := r.s.PMTVersion()
	if err := r.s.SetProfile(oneAudio("eng")); err != nil {
		t.Fatal(err)
	}
	if got := ts.Language(pmtDesc(t, r, 257)); got != "eng" {
		t.Fatalf("PMT language %q after the change", got)
	}
	if r.s.PMTVersion() == v {
		t.Fatal("the PMT version must change with its content")
	}
}

func TestOutputLanguageValidation(t *testing.T) {
	for _, bad := range []string{"es", "SPA", "spañ", "en1", "zz9"} {
		if err := oneAudio(bad).Validate(); err == nil {
			t.Errorf("profile outLang %q must be rejected", bad)
		}
		if err := ValidateRules([]MapRule{{OutPID: 257, OutLang: bad}}, profile3()); err == nil {
			t.Errorf("rule outLang %q must be rejected", bad)
		}
	}
	for _, good := range []string{"", "spa", "und", LangNone} {
		if err := oneAudio(good).Validate(); err != nil {
			t.Errorf("profile outLang %q: %v", good, err)
		}
	}
	if err := ValidateRules([]MapRule{{OutPID: 257, OutLang: "spa"}, {OutPID: 258, InPID: 1003, OutLang: LangNone}}, profile3()); err != nil {
		t.Fatal(err)
	}
	if err := ValidateRules([]MapRule{{OutPID: 257}}, profile3()); err == nil {
		t.Fatal("a rule with nothing must still be rejected")
	}
}
