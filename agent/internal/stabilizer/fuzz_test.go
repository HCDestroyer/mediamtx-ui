package stabilizer

import (
	"testing"
	"time"

	"nodo/agent/internal/ts"
)

// FuzzPipeline feeds arbitrary bytes, cut into 188-byte packets exactly as the runtime does, through an
// analyzer and a stabilizer. Whatever the network sends, the agent must not panic and must only ever emit
// whole packets.
func FuzzPipeline(f *testing.F) {
	good := make([]byte, 0, 4*ts.PacketSize)
	pat := ts.SectionPackets(ts.PIDPAT, ts.BuildPAT(1, 0, 100, 4096), new(byte))
	pmt := ts.SectionPackets(4096, ts.BuildPMT(ts.PMT{Program: 100, PCRPID: 256, Streams: []ts.ESInfo{{PID: 256, StreamType: 0x1b}, {PID: 257, StreamType: 0x0f, Descriptors: ts.LanguageDescriptor("spa")}}}), new(byte))
	for _, p := range append(pat, pmt...) {
		good = append(good, p...)
	}
	f.Add(good)
	f.Add([]byte{})
	f.Add(make([]byte, ts.PacketSize*3))
	f.Add([]byte{0x47, 0x1f, 0xff, 0x30, 0xff, 0xff, 0xff})

	profile := Profile{
		ServiceID: 100, PMTPID: 4096,
		Streams: []OutStream{
			{PID: 256, Selector: Selector{Kind: ts.KindVideo}},
			{PID: 257, Selector: Selector{Kind: ts.KindAudio, Lang: "spa", FallbackAny: true}},
			{PID: 258, Selector: Selector{Kind: ts.KindAudio, Lang: "eng"}},
		},
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		an := ts.NewAnalyzer(0)
		st, err := New(profile)
		if err != nil {
			t.Fatal(err)
		}
		now := time.Unix(1_700_000_000, 0)
		emit := func(p []byte) {
			if len(p) != ts.PacketSize {
				t.Fatalf("emitted %d bytes", len(p))
			}
		}
		for off := 0; off+ts.PacketSize <= len(data); off += ts.PacketSize {
			p := append([]byte(nil), data[off:off+ts.PacketSize]...)
			now = now.Add(5 * time.Millisecond)
			if an.Feed(p) {
				st.SetProgram(an.Current(), false)
			}
			st.Process(p, now, emit)
		}
		st.SetProgram(nil, true)
		st.Tick(now.Add(time.Second), emit)
	})
}
