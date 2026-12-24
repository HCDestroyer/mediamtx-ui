package playout

import (
	"context"
	"encoding/binary"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestMarks(t *testing.T) {
	ff := ffmpegOr(t)
	dir := t.TempDir()
	music := filepath.Join(dir, "music")
	_ = os.MkdirAll(music, 0o755)
	one, two := filepath.Join(music, "uno.mp3"), filepath.Join(music, "dos.mp3")
	tone(t, ff, one, 500, 12, 2, 0, 0.3, "A", "Uno")
	tone(t, ff, two, 900, 8, 0, 0, 0.3, "B", "Dos")
	libPath := filepath.Join(dir, "library.json")
	lib, _ := OpenLibrary(libPath, ff)
	_ = lib.SetFolders([]string{music})
	lib.Scan(context.Background(), true)
	p := NewPlayer(context.Background(), lib, ff, filepath.Join(dir, "auto.json"), nil)
	defer p.Close()
	_ = p.SetMode(ModeAssisted)

	// The waveform shows the two seconds of silence, and measures the track on the way.
	w, err := p.Wave(context.Background(), one)
	if err != nil || !w.Track.Analyzed || w.Step != 0.02 || math.Abs(w.Length-12) > 0.2 {
		t.Fatalf("wave %v: length %.2f step %v", err, w.Length, w.Step)
	}
	if got := len(w.Peaks); math.Abs(float64(got)*w.Step-w.Length) > 0.05 || w.Peaks[50] > 2 || w.Peaks[200] < 45 || w.Peaks[200] > 62 {
		t.Fatalf("%d peaks, silence %d, tone %d", got, w.Peaks[50], w.Peaks[200])
	}
	if _, err := p.Wave(context.Background(), filepath.Join(dir, "auto.json")); err != ErrNoTrack {
		t.Fatalf("a file outside the library: %v", err)
	}

	for _, m := range []Marks{{In: -1, Mix: 5, Out: 6}, {In: 5, Mix: 5.5, Out: 9}, {In: 1, Mix: 6, Out: 5}, {In: 0, Mix: 5, Out: 40},
		{In: 1, Mix: 5, Out: 6, Trim: 20}, {In: math.NaN(), Mix: 5, Out: 6}} {
		if _, err := p.SetMarks(one, &m); err == nil {
			t.Fatalf("taken: %+v", m)
		}
	}
	if _, err := p.Add(one, -1); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Add(two, -1); err != nil {
		t.Fatal(err)
	}
	if _, err := p.SetMarks(one, &Marks{In: 3, Mix: 4.2, Out: 4.7, Trim: -3}); err != nil {
		t.Fatal(err)
	}
	q := p.Status().Queue
	if q[0].Track.Marks == nil || math.Abs(q[1].ETA-1.2) > 0.01 {
		t.Fatalf("the queue did not take them: %+v", q)
	}

	// On the air the next track comes in at the mix mark: 1.2 s after the start at 3 s.
	src := p.Source()
	defer src.Close()
	p.Play()
	second := -1.0
	for start := time.Now(); time.Since(start) < 4*time.Second && second < 0; {
		if _, err := src.Read(); err != nil {
			t.Fatal(err)
		}
		st := p.Status()
		if st.Now != nil && st.Now.Track.Path == one {
			if st.Now.Pos < 3 {
				t.Fatalf("it started at %.2f", st.Now.Pos)
			}
			if st.Now.Fading {
				second = st.Now.Pos
			}
		}
	}
	if math.Abs(second-4.2) > 0.12 {
		t.Fatalf("the next one came in at %.2f", second)
	}

	// They are kept, also when the folder is read again after only the file's tags changed.
	later := time.Now().Add(time.Hour)
	_ = os.Chtimes(one, later, later)
	again, _ := OpenLibrary(libPath, ff)
	again.Scan(context.Background(), true)
	if tr, _ := again.Track(one); tr.Marks == nil || tr.Marks.In != 3 || tr.Mod != later.Unix() {
		t.Fatalf("after reading again: %+v", tr)
	}
	if tr, err := p.SetMarks(one, nil); err != nil || tr.Marks != nil {
		t.Fatalf("back to the measured ones: %+v %v", tr, err)
	}
	if in, _, _ := w.Track.points(); in < 1.8 || in > 2.1 {
		t.Fatalf("measured start %.2f", in)
	}
}

func TestPreviewSoundsAsOnTheAir(t *testing.T) {
	ff := ffmpegOr(t)
	dir := t.TempDir()
	f := filepath.Join(dir, "uno.mp3")
	tone(t, ff, f, 500, 10, 0, 0, 0.3, "A", "Uno")
	lib, _ := OpenLibrary(filepath.Join(dir, "library.json"), ff)
	_ = lib.SetFolders([]string{dir})
	lib.Scan(context.Background(), true)
	p := NewPlayer(context.Background(), lib, ff, filepath.Join(dir, "auto.json"), nil)
	defer p.Close()
	peak := func(b []byte, from, to float64) float64 {
		v := 0.0
		for i := 44 + int(from*Rate)*4; i < 44+int(to*Rate)*4; i += 2 {
			v = max(v, math.Abs(float64(int16(binary.LittleEndian.Uint16(b[i:])))/32767))
		}
		return v
	}
	// From 4 s, fading from 5 to 7: full, half way at 6, and it ends at 7.
	b, err := p.Preview(context.Background(), f, Clip{From: 4, Len: 10, Trim: -6, Mix: 5, Out: 7})
	if err != nil || len(b) != 44+3*Rate*4 {
		t.Fatalf("%v, %d bytes", err, len(b))
	}
	full := peak(b, 0.2, 0.8) // the mono file is 0.3; each side of the stereo gets it 3 dB down, then the -6 dB
	if math.Abs(full-0.3*0.707/2) > 0.015 || math.Abs(peak(b, 2, 2.01)/full-0.5) > 0.05 || peak(b, 2.98, 3) > 0.02 {
		t.Fatalf("full %.3f, half way %.3f, end %.3f", full, peak(b, 2, 2.01), peak(b, 2.98, 3))
	}
	if b, err := p.Preview(context.Background(), f, Clip{From: 9, Len: 5}); err != nil || math.Abs(float64(len(b)-44)/4/Rate-1) > 0.1 {
		t.Fatalf("past the end: %v, %d bytes", err, len(b))
	}
	if _, err := p.Preview(context.Background(), f, Clip{From: math.NaN(), Len: 5}); err == nil {
		t.Fatal("NaN was taken")
	}
}

func TestTrimNeverClips(t *testing.T) {
	tr := Track{Analysis: Analysis{Analyzed: true, Gain: -4, Peak: -2}}
	for trim, want := range map[float64]float64{0: -4, -3: -7, 3: -1, 12: 2} {
		tr.Marks = &Marks{Trim: trim}
		if got := tr.gainDB(); got != want {
			t.Errorf("trim %v: %v, want %v", trim, got, want)
		}
	}
}
