//go:build !linux

package host

func statDisk(string) (uint64, uint64, bool) { return 0, 0, false }
