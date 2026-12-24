//go:build windows

package capture

import (
	"math"
	"os"
	"testing"
	"time"
)

// TestRenderSilence plays silence on the default output: it must open, take what it is given and close cleanly.
func TestRenderSilence(t *testing.T) {
	s, err := OpenOutput(DefaultOutput, Format{Rate: 44100, Channels: 1})
	if err != nil {
		t.Skipf("no playback device here: %v", err)
	}
	for range 30 {
		s.Write(make([]float32, 441))
		time.Sleep(10 * time.Millisecond)
	}
	// Fed far faster than it plays, it keeps only the last moment.
	for range 200 {
		s.Write(make([]float32, 4410))
	}
	r := s.(*renderer)
	r.mu.Lock()
	queued := len(r.queue)
	r.mu.Unlock()
	if queued > int(renderKeep.Seconds()*44100) {
		t.Fatalf("%d samples queued", queued)
	}
	if err := s.Err(); err != nil || s.Name() == "" {
		t.Fatalf("err %v name %q", err, s.Name())
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
}

// TestRenderLoopback plays a very soft tone (-50 dBFS) and hears it back with loopback capture on the same device.
// It makes a sound, so it runs only with NODO_AUDIO_TEST=1, and is unreliable while something else plays.
func TestRenderLoopback(t *testing.T) {
	if os.Getenv("NODO_AUDIO_TEST") != "1" {
		t.Skip("set NODO_AUDIO_TEST=1: it plays a very soft tone")
	}
	in, err := Open(DefaultLoopback)
	if err != nil {
		t.Skip(err)
	}
	defer in.Close()
	out, err := OpenOutput(DefaultOutput, Format{Rate: 48000, Channels: 2})
	if err != nil {
		t.Fatal(err)
	}
	defer out.Close()
	const amp = 0.00316
	go func() {
		phase := 0.0
		for range 100 {
			b := make([]float32, 480*2)
			for i := range 480 {
				v := float32(amp * math.Sin(phase))
				phase += 2 * math.Pi * 1000 / 48000
				b[2*i], b[2*i+1] = v, v
			}
			out.Write(b)
			time.Sleep(10 * time.Millisecond)
		}
	}()
	// The 1 kHz part of what the device plays (loopback hears it after a software volume, so only its presence counts).
	var re, im float64
	n := 0
	f := in.Format()
	for start := time.Now(); time.Since(start) < 800*time.Millisecond; {
		b, err := in.Read()
		if err != nil {
			t.Fatal(err)
		}
		for i := 0; i < len(b); i += f.Channels {
			ph := 2 * math.Pi * 1000 * float64(n) / float64(f.Rate)
			re += float64(b[i]) * math.Cos(ph)
			im += float64(b[i]) * math.Sin(ph)
			n++
		}
	}
	level := 2 * math.Hypot(re, im) / float64(max(n, 1))
	if level < 2e-5 {
		t.Fatalf("the tone did not reach the device: 1 kHz at %.6f", level)
	}
	t.Logf("heard back at %.1f dBFS", 20*math.Log10(level))
}
