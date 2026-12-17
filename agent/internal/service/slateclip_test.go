package service

import (
	"math"
	"os"
	"path/filepath"
	"testing"

	"nodo/agent/internal/ts"
)

// synthClip is a transport stream of n packets with a clock reference every 10 packets, at kbps.
func synthClip(n int, kbps float64) []byte {
	var data []byte
	ticksPerPacket := float64(ts.PacketSize*8) / (kbps * 1000) * 27e6
	for i := 0; i < n; i++ {
		if i%10 == 0 {
			data = append(data, ts.PCRPacket(256, byte(i), uint64(float64(i)*ticksPerPacket))...)
			continue
		}
		p := ts.NullPacket()
		data = append(data, p...)
	}
	return data
}

// The clip plays at the rate its clock says, whatever its length: a video clip is not slate.Duration long.
func TestPrepareClipMeasuresTheRate(t *testing.T) {
	for _, kbps := range []float64{500, 2400} {
		data := synthClip(2001, kbps)
		got, err := prepareClip(data)
		if err != nil {
			t.Fatal(err)
		}
		if math.Abs(got-kbps) > kbps*0.001 {
			t.Fatalf("rate %.1f kbps, want %.0f", got, kbps)
		}
		if data[5]&0x80 == 0 {
			t.Fatal("the first clock reference is not marked as a discontinuity")
		}
	}
	if _, err := prepareClip(make([]byte, ts.PacketSize*60)); err == nil {
		t.Fatal("garbage accepted")
	}
}

// Every service playing the same clip shares one copy of it.
func TestLoadClipIsShared(t *testing.T) {
	path := filepath.Join(t.TempDir(), "0123456789abcdef.ts")
	if err := os.WriteFile(path, synthClip(500, 1000), 0o600); err != nil {
		t.Fatal(err)
	}
	a, err := loadClip(path)
	if err != nil {
		t.Fatal(err)
	}
	b, err := loadClip(path)
	if err != nil || a != b {
		t.Fatalf("two copies: %p %p %v", a, b, err)
	}
}
