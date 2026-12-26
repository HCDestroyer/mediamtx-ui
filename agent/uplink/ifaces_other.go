//go:build !windows && !linux

package uplink

// details: here the system tells no more than the address. Any interface may have a way out.
func details() func(*Iface) { return func(i *Iface) { i.Gateway = true } }
