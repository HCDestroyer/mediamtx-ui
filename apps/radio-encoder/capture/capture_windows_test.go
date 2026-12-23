//go:build windows

package capture

import (
	"testing"
	"time"
	"unsafe"
)

// TestLoopback takes what the default output plays for a moment: with nothing playing, the source makes silence,
// so the clock keeps going.
func TestLoopback(t *testing.T) {
	ds, err := Devices()
	if err != nil {
		t.Fatal(err)
	}
	if len(ds) == 0 {
		t.Skip("no sound devices")
	}
	src, err := Open(DefaultLoopback)
	if err != nil {
		t.Skipf("no default output: %v", err)
	}
	defer src.Close()
	f := src.Format()
	if f.Rate < 8000 || f.Channels < 1 || src.Name() == "" {
		t.Fatalf("format %+v, name %q", f, src.Name())
	}
	start, frames := time.Now(), 0
	for time.Since(start) < time.Second {
		b, err := src.Read()
		if err != nil {
			t.Fatal(err)
		}
		frames += len(b) / f.Channels
	}
	if got := float64(frames) / float64(f.Rate); got < 0.8 || got > 1.2 {
		t.Fatalf("%.2f s of audio in 1 s", got)
	}
	src.Close()
	if _, err := src.Read(); err != ErrClosed {
		t.Fatalf("read after close: %v", err)
	}
}

func TestUnknownInput(t *testing.T) {
	if _, err := Open("in:{no-such-device}"); err == nil {
		t.Fatal("opened a device that does not exist")
	}
	if _, err := Open("tone:0"); err == nil {
		t.Fatal("a tone at 0 Hz")
	}
}

func TestWaveFormatLayout(t *testing.T) {
	var w waveFormatExt
	if s, v, m, g := unsafe.Sizeof(w), unsafe.Offsetof(w.validBits), unsafe.Offsetof(w.channelMask), unsafe.Offsetof(w.subFormat); s != 40 || v != 18 || m != 20 || g != 24 {
		t.Fatalf("size %d, offsets %d %d %d (WAVEFORMATEXTENSIBLE: 40, 18 20 24)", s, v, m, g)
	}
}
