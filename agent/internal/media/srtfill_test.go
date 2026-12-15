package media

import (
	"testing"

	"nodo/agent/internal/ts"
)

func TestDroppedSRTPacketsBecomeNulls(t *testing.T) {
	if got := lostPackets(10, 12, 7); got != 14 {
		t.Fatalf("2 SRT packets of 7 TS packets: %d", got)
	}
	if got := lostPackets(10, 10, 7); got != 0 {
		t.Fatalf("no drop: %d", got)
	}
	if got := lostPackets(12, 10, 7); got != 0 {
		t.Fatalf("a counter that went back (new connection): %d", got)
	}
	if got := lostPackets(0, 1000, 7); got != maxFill {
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
