package stabilizer

import (
	"os"
	"testing"
	"time"

	"nodo/agent/internal/ts"
)

// TestStampPacingOnARecording runs a recorded stream through the stabilizer with a constant rate and
// paceByTimestamps, the packets arriving at the pace of their own PCR, and writes the output for analysis. It runs
// only when NODO_STAMP_IN names the recording (NODO_STAMP_OUT the output, NODO_STAMP_OFF=1 for the comparison
// without the option).
func TestStampPacingOnARecording(t *testing.T) {
	in := os.Getenv("NODO_STAMP_IN")
	if in == "" {
		t.Skip("NODO_STAMP_IN not set")
	}
	data, err := os.ReadFile(in)
	if err != nil {
		t.Fatal(err)
	}
	prof := Profile{
		ServiceID: 76, PMTPID: 4096, Name: "prueba", CBRKbps: 4000, PaceByTimestamps: os.Getenv("NODO_STAMP_OFF") == "", HideCaptions: os.Getenv("NODO_HIDE") != "",
		Streams: []OutStream{
			{PID: 1229, Selector: Selector{Kind: ts.KindVideo}},
			{PID: 1221, Selector: Selector{Kind: ts.KindAudio, FallbackAny: true}},
		},
	}
	st, err := New(prof)
	if err != nil {
		t.Fatal(err)
	}
	n := len(data) / ts.PacketSize
	// Arrival of each packet: interpolated between the PCRs of the first PID that carries one.
	at := make([]float64, n)
	pcrPID, lastI, lastV := -1, -1, 0.0
	for i := 0; i < n; i++ {
		p := data[i*ts.PacketSize : (i+1)*ts.PacketSize]
		v, ok := ts.PCR(p)
		if !ok || (pcrPID >= 0 && int(ts.PID(p)) != pcrPID) {
			continue
		}
		pcrPID = int(ts.PID(p))
		sec := float64(v) / 27e6
		if lastI >= 0 && sec > lastV && sec-lastV < 1 {
			for j := lastI + 1; j <= i; j++ {
				at[j] = at[lastI] + (sec-lastV)*float64(j-lastI)/float64(i-lastI)
			}
		} else if lastI >= 0 {
			for j := lastI + 1; j <= i; j++ {
				at[j] = at[lastI]
			}
		}
		lastI, lastV = i, sec
	}
	for j := lastI + 1; j < n; j++ {
		at[j] = at[lastI]
	}
	var out []byte
	sink := func(p []byte) { out = append(out, p...) }
	an := ts.NewAnalyzer(0)
	t0 := time.Unix(10000, 0)
	first := true
	for i := 0; i < n; i++ {
		p := data[i*ts.PacketSize : (i+1)*ts.PacketSize]
		if p[0] != ts.SyncByte {
			continue
		}
		if an.Feed(p) || first {
			if an.Current() != nil {
				st.SetProgram(an.Current(), false)
				first = false
			}
		}
		st.Process(p, t0.Add(time.Duration(at[i]*float64(time.Second))), sink)
	}
	m := st.mux
	t.Logf("in %d packets, out %d (nulls %d), jumps %d (%s), overflow %d, captions hidden %d", n, len(out)/ts.PacketSize, st.NullPackets, m.Jumps, m.JumpWhy, m.Overflow, st.HiddenCaptions)
	if o := os.Getenv("NODO_STAMP_OUT"); o != "" {
		if err := os.WriteFile(o, out, 0o644); err != nil {
			t.Fatal(err)
		}
	}
}
