//go:build !windows && !linux && !darwin

package uplink

// bindTo: the source address alone chooses the way here.
func bindTo(int, int) error { return nil }
