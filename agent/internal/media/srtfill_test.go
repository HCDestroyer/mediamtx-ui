package media

import (
	"testing"

	"github.com/datarhei/gosrt/circular"
	"github.com/datarhei/gosrt/packet"

	"nodo/agent/internal/ts"
)

func TestDroppedSRTPacketsBecomeNulls(t *testing.T) {
	n := func(v uint32) circular.Number { return circular.New(v, packet.MAX_SEQUENCENUMBER) }
	if got := lostPackets(n(10), n(13), 7); got != 14 {
		t.Fatalf("2 SRT packets of 7 TS packets missing: %d", got)
	}
	if got := lostPackets(n(10), n(11), 7); got != 0 {
		t.Fatalf("in sequence: %d", got)
	}
	if got := lostPackets(n(12), n(10), 7); got != 0 {
		t.Fatalf("going back: %d", got)
	}
	if got := lostPackets(n(packet.MAX_SEQUENCENUMBER-1), n(1), 7); got != 14 {
		t.Fatalf("across the wrap: %d", got)
	}
	if got := lostPackets(n(0), n(1000), 7); got != maxFill {
		t.Fatalf("a long outage is bounded: %d", got)
	}
	var out []byte
	emitNulls(14, func(b []byte) { out = append(out, b...) })
	if len(out) != 14*ts.PacketSize {
		t.Fatalf("%d bytes", len(out))
	}
	for o := 0; o < len(out); o += ts.PacketSize {
		if out[o] != ts.SyncByte || ts.PID(out[o:o+ts.PacketSize]) != 0x1FFF {
			t.Fatalf("packet at %d is not a null packet", o)
		}
	}
}
