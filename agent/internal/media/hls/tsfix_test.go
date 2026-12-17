package hls

import (
	"bytes"
	"testing"
)

// pkts builds n packets whose payload byte is tag+i.
func pkts(n int, tag byte) []byte {
	b := make([]byte, 0, n*packetSize)
	for i := 0; i < n; i++ {
		p := make([]byte, packetSize)
		p[0], p[1], p[2], p[3] = syncByte, 0x01, 0x00, 0x10|byte(i&0x0f)
		for k := 4; k < packetSize; k++ {
			p[k] = tag + byte(i)
		}
		b = append(b, p...)
	}
	return b
}

func TestCleanTS(t *testing.T) {
	clean := pkts(10, 1)
	if got := cleanTS(append([]byte(nil), clean...)); !bytes.Equal(got, clean) {
		t.Fatal("clean segment changed")
	}
	id3 := append([]byte("ID3\x04\x00\x00\x00\x00\x00\x10GGGG0123456789ab"), clean...)
	if got := cleanTS(id3); !bytes.Equal(got, clean) {
		t.Fatal("ID3 prefix not removed")
	}
	pad := append(make([]byte, 300), clean...)
	if got := cleanTS(pad); !bytes.Equal(got, clean) {
		t.Fatal("zero padding not removed")
	}
	tail := append(append([]byte(nil), clean...), clean[:100]...)
	if got := cleanTS(tail); !bytes.Equal(got, clean) {
		t.Fatal("partial packet at the end kept")
	}
	mid := append(append(append([]byte(nil), clean[:5*packetSize]...), []byte("garbage!")...), clean[5*packetSize:]...)
	if got := cleanTS(mid); !bytes.Equal(got, clean) {
		t.Fatalf("garbage in the middle: %d bytes", len(got))
	}
	if cleanTS([]byte("<html><body>Forbidden</body></html>")) != nil || cleanTS(nil) != nil {
		t.Fatal("non-TS accepted")
	}
	if cleanTS(append(make([]byte, syncWindow+10), clean...)) != nil {
		t.Fatal("sync searched past the window")
	}
	one := pkts(1, 3)
	if got := cleanTS(append([]byte(nil), one...)); !bytes.Equal(got, one) {
		t.Fatal("single packet lost")
	}
}

// FuzzCleanTS: output is whole packets, each starting with a sync byte, never longer than the input.
func FuzzCleanTS(f *testing.F) {
	f.Add(pkts(4, 0))
	f.Add(append([]byte("ID3xxxx"), pkts(3, 9)...))
	f.Add([]byte{0x47, 0x47, 0x47})
	f.Fuzz(func(t *testing.T, b []byte) {
		n := len(b)
		out := cleanTS(b)
		if len(out) > n || len(out)%packetSize != 0 {
			t.Fatalf("%d bytes from %d", len(out), n)
		}
		for i := 0; i < len(out); i += packetSize {
			if out[i] != syncByte {
				t.Fatalf("packet %d does not start with sync", i/packetSize)
			}
		}
	})
}
