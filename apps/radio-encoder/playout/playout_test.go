package playout

import (
	"context"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func ffmpegOr(t *testing.T) string {
	t.Helper()
	ff, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("no ffmpeg")
	}
	return ff
}

// tone writes an MP3 of secs seconds: silence for lead seconds, then a tone at amp, fading out over its last fade
// seconds, with tags.
func tone(t *testing.T, ff, path string, hz, secs, lead, fade, amp float64, artist, title string) {
	t.Helper()
	expr := "sine=frequency=" + ftoa(hz) + ":duration=" + ftoa(secs-lead)
	filter := "volume=" + ftoa(amp*8) // lavfi's sine peaks at 1/8
	if fade > 0 {
		filter += ",afade=t=out:st=" + ftoa(secs-lead-fade) + ":d=" + ftoa(fade)
	}
	if lead > 0 {
		filter += ",adelay=" + ftoa(lead*1000) + ":all=1"
	}
	cmd := exec.Command(ff, "-hide_banner", "-loglevel", "error", "-y", "-f", "lavfi", "-i", expr, "-af", filter, "-ac", "2",
		"-ar", "48000", "-metadata", "artist="+artist, "-metadata", "title="+title, "-c:a", "libmp3lame", "-b:a", "128k", path)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("make %s: %v %s", path, err, out)
	}
}

func ftoa(v float64) string { return formatSeconds(v) }

func TestParseProbe(t *testing.T) {
	out := []byte(`Input #0, mp3, from 'a.mp3':
  Metadata:
    title           : Canción de prueba
    artist          : Los Ñandúes
    album           : Uno
  Duration: 00:03:21.45, start: 0.025057, bitrate: 128 kb/s
  Stream #0:0: Audio: mp3, 44100 Hz, stereo, fltp, 128 kb/s
    Metadata:
      title           : otro
At least one output file must be specified`)
	var tr Track
	if err := parseProbe(out, &tr); err != nil {
		t.Fatal(err)
	}
	if tr.Title != "Canción de prueba" || tr.Artist != "Los Ñandúes" || tr.Album != "Uno" || math.Abs(tr.Duration-201.45) > 0.001 {
		t.Fatalf("%+v", tr)
	}
	if tr.Name() != "Los Ñandúes - Canción de prueba" {
		t.Fatal(tr.Name())
	}
	if parseProbe([]byte("Invalid data found when processing input"), &tr) == nil {
		t.Fatal("not audio, no error")
	}
}

func TestScanAndAnalyze(t *testing.T) {
	ff := ffmpegOr(t)
	dir := t.TempDir()
	music := filepath.Join(dir, "música")
	_ = os.MkdirAll(filepath.Join(music, "sub"), 0o755)
	tone(t, ff, filepath.Join(music, "a.mp3"), 440, 8, 1, 2, 0.5, "Artista A", "Tema A")
	tone(t, ff, filepath.Join(music, "sub", "b.mp3"), 660, 4, 0, 0, 0.05, "Artista B", "Tema B")
	_ = os.WriteFile(filepath.Join(music, "notas.txt"), []byte("no"), 0o644)
	lib, err := OpenLibrary(filepath.Join(dir, "library.json"), ff)
	if err != nil {
		t.Fatal(err)
	}
	if err := lib.SetFolders([]string{filepath.Join(dir, "nada")}); err == nil {
		t.Fatal("a missing folder was taken")
	}
	if err := lib.SetFolders([]string{music}); err != nil {
		t.Fatal(err)
	}
	lib.Scan(context.Background(), true)
	st := lib.Status("", "", 0, 10)
	if st.Total != 2 || len(st.Tracks) != 2 || st.Tracks[0].Name() != "Artista A - Tema A" || math.Abs(st.Tracks[0].Duration-8) > 0.2 {
		t.Fatalf("library %+v", st)
	}
	if st := lib.Status("tema b", "", 0, 10); st.Matches != 1 {
		t.Fatalf("search: %+v", st)
	}
	// It is kept: a new library at the same file knows the tracks without reading them.
	again, _ := OpenLibrary(filepath.Join(dir, "library.json"), "no-ffmpeg")
	if again.Status("", "", 0, 10).Total != 2 {
		t.Fatal("not kept")
	}

	a, err := Analyze(context.Background(), ff, filepath.Join(music, "a.mp3"), 8)
	if err != nil {
		t.Fatal(err)
	}
	// A loud sine (a sine sounds about 1 LU under its peak in both channels) is brought down to -16 LUFS. The next
	// track comes in during the fade.
	if math.Abs(a.CueIn-1) > 0.15 || math.Abs(a.CueOut-8) > 0.4 || a.Mix <= a.CueIn || a.Mix >= a.CueOut-0.2 || a.Mix < 6 ||
		a.Peak < -11 || a.Peak > -4 || math.Abs(a.LUFS-(a.Peak-1.3)) > 1.5 || math.Abs(a.Gain-(TargetLUFS-a.LUFS)) > 0.2 {
		t.Fatalf("analysis of a: %+v", a)
	}
	b, err := Analyze(context.Background(), ff, filepath.Join(music, "sub", "b.mp3"), 0)
	if err != nil {
		t.Fatal(err)
	}
	// Quiet (0.05, about -29 LUFS): the boost is capped at +6 dB; it ends without a fade, so nothing overlaps.
	if b.Gain != maxBoost || b.CueIn > 0.15 || math.Abs(b.Mix-b.CueOut) > 0.15 {
		t.Fatalf("analysis of b: %+v", b)
	}
}

type titles struct {
	mu  sync.Mutex
	got []string
}

func (ts *titles) add(s string) { ts.mu.Lock(); ts.got = append(ts.got, s); ts.mu.Unlock() }
func (ts *titles) list() []string {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	return append([]string{}, ts.got...)
}

// A disk that is away keeps its tracks and their marks, unless the operator asks for the scan.
func TestScanKeepsTracksOfAMissingDisk(t *testing.T) {
	disk := filepath.Join(t.TempDir(), "disk")
	other := t.TempDir()
	song := filepath.Join(disk, "Pop", "a.mp3")
	lib, _ := OpenLibrary(filepath.Join(t.TempDir(), "library.json"), "no-ffmpeg")
	if err := os.MkdirAll(filepath.Dir(song), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(song, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := lib.SetFolders([]string{disk}); err != nil {
		t.Fatal(err)
	}
	st, _ := os.Stat(song)
	put := func() {
		lib.tracks[song] = Track{Path: song, Size: st.Size(), Mod: st.ModTime().Unix(), Duration: 60, Marks: &Marks{In: 1, Mix: 50, Out: 55}}
	}
	put()
	if err := os.Rename(disk, disk+"-away"); err != nil {
		t.Fatal(err)
	}
	lib.Scan(context.Background(), false)
	if got, ok := lib.Track(song); !ok || got.Marks == nil {
		t.Fatal("a missing disk took its tracks away")
	}
	if lib.Status("", "", 0, 1).Error == "" {
		t.Error("nothing says the folder cannot be read")
	}
	if err := lib.SetFolders([]string{disk, other}); err != nil {
		t.Errorf("another folder cannot be added while a disk is away: %v", err)
	}
	if err := os.Mkdir(disk, 0o755); err != nil { // an unmounted disk: its folder is there, empty
		t.Fatal(err)
	}
	lib.Scan(context.Background(), false)
	if _, ok := lib.Track(song); !ok {
		t.Fatal("an empty folder took its tracks away without asking")
	}
	lib.Scan(context.Background(), true)
	if _, ok := lib.Track(song); ok {
		t.Error("the operator's scan left a track that is gone")
	}
	// A deleted song leaves by itself while the folder still has others.
	put()
	if err := os.WriteFile(filepath.Join(disk, "b.mp3"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	lib.Scan(context.Background(), false)
	if _, ok := lib.Track(song); ok {
		t.Error("a deleted song stayed")
	}
}

func TestPlayerPlaysTheQueueAndMixes(t *testing.T) {
	ff := ffmpegOr(t)
	dir := t.TempDir()
	for i, hz := range []float64{440, 550, 660} {
		name := string(rune('a' + i))
		tone(t, ff, filepath.Join(dir, name+".mp3"), hz, 2.5, 0, 1, 0.4, "Artista "+name, "Tema "+name)
	}
	lib, _ := OpenLibrary(filepath.Join(dir, "library.json"), ff)
	_ = lib.SetFolders([]string{dir})
	lib.Scan(context.Background(), true)
	var ts titles
	p := NewPlayer(context.Background(), lib, ff, filepath.Join(dir, "auto.json"), ts.add)
	defer p.Close()
	if err := p.SetMode(ModeAssisted); err != nil {
		t.Fatal(err)
	}
	if len(p.Status().Queue) != 0 {
		t.Fatal("the assisted mode filled the queue")
	}
	for _, n := range []string{"a", "b", "c"} {
		if _, err := p.Add(filepath.Join(dir, n+".mp3"), -1); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := p.Add(filepath.Join(dir, "nada.mp3"), 0); err != ErrNoTrack {
		t.Fatalf("a file outside the library: %v", err)
	}
	// Wait for the measures, so the tracks mix at their points.
	deadline := time.Now().Add(20 * time.Second)
	for {
		ok := true
		for _, it := range p.Status().Queue {
			ok = ok && it.Track.Analyzed
		}
		if ok || time.Now().After(deadline) {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	q := p.Status().Queue
	if len(q) != 3 || q[0].ETA != 0 || q[1].ETA <= 0.5 || q[2].ETA <= q[1].ETA {
		t.Fatalf("queue %+v", q)
	}
	p.Play()
	src := p.Source()
	defer src.Close()
	var loud, frames int
	both := false
	start := time.Now()
	for time.Since(start) < 12*time.Second {
		b, err := src.Read()
		if err != nil {
			t.Fatal(err)
		}
		for i := 0; i < len(b); i += Channels {
			if math.Abs(float64(b[i])) > 0.01 {
				loud++
			}
			frames++
		}
		if st := p.Status(); st.Next != nil {
			both = true
		}
		if st := p.Status(); !st.Playing && st.Now == nil {
			break
		}
	}
	got := ts.list()
	if strings.Join(got, "|") != "Artista a - Tema a|Artista b - Tema b|Artista c - Tema c" {
		t.Fatalf("titles %v", got)
	}
	if !both {
		t.Fatal("no two tracks sounded together at a mix point")
	}
	// Three tracks of 2.5 s, each overlapping the next a little: well under 7.5 s of sound, then it stopped.
	if secs := float64(loud) / Rate; secs < 4.5 || secs > 7.6 {
		t.Fatalf("%.1f s of sound in %.1f s", secs, float64(frames)/Rate)
	}
	if st := p.Status(); st.Playing || len(st.Log) != 3 {
		t.Fatalf("after the queue: %+v", st)
	}
}

func TestAutoModeFillsAndResumes(t *testing.T) {
	ff := ffmpegOr(t)
	dir := t.TempDir()
	for i := range 5 {
		name := string(rune('a' + i))
		tone(t, ff, filepath.Join(dir, name+".mp3"), 300+float64(i)*100, 1.5, 0, 0, 0.3, "Artista "+name, "Tema "+name)
	}
	lib, _ := OpenLibrary(filepath.Join(dir, "library.json"), ff)
	_ = lib.SetFolders([]string{dir})
	lib.Scan(context.Background(), true)
	p := NewPlayer(context.Background(), lib, ff, filepath.Join(dir, "auto.json"), nil)
	q := p.Status().Queue
	if len(q) != keepAhead {
		t.Fatalf("auto queue %d", len(q))
	}
	seen := map[string]bool{}
	for _, it := range q {
		if seen[it.Track.Path] || !it.Auto {
			t.Fatalf("auto queue %+v", q)
		}
		seen[it.Track.Path] = true
	}
	mine, _ := p.Add(filepath.Join(dir, "e.mp3"), -1)
	if q := p.Status().Queue; q[0].ID != mine.ID {
		t.Fatalf("the operator's track goes before the chosen ones: %+v", q)
	}
	if err := p.Move(q[len(q)-1].ID, 0); err != nil {
		t.Fatal(err)
	}
	if err := p.Remove("q999"); err != ErrNoItem {
		t.Fatal(err)
	}
	p.Play()
	src := p.Source()
	for start := time.Now(); time.Since(start) < 2*time.Second; {
		if _, err := src.Read(); err != nil {
			t.Fatal(err)
		}
	}
	src.Close()
	if _, err := src.Read(); err == nil {
		t.Fatal("read after close")
	}
	now := p.Status().Now
	if now == nil {
		t.Fatal("nothing playing")
	}
	p.Close() // the booth closes: the state is kept
	p2 := NewPlayer(context.Background(), lib, ff, filepath.Join(dir, "auto.json"), nil)
	defer p2.Close()
	st := p2.Status()
	if !st.Playing || len(st.Queue) == 0 || st.Queue[0].Track.Path != now.Track.Path || len(st.Log) == 0 {
		t.Fatalf("after a restart: %+v (was playing %s)", st, now.Track.Path)
	}
}

func TestBrokenFilesNeverReachTheAir(t *testing.T) {
	ff := ffmpegOr(t)
	dir := t.TempDir()
	for i := range 4 {
		tone(t, ff, filepath.Join(dir, string(rune('a'+i))+".mp3"), 400, 1, 0, 0, 0.3, "A", string(rune('a'+i)))
	}
	lib, _ := OpenLibrary(filepath.Join(dir, "library.json"), ff)
	_ = lib.SetFolders([]string{dir})
	lib.Scan(context.Background(), true)
	for i := range 4 { // the files break after the scan (a disk that failed, a file being copied over)
		_ = os.WriteFile(filepath.Join(dir, string(rune('a'+i))+".mp3"), []byte("not audio at all"), 0o644)
	}
	var ts titles
	p := NewPlayer(context.Background(), lib, ff, filepath.Join(dir, "auto.json"), ts.add)
	defer p.Close()
	p.Play()
	src := p.Source()
	defer src.Close()
	for start := time.Now(); time.Since(start) < 3*time.Second; {
		if _, err := src.Read(); err != nil {
			t.Fatal(err)
		}
	}
	st := p.Status()
	if len(ts.list()) != 0 || len(st.Log) != 0 || st.Error == "" {
		t.Fatalf("titles %v, log %v, error %q", ts.list(), st.Log, st.Error)
	}
	p.mu.Lock()
	held, fails := p.holdUntil.After(time.Now()), p.failures
	p.mu.Unlock()
	if !held || fails < 3 || fails > 4 {
		t.Fatalf("it should wait after three failures: held %v, %d failures", held, fails)
	}
}
