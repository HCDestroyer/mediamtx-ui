package playout

import (
	"context"
	"encoding/binary"
	"errors"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"nodo/radioenc/capture"
)

// brokenWAV is a 32-bit float WAV of secs seconds with one sample of each kind no encoder takes.
func brokenWAV(t *testing.T, path string, secs int) {
	t.Helper()
	n := secs * Rate * Channels
	b := make([]byte, 0, 44+4*n)
	le := binary.LittleEndian
	b = append(b, "RIFF"...)
	b = le.AppendUint32(b, uint32(36+4*n))
	b = append(b, "WAVEfmt "...)
	b = le.AppendUint32(b, 16)
	b = le.AppendUint16(b, 3)
	b = le.AppendUint16(b, Channels)
	b = le.AppendUint32(b, Rate)
	b = le.AppendUint32(b, Rate*Channels*4)
	b = le.AppendUint16(b, Channels*4)
	b = le.AppendUint16(b, 32)
	b = append(b, "data"...)
	b = le.AppendUint32(b, uint32(4*n))
	for i := range n {
		v := float32(0.2 * math.Sin(float64(i/2)*2*math.Pi*300/Rate))
		switch i {
		case 5000:
			v = float32(math.NaN())
		case 9000:
			v = float32(math.Inf(1))
		case 12000:
			v = 1e30
		}
		b = le.AppendUint32(b, math.Float32bits(v))
	}
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestBrokenSamples(t *testing.T) {
	ff := ffmpegOr(t)
	dir := t.TempDir()
	p, src := newPlaying(t, ff, dir)
	bad := filepath.Join(dir, "roto.wav")
	brokenWAV(t, bad, 3)
	a, err := Analyze(context.Background(), ff, bad, 3)
	if err != nil || math.IsInf(a.Peak, 0) || math.IsInf(a.Gain, 0) || math.IsNaN(a.LUFS) || a.Peak > 19 {
		t.Fatalf("%v %+v", err, a)
	}
	if _, err := p.Add(bad, 0); err != nil {
		t.Fatal(err)
	}
	p.Next()
	heard := false
	readFor(t, src, 2500*time.Millisecond, func(b []float32) {
		for _, v := range b {
			if v != v || math.Abs(float64(v)) > 2*maxSample {
				t.Fatalf("%v went out", v)
			}
		}
		st := p.Status()
		heard = heard || st.Now != nil && st.Now.Track.Path == bad && st.Now.Pos > 0.3
	})
	if !heard {
		t.Fatal("it did not play")
	}
}

func TestMeasureCutShort(t *testing.T) {
	ff := ffmpegOr(t)
	path := filepath.Join(t.TempDir(), "a.mp3")
	tone(t, ff, path, 440, 1200, 0, 0, 0.3, "A", "Largo")
	ctx, cancel := context.WithTimeout(context.Background(), 400*time.Millisecond)
	defer cancel()
	if a, err := Analyze(ctx, ff, path, 1200); err == nil && a.CueOut < 1190 {
		t.Fatalf("half a measure: %+v", a)
	}
}

func TestDeckThatStopsAnswering(t *testing.T) {
	p, _ := newPlaying(t, ffmpegOr(t), t.TempDir())
	stuck := func() *deck {
		ctx, cancel := context.WithCancel(context.Background())
		_ = ctx
		return &deck{t: Track{Path: "red.mp3", Title: "En la red"}, out: 100, full: 100, mix: 100, gain: 1,
			chunks: make(chan []float32), cancel: cancel, sounding: true, given: 1, announced: true}
	}
	p.mu.Lock()
	if p.cur != nil {
		p.cur.close()
	}
	p.cur = stuck()
	p.mu.Unlock()
	for range stuckAfter * 100 {
		p.render(Rate / 100)
	}
	if st := p.Status(); st.Now == nil || st.Now.Track.Title != "En la red" {
		t.Fatal("given up too soon")
	}
	for range 10 {
		p.render(Rate / 100)
	}
	if st := p.Status(); st.Now != nil && st.Now.Track.Title == "En la red" {
		t.Fatal("still waiting for it")
	}
}

func TestPlayNextGoesNext(t *testing.T) {
	ff := ffmpegOr(t)
	dir := t.TempDir()
	p, _ := newPlaying(t, ff, dir)
	var paths []string
	for _, n := range []string{"uno", "dos"} {
		paths = append(paths, filepath.Join(dir, n+".mp3"))
		tone(t, ff, filepath.Join(dir, n+".mp3"), 500, 2, 0, 0, 0.3, "", n)
	}
	if _, err := p.Add(paths[0], -1); err != nil {
		t.Fatal(err)
	}
	p.mu.Lock()
	if p.next == nil {
		p.openNextLocked() // its turn is near
	}
	p.mu.Unlock()
	if _, err := p.Add(paths[1], 0); err != nil {
		t.Fatal(err)
	}
	if q := p.Status().Queue; len(q) < 2 || q[0].Track.Path != paths[1] {
		t.Fatalf("%+v", q)
	}
}

func TestClosedWhileMixing(t *testing.T) {
	ff := ffmpegOr(t)
	dir := t.TempDir()
	p, src := newPlaying(t, ff, dir)
	in := filepath.Join(dir, "entra.mp3")
	tone(t, ff, in, 500, 10, 0, 0, 0.3, "", "Entra")
	if _, err := p.Add(in, 0); err != nil {
		t.Fatal(err)
	}
	readFor(t, src, 600*time.Millisecond, nil)
	p.Next()
	readFor(t, src, 200*time.Millisecond, nil)
	p.mu.Lock()
	mixing := p.next != nil && p.next.sounding
	p.mu.Unlock()
	p.Close()
	if !mixing {
		t.Skip("the mix was over")
	}
	// The disk of the file is not there yet at the next start: it is still in the queue.
	_ = os.Rename(in, in+".away")
	again := NewPlayer(context.Background(), p.lib, ff, p.statePath, nil)
	defer again.Close()
	for _, it := range again.Status().Queue {
		if it.Track.Path == in && it.Track.Title == "Entra" {
			return
		}
	}
	t.Fatalf("lost: %+v", again.Status().Queue)
}

type fakeMic struct{ closed chan struct{} }

func (f *fakeMic) Format() capture.Format { return capture.Format{Rate: Rate, Channels: 1} }
func (f *fakeMic) Name() string           { return "Micro" }
func (f *fakeMic) Close() error           { close(f.closed); return nil }
func (f *fakeMic) Read() ([]float32, error) {
	<-f.closed
	return nil, capture.ErrClosed
}

func TestMicOpenedTwice(t *testing.T) {
	p, _ := newPlaying(t, ffmpegOr(t), t.TempDir())
	opened := make(chan *fakeMic, 9)
	p.openMic = func(string) (capture.Source, error) {
		time.Sleep(50 * time.Millisecond) // a slow device
		m := &fakeMic{closed: make(chan struct{})}
		opened <- m
		return m, nil
	}
	errs := make(chan error, 3)
	for range 3 {
		go func() { errs <- p.SetMic(true, "mic") }()
	}
	for range 3 {
		if err := <-errs; err != nil {
			t.Fatal(err)
		}
	}
	left := 0
	for range 3 {
		select {
		case <-(<-opened).closed:
		default:
			left++
		}
	}
	if left != 1 {
		t.Fatalf("%d devices open", left)
	}
}

func TestListsAreLists(t *testing.T) {
	dir := t.TempDir()
	write := func(name, text string) string {
		path := filepath.Join(dir, name)
		_ = os.WriteFile(path, []byte(text), 0o600)
		return path
	}
	if _, err := readPlaylist(write("nodo-cabina.json", "{\n\"privateKey\": \"x\"\n}")); err == nil {
		t.Fatal("not a list")
	}
	got, err := readPlaylist(write("a.M3U", "#EXTM3U\nuno.mp3\nsecret.key\nroot:x:0:0\ndos.WMA\n"))
	if err != nil || len(got) != 2 || !strings.HasSuffix(got[1], "dos.WMA") {
		t.Fatal(err, got)
	}
}

func TestDamagedAutomation(t *testing.T) {
	ff := ffmpegOr(t)
	dir := t.TempDir()
	p, _ := newPlaying(t, ff, dir)
	p.Close()
	first := NewPlayer(context.Background(), p.lib, ff, p.statePath, nil) // keeps the copy
	first.Close()
	_ = os.WriteFile(p.statePath, make([]byte, 500), 0o600)
	again := NewPlayer(context.Background(), p.lib, ff, p.statePath, nil)
	defer again.Close()
	if st := again.Status(); !st.Playing || st.Mode != ModeAssisted || len(st.Queue) == 0 {
		t.Fatalf("back in silence: %+v", st)
	}
	if err := os.WriteFile(filepath.Join(dir, "library.json"), []byte("\x00\x00"), 0o600); err != nil {
		t.Fatal(err)
	}
	_ = os.Remove(filepath.Join(dir, "library.json.bak"))
	if _, err := OpenLibrary(filepath.Join(dir, "library.json"), ff); err == nil || errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
}
