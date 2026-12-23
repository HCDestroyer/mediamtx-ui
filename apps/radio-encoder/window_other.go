//go:build !windows

package main

import "errors"

// window: the booth's window is Windows only; elsewhere the cloud booth (serve) gives the same interface.
func window([]string) {
	fail(errors.New("the window is for Windows: use serve for the cloud booth"))
}
