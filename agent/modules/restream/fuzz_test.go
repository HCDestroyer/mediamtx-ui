package restream

import (
	"bytes"
	"testing"
	"time"

	"nodo/agent/internal/ts"
)

// Whatever comes in from a channel, nothing here falls or grows without end.
func FuzzWhatComesIn(f *testing.F) {
	video := make([]byte, 188*6)
	for i := 0; i < len(video); i += 188 {
		copy(video[i:], []byte{ts.SyncByte, 0x41, 0, 0x30, 7, 0x50, 0, 0, 0, 0, 0, 0, 0, 0, 1, 0xE0, 0, 0, 0x80, 0x80, 5, 0x21, 0, 1, 0, 1, 0, 0, 1, 0x67})
	}
	var cc byte
	tables := bytes.Join(append(ts.SectionPackets(ts.PIDPAT, ts.BuildPAT(1, 0, 1, 0x1000), &cc),
		ts.SectionPackets(0x1000, ts.BuildPMT(ts.PMT{Program: 1, PCRPID: 0x100, Streams: []ts.ESInfo{{PID: 0x100, StreamType: 0x1B}}}), &cc)...), nil)
	f.Add(append(tables, video...), uint16(188))
	f.Add(video, uint16(100))
	f.Fuzz(func(t *testing.T, b []byte, size uint16) {
		var tp tap
		all := bytes.Clone(b)
		var made pictures
		w, fn := newWatch(), newFan()
		s := fn.subscribe(nil)
		sent := 0
		tp.attach(func(b []byte) {
			w.feed(b)
			made.write(b, func(b []byte) { sent += len(b); fn.write(b, time.Now()) })
		})
		for step := int(size%2000) + 1; len(b) > 0; b = b[min(step, len(b)):] {
			tp.take(b[:min(step, len(b))])
		}
		made.flush(func(b []byte) { sent += len(b); fn.write(b, time.Now()) })
		_ = fromPicture(all)
		_, _ = fn.next(), fn.lastAt()
		got := 0
		for !s.q.empty() {
			p, _ := s.q.pop(t.Context())
			got += len(p)
		}
		if got != sent || sent%ts.PacketSize != 0 {
			t.Errorf("%d of %d", got, sent)
		}
	})
}
