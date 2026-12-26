//go:build !windows

package link

import (
	"os"
	"path/filepath"
	"slices"
)

// running gives the programs that are open with one of these names.
func running(names ...string) (paths []string) {
	found, _ := filepath.Glob("/proc/[0-9]*/exe")
	for _, f := range found {
		if p, err := os.Readlink(f); err == nil && slices.Contains(names, filepath.Base(p)) {
			paths = append(paths, p)
		}
	}
	return paths
}
