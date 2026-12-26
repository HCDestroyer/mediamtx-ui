package link

import (
	"slices"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

// running gives the programs that are open with one of these names.
func running(names ...string) (paths []string) {
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil
	}
	defer windows.CloseHandle(snap)
	var e windows.ProcessEntry32
	e.Size = uint32(unsafe.Sizeof(e))
	for err = windows.Process32First(snap, &e); err == nil; err = windows.Process32Next(snap, &e) {
		if !slices.Contains(names, strings.ToLower(windows.UTF16ToString(e.ExeFile[:]))) {
			continue
		}
		h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, e.ProcessID)
		if err != nil {
			continue
		}
		buf := make([]uint16, 1024)
		n := uint32(len(buf))
		if windows.QueryFullProcessImageName(h, 0, &buf[0], &n) == nil {
			paths = append(paths, windows.UTF16ToString(buf[:n]))
		}
		windows.CloseHandle(h)
	}
	return paths
}
