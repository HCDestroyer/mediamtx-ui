package playout

import (
	"math"
	"path/filepath"
	"testing"
	"time"

	"nodo/radioenc/capture"
)

func micPlayer(t *testing.T) (*Player, capture.Source, string) {
	t.Helper()
	dir := t.TempDir()
	p, src := newPlaying(t, ffmpegOr(t), dir)
	p.openMic = func(string) (capture.Source, error) { return capture.NewTone(1000, 48000, 1), nil }
	return p, src, dir
}

func TestMicLevels(t *testing.T) {
	p, src, dir := micPlayer(t)
	def := p.MicSettings()
	if def.Gain != 0 || def.Duck != -12 || def.ListenVolume != 100 || def.Listen {
		t.Fatalf("a new booth's levels: %+v", def)
	}
	peak := func() float64 { // of the last moment, once the change is through
		readFor(t, src, 200*time.Millisecond, nil)
		p.Mic()
		readFor(t, src, 200*time.Millisecond, nil)
		return p.Mic().Peak
	}
	if err := p.SetMic(true, "consola"); err != nil {
		t.Fatal(err)
	}
	flat := peak()
	set := def
	set.Gain, set.Duck = 6, -30
	if err := p.SetMicSettings(set); err != nil {
		t.Fatal(err)
	}
	if up := peak(); math.Abs(up-flat-6) > 0.3 || p.Mic().Clip {
		t.Fatalf("+6 dB: from %.1f to %.1f, %+v", flat, up, p.Mic())
	}
	readFor(t, src, 700*time.Millisecond, nil)
	p.mu.Lock()
	duck := p.duck
	p.mu.Unlock()
	if math.Abs(20*math.Log10(float64(duck))+30) > 0.5 {
		t.Fatalf("the music is at %.1f dB, want -30", 20*math.Log10(float64(duck)))
	}
	set.Gain = 20
	if err := p.SetMicSettings(set); err != nil {
		t.Fatal(err)
	}
	if peak(); !p.Mic().Clip {
		t.Fatal("a voice that is too loud does not show")
	}
	for _, bad := range []MicSettings{{Gain: 31}, {Gain: -21}, {Duck: 1}, {Duck: -41}, {ListenVolume: 101}, {Gain: math.NaN()}} {
		if p.SetMicSettings(bad) == nil {
			t.Errorf("%+v was taken", bad)
		}
	}
	var kept MicSettings
	loadJSON(filepath.Join(dir, "mic.json"), &kept)
	if kept != set || p.MicSettings() != set {
		t.Fatalf("kept %+v, want %+v", kept, set)
	}
	// An old backup or file that lacks a field gets its default.
	raw, err := CheckSettingsFile("mic.json", []byte(`{"gain":3}`))
	if err != nil || string(raw) != `{"gain":3,"duck":-12,"listen":false,"listenVolume":100}` {
		t.Fatalf("%s %v", raw, err)
	}
}

// Trying the microphone sets its level with nothing of it on the air; opening it then goes on with the same device.
func TestMicTriedOffTheAir(t *testing.T) {
	p, src, _ := micPlayer(t)
	opened := 0
	tone := p.openMic
	p.openMic = func(d string) (capture.Source, error) { opened++; return tone(d) }
	heard := make(chan float32, 1000)
	closed := make(chan bool, 1)
	p.OnMicSound(func(b []float32) {
		if b == nil {
			closed <- true
			return
		}
		top := float32(0)
		for _, v := range b {
			top = max(top, v, -v)
		}
		select {
		case heard <- top:
		default:
		}
	})
	drain := func() (top float32) {
		for {
			select {
			case v := <-heard:
				top = max(top, v)
			default:
				return top
			}
		}
	}
	mics := func() (n int) {
		for _, l := range p.Status().Log {
			if l.Kind == KindMic {
				n++
			}
		}
		return n
	}
	music := func() (low float32) { // the lowest the music's gain goes
		low = 1
		readFor(t, src, 600*time.Millisecond, func([]float32) {
			p.mu.Lock()
			low = min(low, p.duck)
			p.mu.Unlock()
		})
		return low
	}
	music()
	if err := p.TestMic("consola"); err != nil {
		t.Fatal(err)
	}
	low := music()
	if st := p.Mic(); st.On || !st.Test || st.Peak < -20 || p.MicOn() || low < 0.99 || mics() != 0 {
		t.Fatalf("trying: %+v, music down to %.2f, %d in the log", st, low, mics())
	}
	if drain() < 0.1 {
		t.Fatal("its owner does not hear it")
	}
	if err := p.SetMic(true, "consola"); err != nil {
		t.Fatal(err)
	}
	low = music()
	if st := p.Mic(); !st.On || st.Test || low > 0.3 || mics() != 1 || opened != 1 {
		t.Fatalf("on the air: %+v, music at %.2f, %d in the log, opened %d times", st, low, mics(), opened)
	}
	p.MuteMic(true)
	time.Sleep(50 * time.Millisecond)
	drain()
	low = music()
	if st := p.Mic(); !st.Muted || !st.On || low > 0.3 || drain() != 0 {
		t.Fatalf("muted: %+v, music at %.2f", st, low)
	}
	p.MuteMic(false)
	if err := p.SetMic(false, ""); err != nil {
		t.Fatal(err)
	}
	select {
	case <-closed:
	case <-time.After(3 * time.Second):
		t.Fatal("nobody said it closed")
	}
	// A new one starts with its voice.
	if err := p.SetMic(true, ""); err != nil || p.Mic().Muted {
		t.Fatalf("opened again: %+v %v", p.Mic(), err)
	}
}
