package ts

import (
	"bytes"
	"testing"
)

func TestHideCaptionsChangesOnlyThePayloadType(t *testing.T) {
	// AUD, then an SEI with pic timing (1), captions (4, with an emulation-prevented 00 00 03 inside) and
	// unregistered data (5), then a slice whose bytes contain a 4.
	es := []byte{0, 0, 0, 1, 0x09, 0xF0,
		0, 0, 1, 0x06,
		0x01, 0x02, 0xAA, 0xBB,
		0x04, 0x09, 0xB5, 0x00, 0x31, 0x00, 0x00, 0x03, 0x01, 'G', 'A',
		0x05, 0x01, 0x04,
		0x80,
		0, 0, 1, 0x65, 0x04, 0x04, 0x06}
	want := append([]byte(nil), es...)
	want[14] = 0x05
	for split := 1; split < len(es); split++ { // any packet boundary
		got := append([]byte(nil), es...)
		var s CaptionState
		n := HideCaptions(got[:split], &s) + HideCaptions(got[split:], &s)
		if n != 1 || !bytes.Equal(got, want) {
			t.Fatalf("split %d: %d changed, got % x", split, n, got)
		}
	}
}
