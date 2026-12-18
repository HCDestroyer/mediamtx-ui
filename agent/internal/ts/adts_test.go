package ts

import (
	"bytes"
	"testing"
)

// adtsFrame builds a frame of n bytes whose body is filled with tag.
func adtsFrame(n int, tag byte) []byte {
	f := make([]byte, n)
	f[0], f[1], f[2], f[3] = 0xFF, 0xF1, 0x50, 0x80|byte(n>>11)&0x03
	f[4], f[5], f[6] = byte(n>>3), byte(n<<5)|0x1F, 0xFC
	for i := 7; i < n; i++ {
		f[i] = tag
	}
	return f
}

// pesPackets splits one PES (header with the PTS byte pts, then payload) into packets of pid, as a source would.
func pesPackets(pid uint16, cc *byte, pts byte, payload []byte) [][]byte {
	pes := append([]byte{0, 0, 1, 0xC0, 0, 0, 0x80, 0x80, 5, 0x21, 0, pts, 0, 1}, payload...)
	var out [][]byte
	for first := true; len(pes) > 0; first = false {
		p := make([]byte, PacketSize)
		p[0], p[1], p[2] = SyncByte, byte(pid>>8), byte(pid)
		if first {
			p[1] |= 0x40
		}
		n := min(len(pes), PacketSize-4)
		if n < PacketSize-4 {
			n = min(len(pes), PacketSize-5)
			af := PacketSize - 5 - n
			p[3], p[4] = 0x30|*cc, byte(af)
			for i := 5; i < 5+af; i++ {
				p[i] = 0xFF
			}
			if af > 0 {
				p[5] = 0
			}
			copy(p[5+af:], pes[:n])
		} else {
			p[3] = 0x10 | *cc
			copy(p[4:], pes[:n])
		}
		*cc = (*cc + 1) & 0x0F
		pes = pes[n:]
		out = append(out, p)
	}
	return out
}

type gotPES struct {
	pts     byte
	aligned bool
	payload []byte
}

// readPES puts the packets back together into PES packets.
func readPES(t *testing.T, pkts [][]byte) []gotPES {
	t.Helper()
	var out []gotPES
	for _, p := range pkts {
		off := PayloadOffset(p)
		if PUSI(p) {
			e := PESPayloadOffset(p)
			if e < 0 {
				t.Fatalf("bad PES header % x", p[:16])
			}
			out = append(out, gotPES{pts: p[off+11], aligned: p[off+6]&0x04 != 0, payload: append([]byte(nil), p[e:]...)})
			continue
		}
		if len(out) == 0 {
			t.Fatal("payload before any PES start")
		}
		out[len(out)-1].payload = append(out[len(out)-1].payload, p[off:]...)
	}
	return out
}

func TestADTSAlignerMovesFrameTailsBack(t *testing.T) {
	var es []byte
	var starts []int
	for i := 0; i < 12; i++ {
		starts = append(starts, len(es))
		es = append(es, adtsFrame(300+i*7, byte(i+1))...)
	}
	// The source cuts PES packets in the middle of frames: each one starts 157 bytes before a frame ends.
	cuts := []int{0}
	for i := 1; i < len(starts); i += 2 {
		cuts = append(cuts, starts[i]-157)
	}
	cuts = append(cuts, len(es))
	var in [][]byte
	var cc byte
	for k := 0; k+1 < len(cuts); k++ {
		in = append(in, pesPackets(257, &cc, byte(k+1), es[cuts[k]:cuts[k+1]])...)
	}
	a := NewADTSAligner(257)
	var out [][]byte
	for _, p := range in {
		out = append(out, a.Feed(p)...)
	}
	got := readPES(t, out)
	// The first PES starts on a frame, so it is kept whole; each later one starts on the frame after its cut, and
	// the last one is still held.
	if len(got) != len(cuts)-2 {
		t.Fatalf("%d PES out, want %d", len(got), len(cuts)-2)
	}
	var joined []byte
	for k, g := range got {
		if _, ok := ADTSHeaderAt(g.payload, 0); !ok || !g.aligned {
			t.Fatalf("PES %d does not start on a frame: % x", k, g.payload[:8])
		}
		if g.pts != byte(k+1) {
			t.Fatalf("PES %d has the PTS of %d", k, g.pts)
		}
		joined = append(joined, g.payload...)
	}
	// Nothing lost or reordered: the frames come out as they went in, up to the PES still held.
	if !bytes.Equal(joined, es[:len(joined)]) {
		t.Fatal("the audio changed on the way")
	}
	for i, c := range out {
		if CC(c) != byte(i)&0x0F || len(c) != PacketSize {
			t.Fatalf("packet %d: cc %d", i, CC(c))
		}
	}
}

func TestADTSAlignerDropsTheTailBeforeTheFirstFrame(t *testing.T) {
	es := append(bytes.Repeat([]byte{0x42}, 120), adtsFrame(400, 1)...) // started in the middle of a frame
	next := adtsFrame(400, 2)
	var cc byte
	in := append(pesPackets(257, &cc, 1, es), pesPackets(257, &cc, 2, next)...)
	in = append(in, pesPackets(257, &cc, 3, adtsFrame(400, 3))...)
	a := NewADTSAligner(257)
	var out [][]byte
	for _, p := range in {
		out = append(out, a.Feed(p)...)
	}
	got := readPES(t, out)
	if len(got) != 2 || !bytes.Equal(got[0].payload, es[120:]) || !bytes.Equal(got[1].payload, next) || got[1].pts != 2 {
		t.Fatalf("%d PES: % x", len(got), got[0].payload[:8])
	}
}

func TestFirstADTSSkipsLookalikes(t *testing.T) {
	// FF F1 inside the audio data, with a length that does not lead to another frame header.
	b := append([]byte{1, 2, 0xFF, 0xF1, 0x50, 0x80, 0x05, 0x00, 0x00, 9, 9, 9}, adtsFrame(50, 1)...)
	b = append(b, adtsFrame(50, 2)...)
	if i := firstADTS(b); i != 12 {
		t.Fatalf("first frame at %d", i)
	}
}
