//go:build linux

package dvb

import (
	"testing"
	"unsafe"
)

// The kernel's structures are fixed: a wrong size would make every ioctl number wrong.
func TestKernelStructureSizes(t *testing.T) {
	want := map[string][2]uintptr{
		"dtv_property":   {unsafe.Sizeof(dtvProperty{}), 72 + (unsafe.Sizeof(uintptr(0)) - 4)}, // 72 on 32-bit, 76 on 64-bit
		"dtv_properties": {unsafe.Sizeof(dtvProperties{}), 2 * unsafe.Sizeof(uintptr(0))},
		"dmx_pes_filter": {unsafe.Sizeof(dmxPESFilter{}), 20},
	}
	for name, v := range want {
		if v[0] != v[1] {
			t.Errorf("%s is %d bytes, the kernel's is %d", name, v[0], v[1])
		}
	}
}

func TestIoctlNumbers(t *testing.T) {
	// Known values on 64-bit Linux (from <linux/dvb/frontend.h> and <linux/dvb/dmx.h>).
	if unsafe.Sizeof(uintptr(0)) == 8 {
		if feSetProperty != 0x40106f52 {
			t.Errorf("FE_SET_PROPERTY = %#x, want 0x40106f52", feSetProperty)
		}
		if dmxSetFilter != 0x40146f2c {
			t.Errorf("DMX_SET_PES_FILTER = %#x, want 0x40146f2c", dmxSetFilter)
		}
	}
	if feReadStatus != 0x80046f45 || feSetTone != 0x6f42 || feSetVoltage != 0x6f43 || dmxStart != 0x6f29 {
		t.Errorf("simple ioctl numbers are off: %#x %#x %#x %#x", feReadStatus, feSetTone, feSetVoltage, dmxStart)
	}
}

func TestTunePropertiesEndWithTune(t *testing.T) {
	a := sat(11880, "V")
	id := 3
	a.Tune.StreamID = &id
	p, _ := a.Plan()
	props := tuneProperties(a, p)
	if props[0][0] != dtvClear || props[len(props)-1][0] != dtvTune {
		t.Fatalf("a tune must start with a clear and end with the tune command: %v", props)
	}
	var sawStream, sawSystem bool
	for _, kv := range props {
		if kv[0] == dtvStreamID && kv[1] == 3 {
			sawStream = true
		}
		if kv[0] == dtvDeliverySystem && kv[1] == sysDVBS2 {
			sawSystem = true
		}
	}
	if !sawStream || !sawSystem {
		t.Fatalf("missing properties: %v", props)
	}
}
