//go:build windows

package capture

// The few WASAPI and MMDevice COM interfaces the booth needs, called through their vtables. Method indexes follow
// the interface declarations in mmdeviceapi.h, audioclient.h and propsys.h (IUnknown takes 0 to 2).

import (
	"fmt"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	ole32                = windows.NewLazySystemDLL("ole32.dll")
	procCoCreateInstance = ole32.NewProc("CoCreateInstance")
	procCoTaskMemFree    = ole32.NewProc("CoTaskMemFree")
	procPropVariantClear = ole32.NewProc("PropVariantClear")
	avrt                 = windows.NewLazySystemDLL("avrt.dll")
	procAvSetMmThread    = avrt.NewProc("AvSetMmThreadCharacteristicsW")
	procAvRevertMmThread = avrt.NewProc("AvRevertMmThreadCharacteristics")
)

var (
	clsidMMDeviceEnumerator = guid("{BCDE0395-E52F-467C-8E3D-C4579291692E}")
	iidIMMDeviceEnumerator  = guid("{A95664D2-9614-4F35-A746-DE8DB63617E6}")
	iidIAudioClient         = guid("{1CB9AD4C-DBFA-4C32-B178-C2F568A703B2}")
	iidIAudioCaptureClient  = guid("{C8ADBD64-E71E-48A0-A4DE-185C395CD317}")
	subtypeFloat            = guid("{00000003-0000-0010-8000-00AA00389B71}")
	subtypePCM              = guid("{00000001-0000-0010-8000-00AA00389B71}")
	pkeyFriendlyName        = propertyKey{guid("{A45C254E-DF1C-4EFD-8020-67D146A850E0}"), 14}
)

const (
	clsctxAll      = 0x17
	eRender        = 0
	eCapture       = 1
	eConsole       = 0
	stateActive    = 1
	stgmRead       = 0
	vtLPWSTR       = 31
	sharedMode     = 0
	streamLoopback = 0x00020000
	streamAutoPCM  = 0x80000000 // AUDCLNT_STREAMFLAGS_AUTOCONVERTPCM
	streamSRC      = 0x08000000 // AUDCLNT_STREAMFLAGS_SRC_DEFAULT_QUALITY
	bufferSilent   = 0x2
	formatPCM      = 1
	formatFloat    = 3
	formatExt      = 0xFFFE

	errDeviceInvalidated = 0x88890004
	errUnsupportedFormat = 0x88890008
	errNotFound          = 0x80070490
)

func guid(s string) windows.GUID {
	g, err := windows.GUIDFromString(s)
	if err != nil {
		panic(err)
	}
	return g
}

type hresult uint32

func (h hresult) Error() string {
	switch h {
	case errDeviceInvalidated:
		return "the sound device was unplugged or disabled"
	case errUnsupportedFormat:
		return "the sound device does not take this audio format"
	case errNotFound:
		return "no such sound device"
	}
	return fmt.Sprintf("WASAPI error 0x%08X", uint32(h))
}

// com is a COM object: its first word points to its vtable.
type com struct{ vtbl *[16]uintptr }

func (o *com) call(method int, args ...uintptr) error {
	r, _, _ := syscall.SyscallN(o.vtbl[method], append([]uintptr{uintptr(unsafe.Pointer(o))}, args...)...)
	if int32(r) < 0 {
		return hresult(r)
	}
	return nil
}

func (o *com) release() {
	if o != nil {
		_, _, _ = syscall.SyscallN(o.vtbl[2], uintptr(unsafe.Pointer(o)))
	}
}

type propertyKey struct {
	fmtid windows.GUID
	pid   uint32
}

type propVariant struct {
	vt      uint16
	_, _, _ uint16
	val     unsafe.Pointer // the string, for VT_LPWSTR
	_       uintptr
}

// waveFormatExt is WAVEFORMATEXTENSIBLE, flat: WAVEFORMATEX is 18 bytes in C, and as a Go struct of its own it
// would be padded to 20, moving every field after it.
type waveFormatExt struct {
	tag            uint16
	channels       uint16
	samplesPerSec  uint32
	avgBytesPerSec uint32
	blockAlign     uint16
	bitsPerSample  uint16
	size           uint16 // bytes after these first 18: 22 for the extensible part
	validBits      uint16
	channelMask    uint32
	subFormat      windows.GUID
}

func newEnumerator() (*com, error) {
	var e *com
	r, _, _ := procCoCreateInstance.Call(uintptr(unsafe.Pointer(&clsidMMDeviceEnumerator)), 0, clsctxAll,
		uintptr(unsafe.Pointer(&iidIMMDeviceEnumerator)), uintptr(unsafe.Pointer(&e)))
	if int32(r) < 0 {
		return nil, hresult(r)
	}
	return e, nil
}

// IMMDeviceEnumerator
func enumEndpoints(e *com, flow uint32) ([]*com, error) {
	var col *com
	if err := e.call(3, uintptr(flow), stateActive, uintptr(unsafe.Pointer(&col))); err != nil {
		return nil, err
	}
	defer col.release()
	var n uint32
	if err := col.call(3, uintptr(unsafe.Pointer(&n))); err != nil {
		return nil, err
	}
	out := make([]*com, 0, n)
	for i := range n {
		var d *com
		if err := col.call(4, uintptr(i), uintptr(unsafe.Pointer(&d))); err == nil {
			out = append(out, d)
		}
	}
	return out, nil
}

func defaultEndpoint(e *com, flow uint32) (*com, error) {
	var d *com
	if err := e.call(4, uintptr(flow), eConsole, uintptr(unsafe.Pointer(&d))); err != nil {
		return nil, err
	}
	return d, nil
}

func endpointByID(e *com, id string) (*com, error) {
	p, err := windows.UTF16PtrFromString(id)
	if err != nil {
		return nil, err
	}
	var d *com
	if err := e.call(5, uintptr(unsafe.Pointer(p)), uintptr(unsafe.Pointer(&d))); err != nil {
		return nil, err
	}
	return d, nil
}

// IMMDevice
func deviceID(d *com) string {
	var p *uint16
	if d.call(5, uintptr(unsafe.Pointer(&p))) != nil || p == nil {
		return ""
	}
	defer procCoTaskMemFree.Call(uintptr(unsafe.Pointer(p)))
	return windows.UTF16PtrToString(p)
}

func deviceName(d *com) string {
	var store *com
	if d.call(4, stgmRead, uintptr(unsafe.Pointer(&store))) != nil {
		return ""
	}
	defer store.release()
	var v propVariant
	if store.call(5, uintptr(unsafe.Pointer(&pkeyFriendlyName)), uintptr(unsafe.Pointer(&v))) != nil {
		return ""
	}
	defer procPropVariantClear.Call(uintptr(unsafe.Pointer(&v)))
	if v.vt != vtLPWSTR || v.val == nil {
		return ""
	}
	return windows.UTF16PtrToString((*uint16)(v.val))
}

func activateClient(d *com) (*com, error) {
	var c *com
	if err := d.call(3, uintptr(unsafe.Pointer(&iidIAudioClient)), clsctxAll, 0, uintptr(unsafe.Pointer(&c))); err != nil {
		return nil, err
	}
	return c, nil
}

// IAudioClient
func clientInit(c *com, flags uint32, bufferDur int64, f unsafe.Pointer) error {
	return c.call(3, sharedMode, uintptr(flags), uintptr(bufferDur), 0, uintptr(f), 0)
}

func clientMixFormat(c *com) (*waveFormatExt, func(), error) {
	var p *waveFormatExt
	if err := c.call(8, uintptr(unsafe.Pointer(&p))); err != nil {
		return nil, nil, err
	}
	return p, func() { procCoTaskMemFree.Call(uintptr(unsafe.Pointer(p))) }, nil
}

func clientStart(c *com) error { return c.call(10) }
func clientStop(c *com) error  { return c.call(11) }

func clientCapture(c *com) (*com, error) {
	var cc *com
	if err := c.call(14, uintptr(unsafe.Pointer(&iidIAudioCaptureClient)), uintptr(unsafe.Pointer(&cc))); err != nil {
		return nil, err
	}
	return cc, nil
}

// IAudioCaptureClient
func captureBuffer(cc *com) (data unsafe.Pointer, frames, flags uint32, err error) {
	var devPos, qpcPos uint64
	err = cc.call(3, uintptr(unsafe.Pointer(&data)), uintptr(unsafe.Pointer(&frames)), uintptr(unsafe.Pointer(&flags)),
		uintptr(unsafe.Pointer(&devPos)), uintptr(unsafe.Pointer(&qpcPos)))
	return
}

func captureRelease(cc *com, frames uint32) error { return cc.call(4, uintptr(frames)) }

func captureNext(cc *com) (uint32, error) {
	var n uint32
	err := cc.call(5, uintptr(unsafe.Pointer(&n)))
	return n, err
}

// proAudio puts the calling thread in the MMCSS «Pro Audio» class, so Windows schedules it ahead of other work.
func proAudio() func() {
	if procAvSetMmThread.Find() != nil {
		return func() {}
	}
	name, _ := windows.UTF16PtrFromString("Pro Audio")
	var idx uint32
	h, _, _ := procAvSetMmThread.Call(uintptr(unsafe.Pointer(name)), uintptr(unsafe.Pointer(&idx)))
	if h == 0 {
		return func() {}
	}
	return func() { procAvRevertMmThread.Call(h) }
}
