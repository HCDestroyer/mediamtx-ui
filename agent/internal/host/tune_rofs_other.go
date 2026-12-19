//go:build !linux

package host

func isReadOnlyFS(error) bool { return false }
