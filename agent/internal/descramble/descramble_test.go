package descramble

import (
	"bytes"
	"context"
	"sync/atomic"
	"testing"
	"time"

	"nodo/agent/internal/csa"
	"nodo/agent/internal/softcam"
	"nodo/agent/internal/ts"
)

type fakeReq struct {
	cw    softcam.CW
	asked atomic.Int64
}

func (f *fakeReq) Request(ctx context.Context, r softcam.Request) (softcam.CW, error) {
	f.asked.Add(1)
	return f.cw, nil
}
func (f *fakeReq) Supports(caid uint16) bool { return caid == 0x0604 }

func goodCW(seed byte) [8]byte {
	var c [8]byte
	c[0], c[1], c[2] = seed, seed+1, seed+2
	c[3] = c[0] + c[1] + c[2]
	c[4], c[5], c[6] = seed+3, seed+4, seed+5
	c[7] = c[4] + c[5] + c[6]
	return c
}

func packet(pid uint16, cc byte, payload []byte, pusi bool, scrambling byte) []byte {
	p := make([]byte, ts.PacketSize)
	for i := range p {
		p[i] = 0xff
	}
	p[0] = 0x47
	p[1] = byte(pid >> 8)
	if pusi {
		p[1] |= 0x40
	}
	p[2] = byte(pid)
	p[3] = 0x10 | cc | scrambling<<6
	copy(p[4:], payload)
	return p
}

func section(sec []byte) []byte { return append([]byte{0}, sec...) }

func TestDescramblesAfterTheECMIsAnswered(t *testing.T) {
	even := goodCW(0x10)
	var cw softcam.CW
	copy(cw[:8], even[:])
	req := &fakeReq{cw: cw}
	d := New(1, req)
	defer d.Close()

	const pmtPID, vidPID, ecmPID = 0x100, 0x101, 0x102
	var pcc, mcc, ecc byte
	feed := func(p []byte) bool { return d.Process(p) }
	feed(packet(0, pcc, section(ts.BuildPAT(1, 0, 1, pmtPID)), true, 0))
	pmt := ts.BuildPMT(ts.PMT{Program: 1, PCRPID: vidPID, ProgramInfo: []byte{0x09, 0x04, 0x06, 0x04, 0xe0 | ecmPID>>8, ecmPID & 0xff}, Streams: []ts.ESInfo{{StreamType: 0x1b, PID: vidPID}}})
	feed(packet(pmtPID, mcc, section(pmt), true, 0))
	_ = pcc
	_ = mcc

	ecm := make([]byte, 40)
	ecm[0], ecm[2] = 0x80, 37
	copy(ecm[3:], bytes.Repeat([]byte{7}, 37))
	feed(packet(ecmPID, ecc, section(withCRC(ecm)), true, 0))

	deadline := time.Now().Add(3 * time.Second)
	for d.even.Load() == nil && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if d.even.Load() == nil {
		t.Fatalf("no key after the ECM: %+v", d.Stats())
	}
	if d.Stats().CAID != 0x0604 || !d.Stats().Scrambled {
		t.Fatalf("stats = %+v", d.Stats())
	}

	plain := bytes.Repeat([]byte("nodo-video-payload!"), 10)[:184]
	scr := append([]byte(nil), plain...)
	csa.NewKey(even).Encrypt(scr)
	p := packet(vidPID, 0, scr, false, 2)
	if !feed(p) {
		t.Fatal("packet dropped")
	}
	if !bytes.Equal(p[4:], plain) || p[3]>>6 != 0 {
		t.Fatal("payload not restored or scrambling bits not cleared")
	}

	// An odd packet before the odd key exists is dropped, not forwarded scrambled.
	q := packet(vidPID, 1, scr, false, 3)
	if feed(q) {
		t.Fatal("scrambled packet without a key was forwarded")
	}
	if st := d.Stats(); st.Dropped != 1 || st.Descrambled != 1 {
		t.Fatalf("stats = %+v", st)
	}
	_ = req.asked.Load()
}

func TestParseCA(t *testing.T) {
	loop := []byte{0x0e, 0x01, 0xaa, 0x09, 0x07, 0x05, 0x00, 0xe1, 0x23, 0x14, 0x03, 0x01}
	got := ParseCA(loop)
	if len(got) != 1 || got[0].CAID != 0x0500 || got[0].PID != 0x123 {
		t.Fatalf("got %+v", got)
	}
}

// withCRC appends the CRC-32 that PSI sections end with, after fixing section_length.
func withCRC(sec []byte) []byte {
	n := len(sec) - 3 + 4
	sec[1] = sec[1]&0xf0 | byte(n>>8)&0x0f
	sec[2] = byte(n)
	c := ts.CRC32(sec)
	return append(sec, byte(c>>24), byte(c>>16), byte(c>>8), byte(c))
}

func TestAnEvenAnswerWithAValidOddHalfSetsBothKeys(t *testing.T) {
	d := New(1, nil)
	defer d.Close()
	var cw softcam.CW
	e, o := goodCW(1), goodCW(0x60)
	copy(cw[:8], e[:])
	copy(cw[8:], o[:])
	d.apply(0x80, cw)
	if d.even.Load() == nil || d.odd.Load() == nil {
		t.Fatal("both control words should be installed")
	}
	var onlyOdd softcam.CW
	copy(onlyOdd[8:], o[:])
	d2 := New(1, nil)
	defer d2.Close()
	d2.apply(0x81, onlyOdd)
	if d2.even.Load() != nil || d2.odd.Load() == nil {
		t.Fatal("an odd ECM with an empty even half must set only the odd key")
	}
}

func TestProcessChunkMatchesProcess(t *testing.T) {
	var cw softcam.CW
	e, o := goodCW(3), goodCW(0x70)
	copy(cw[:8], e[:])
	copy(cw[8:], o[:])
	mk := func() *Descrambler {
		d := New(1, nil)
		d.apply(0x80, cw)
		return d
	}
	ek, ok := csa.NewKey(e), csa.NewKey(o)
	// 150 scrambled packets of mixed parity, some with an adaptation field, plus clear ones; the last pair has no key
	var in []byte
	for i := 0; i < 150; i++ {
		pl := make([]byte, 184)
		for j := range pl {
			pl[j] = byte(i*7 + j)
		}
		sc := byte(2)
		key := ek
		if i%3 == 0 {
			sc, key = 3, ok
		}
		p := packet(0x100, byte(i&15), pl, false, sc)
		if i%11 == 5 {
			p[3] |= 0x20
			p[4] = 10
			key.Encrypt(p[15:])
		} else {
			key.Encrypt(p[4:])
		}
		in = append(in, p...)
		if i%9 == 0 {
			in = append(in, packet(0x100, 0, []byte{1, 2, 3}, false, 0)...)
		}
	}
	a := append([]byte(nil), in...)
	d1 := mk()
	var want []byte
	for off := 0; off+ts.PacketSize <= len(a); off += ts.PacketSize {
		if d1.Process(a[off : off+ts.PacketSize]) {
			want = append(want, a[off:off+ts.PacketSize]...)
		}
	}
	got := mk().ProcessChunk(append([]byte(nil), in...))
	if !bytes.Equal(got, want) {
		t.Fatal("ProcessChunk output differs from Process")
	}
	// Without the odd key the odd packets are dropped by both.
	d3 := New(1, nil)
	var evenOnly softcam.CW
	copy(evenOnly[:8], e[:])
	d3.apply(0x80, evenOnly)
	d3.odd.Store(nil)
	b := append([]byte(nil), in...)
	d4 := New(1, nil)
	d4.apply(0x80, evenOnly)
	d4.odd.Store(nil)
	var want2 []byte
	for off := 0; off+ts.PacketSize <= len(b); off += ts.PacketSize {
		if d4.Process(b[off : off+ts.PacketSize]) {
			want2 = append(want2, b[off:off+ts.PacketSize]...)
		}
	}
	if got2 := d3.ProcessChunk(append([]byte(nil), in...)); !bytes.Equal(got2, want2) {
		t.Fatal("dropping differs")
	}
}
