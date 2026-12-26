//go:build !windows

package main

func attachConsole() {}

// window: elsewhere the page opens in a browser.
func window() { serve(nil) }
