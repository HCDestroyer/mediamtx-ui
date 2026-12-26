package gear

import (
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

func machine() (cpu string, memoryMB int) {
	if k, err := registry.OpenKey(registry.LOCAL_MACHINE, `HARDWARE\DESCRIPTION\System\CentralProcessor\0`, registry.QUERY_VALUE); err == nil {
		cpu, _, _ = k.GetStringValue("ProcessorNameString")
		k.Close()
	}
	var m struct {
		length, load                                                uint32
		total, free, pageTotal, pageFree, virtTotal, virtFree, extd uint64
	}
	m.length = uint32(unsafe.Sizeof(m))
	if r, _, _ := windows.NewLazySystemDLL("kernel32.dll").NewProc("GlobalMemoryStatusEx").Call(uintptr(unsafe.Pointer(&m))); r != 0 {
		memoryMB = int(m.total >> 20)
	}
	return cpu, memoryMB
}

// adapter is DXGI_ADAPTER_DESC1.
type adapter struct {
	description                        [128]uint16
	vendor, device, subsystem, version uint32
	videoMemory, systemMemory, shared  uintptr
	luid                               [2]uint32
	flags                              uint32
}

// object is a COM object: it begins with the address of its methods.
type object struct{ methods *[16]uintptr }

func (o *object) call(method int, args ...uintptr) uintptr {
	r, _, _ := syscall.SyscallN(o.methods[method], append([]uintptr{uintptr(unsafe.Pointer(o))}, args...)...)
	return r
}

// cards asks DXGI, which also knows the second card of a laptop, that has no screen of its own.
func cards() []GPU {
	create := windows.NewLazySystemDLL("dxgi.dll").NewProc("CreateDXGIFactory1")
	if create.Find() != nil {
		return nil
	}
	iid := windows.GUID{Data1: 0x770aae78, Data2: 0xf26f, Data3: 0x4dba, Data4: [8]byte{0xa8, 0x29, 0x25, 0x3c, 0x83, 0xd1, 0xb3, 0x87}}
	var factory *object
	if r, _, _ := create.Call(uintptr(unsafe.Pointer(&iid)), uintptr(unsafe.Pointer(&factory))); r != 0 || factory == nil {
		return nil
	}
	defer factory.call(2)
	var out []GPU
	for i := range uintptr(16) {
		var a *object
		if factory.call(12, i, uintptr(unsafe.Pointer(&a))) != 0 || a == nil {
			break
		}
		var d adapter
		ok := a.call(10, uintptr(unsafe.Pointer(&d))) == 0
		a.call(2)
		if ok && d.flags&2 == 0 { // 2: made by software
			out = append(out, GPU{Name: windows.UTF16ToString(d.description[:]), Maker: maker(d.vendor), MemoryMB: int(d.videoMemory >> 20)})
		}
	}
	return out
}
