package stabilizer

import (
	"bytes"
	"testing"
	"time"

	"nodo/agent/internal/ts"
)

// sections returns the sections the output carries on one PID.
func (r *run) sections(pid uint16) [][]byte {
	var asm ts.Assembler
	var out [][]byte
	for _, p := range r.out {
		if ts.PID(p) == pid {
			out = append(out, asm.Push(p)...)
		}
	}
	return out
}

func TestNoNITWithoutAChannelNumber(t *testing.T) {
	r := newRun(t, profile)
	r.advance(3 * time.Second)
	if r.pids()[ts.PIDNIT] != 0 {
		t.Fatal("a NIT was sent without an LCN")
	}
	pat := r.sections(ts.PIDPAT)[0]
	if len(pat) != 16 { // header 8 + one program 4 + CRC 4
		t.Fatalf("PAT has %d bytes", len(pat))
	}
}

func TestNITCarriesTheChannelNumber(t *testing.T) {
	p := profile
	p.LCN = 105
	r := newRun(t, p)
	r.advance(100 * time.Millisecond)
	r.advance(2100 * time.Millisecond)
	nits := r.sections(ts.PIDNIT)
	if len(nits) != 2 {
		t.Fatalf("NIT sections: %d, want one at start and one after 2 s", len(nits))
	}
	if r.ccBreaks(ts.PIDNIT) != 0 {
		t.Fatal("continuity breaks on the NIT")
	}
	nit := nits[0]
	if nit[0] != 0x40 {
		t.Fatalf("table id %#x", nit[0])
	}
	if ts.CRC32(nit) != 0 {
		t.Fatal("bad CRC")
	}
	if !bytes.Contains(nit, []byte{0x40, 0x04, 'N', 'o', 'd', 'o'}) {
		t.Fatal("network name is not the provider")
	}
	// EACEM private data specifier, then the logical channel descriptor: service 100, visible, LCN 105.
	if !bytes.Contains(nit, []byte{0x5F, 0x04, 0, 0, 0, 0x28, 0x83, 0x04, 0, 100, 0xFC, 105}) {
		t.Fatalf("no LCN descriptor in % x", nit)
	}
	if !bytes.Contains(nit, []byte{0x41, 0x03, 0, 100, 0x01}) {
		t.Fatal("no service list")
	}
	pat, err := ts.ParsePAT(r.sections(ts.PIDPAT)[0])
	if err != nil || pat.Programs[100] != 4096 {
		t.Fatalf("PAT %+v %v", pat, err)
	}
	if raw := r.sections(ts.PIDPAT)[0]; !bytes.Contains(raw[8:12], []byte{0, 0, 0xE0, 0x10}) {
		t.Fatalf("PAT does not point to the NIT: % x", raw)
	}
}

func TestNITHighChannelNumbers(t *testing.T) {
	sec := ts.BuildNIT(1, "Hotel", 7, 1, 7, 0x01, 1023)
	if !bytes.Contains(sec, []byte{0x83, 0x04, 0, 7, 0xFF, 0xFF}) {
		t.Fatalf("% x", sec)
	}
	p := profile
	p.LCN = 1024
	if err := p.Validate(); err == nil {
		t.Fatal("LCN 1024 accepted")
	}
	p.LCN = 0
	p.Streams = append(p.Streams, OutStream{PID: 0x10})
	if err := p.Validate(); err == nil {
		t.Fatal("a stream on the NIT PID accepted")
	}
}
