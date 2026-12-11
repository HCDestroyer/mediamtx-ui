//go:build linux

package host

import "syscall"

func statDisk(path string) (totalMB, freeMB uint64, ok bool) {
	var st syscall.Statfs_t
	if err := syscall.Statfs(path, &st); err != nil {
		return 0, 0, false
	}
	bs := uint64(st.Bsize)
	return st.Blocks * bs >> 20, st.Bavail * bs >> 20, true
}
