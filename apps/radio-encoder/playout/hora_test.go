package playout

import (
	"bytes"
	"context"
	"io"
	"maps"
	"math"
	"slices"
	"strings"
	"testing"
	"time"
)

// TestTimeVoice: every minute of the day has its two pieces, in their order and inside the file.
func TestTimeVoice(t *testing.T) {
	voices := slices.Sorted(maps.Keys(hours()))
	if !slices.Contains(voices, VoiceMan) {
		t.Fatal("the man's voice is missing: it is the one of every booth until another is chosen")
	}
	for i := range len(voices) * 24 * 60 {
		voice := voices[i/(24*60)]
		if n := len(hours()[voice]); n != 24+60 {
			t.Fatalf("%s: %d pieces", voice, n)
		}
		at := time.Date(2026, 1, 1, 0, i, 0, 0, time.Local)
		s := timeTrack(at, voice).say
		if s[0][1] < 0.5 || s[1][1] < 0.3 || s[1][0] < s[0][0]+s[0][1] || s[0][1]+s[1][1] > 8 {
			t.Fatalf("%s: %v", at.Format("15:04"), s)
		}
	}
}

// TestTimeVoiceIsLevel measures what is said, as a file would be, at some times of the day.
func TestTimeVoiceIsLevel(t *testing.T) {
	ff := ffmpegOr(t)
	voices, times := slices.Sorted(maps.Keys(hours())), [][2]int{{0, 0}, {1, 1}, {10, 30}, {13, 59}, {23, 45}}
	for i := range len(voices) * len(times) {
		voice, hhmm := voices[i/len(times)], times[i%len(times)]
		tr := timeTrack(time.Date(2026, 1, 1, hhmm[0], hhmm[1], 0, 0, time.Local), voice)
		cmd := timeCommand(context.Background(), ff, voice)
		out, err := cmd.StdoutPipe()
		if err != nil {
			t.Fatal(err)
		}
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		pcm, err := io.ReadAll(sayReader(out, tr.say))
		_, _ = io.Copy(io.Discard, out)
		if err := cmd.Wait(); err != nil {
			t.Fatal(err)
		}
		if secs := float64(len(pcm)) / (Rate * Channels * 4); err != nil || math.Abs(secs-tr.Duration) > 0.01 {
			t.Fatalf("%v: %.3f s of %.3f, %v", hhmm, secs, tr.Duration, err)
		}
		m := newAnalyzer()
		if err := m.read(bytes.NewReader(pcm)); err != nil {
			t.Fatal(err)
		}
		a := m.result()
		t.Logf("%s %v %.2f s, %.1f LUFS, peak %.1f", voice, hhmm, tr.Duration, a.LUFS, a.Peak)
		if off := a.LUFS + tr.Gain - TargetLUFS; math.Abs(off) > 1.5 || a.Peak+tr.Gain > 0 {
			t.Errorf("%v: %.1f LUFS and %.1f dB of gain, peak %.1f", hhmm, a.LUFS, tr.Gain, a.Peak)
		}
	}
}

func TestSayTime(t *testing.T) {
	ff := ffmpegOr(t)
	p, src := newPlaying(t, ff, t.TempDir())
	readFor(t, src, 300*time.Millisecond, nil)
	// The booth's voice needs no folder; every hour at :00, over the music.
	e := Event{Name: "Hora", Time: "10:00", Every: 60, Action: ActTime, Over: true}
	if err := p.SetEvents([]Event{e}); err != nil {
		t.Fatal(err)
	}
	if err := p.SetEvents([]Event{{Time: "10:00", Every: 7, Action: ActTime}}); err == nil {
		t.Fatal("every 7 minutes was taken")
	}
	p.tickEvents(time.Date(2026, 12, 23, 15, 0, 5, 0, time.Local))
	if l := p.Events().Last; l == nil || l.Name != "Hora" || l.Error != "" {
		t.Fatalf("last %+v", l)
	}
	var said *Played
	readFor(t, src, 9*time.Second, func([]float32) {
		for _, x := range p.Status().Log {
			if x.Kind == KindTime {
				said = &x
			}
		}
	})
	if said == nil || !strings.HasPrefix(said.Name, "La hora (") {
		t.Fatalf("the time was not said: %+v", p.Status().Log)
	}
	p.mu.Lock()
	left, duck := len(p.cartsOn), p.duck
	p.mu.Unlock()
	if left != 0 || duck != 1 || p.Status().Now == nil || p.Status().Error != "" {
		t.Fatalf("after it: %d sounding, the music at %.2f, %+v", left, duck, p.Status())
	}
	// In the queue it comes after the song, and says the time it is then.
	it, err := p.Add(TimePath, 0)
	if err != nil || it.Track.Duration < 1 {
		t.Fatalf("%+v %v", it, err)
	}
	p.Next()
	readFor(t, src, 1500*time.Millisecond, nil)
	st := p.Status()
	if n := st.Next; n != nil {
		st.Now = n
	}
	if st.Now == nil || st.Now.Track.Path != TimePath || st.Now.Track.Name() != timeTrack(time.Now(), "").Name() && time.Now().Second() > 10 {
		t.Fatalf("now %+v", st.Now)
	}
}

func TestEventRepeats(t *testing.T) {
	at := func(d, h, m int) time.Time { return time.Date(2026, 12, d, h, m, 0, 0, time.Local) }
	half := Event{ID: "a", Time: "10:50", Every: 30, Action: ActTime, Days: []int{3}} // the 23rd is a Wednesday
	for when, due := range map[time.Time]bool{at(23, 10, 50): true, at(23, 0, 20): true, at(23, 23, 50): true, at(23, 10, 0): false,
		at(24, 10, 50): false} {
		if half.due(when) != due {
			t.Errorf("due at %s: %v", when, !due)
		}
	}
	for now, want := range map[time.Time]time.Time{at(23, 9, 0): at(23, 9, 20), at(23, 9, 20): at(23, 9, 50), at(23, 23, 50): at(30, 0, 20)} {
		if n := nextEvent([]Event{half}, now); n == nil || !n.At.Equal(want) {
			t.Errorf("after %s: %+v", now, n)
		}
	}
}

// TestTimeVoiceIsKept: the voice chosen is the one that speaks, also after opening the booth again.
func TestTimeVoiceIsKept(t *testing.T) {
	ff := ffmpegOr(t)
	p, _ := newPlaying(t, ff, t.TempDir())
	if v := p.TimeVoice().Voice; v != VoiceMan {
		t.Fatalf("first voice %q", v)
	}
	if err := p.SetTimeVoice(TimeVoice{Voice: "robot"}); err == nil {
		t.Fatal("an unknown voice was taken")
	}
	if _, ok := hours()[VoiceWoman]; !ok {
		if p.SetTimeVoice(TimeVoice{Voice: VoiceWoman}) == nil {
			t.Fatal("a voice the booth does not have was taken")
		}
		t.Skip("there is only one voice yet")
	}
	if err := p.SetTimeVoice(TimeVoice{Voice: VoiceWoman}); err != nil {
		t.Fatal(err)
	}
	if tr, err := p.resolve(TimePath); err != nil || tr.voice != VoiceWoman {
		t.Fatalf("%+v %v", tr, err)
	}
	var kept TimeVoice
	loadJSON(p.voicePath(), &kept)
	if kept.Voice != VoiceWoman {
		t.Fatalf("kept %+v", kept)
	}
}
