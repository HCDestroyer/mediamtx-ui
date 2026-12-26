//go:build !windows && !linux

package gear

func machine() (string, int) { return "", 0 }

func cards() []GPU { return nil }
