package main

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

// The window draws its own title bar (titlebar.go, in the page): Windows' caption is taken away, while the window
// keeps its borders for resizing, its shadow, the snap layouts and its place in the taskbar.

var (
	procSetWindowLongPtrW  = user32.NewProc("SetWindowLongPtrW")
	procCallWindowProcW    = user32.NewProc("CallWindowProcW")
	procGetSystemMetricDpi = user32.NewProc("GetSystemMetricsForDpi")
	procGetDpiForWindow    = user32.NewProc("GetDpiForWindow")
	procIsZoomed           = user32.NewProc("IsZoomed")
	procReleaseCapture     = user32.NewProc("ReleaseCapture")
	procPostMessageW       = user32.NewProc("PostMessageW")
)

const (
	gwlpWndProc      = ^uintptr(3) // -4
	wmSize           = 0x0005
	wmClose          = 0x0010
	wmNCCalcSize     = 0x0083
	wmNCLButtonDown  = 0x00A1
	htCaption        = 2
	swMinimize       = 6
	smCYFrame        = 33
	smCXPaddedBorder = 92
)

type ncCalcSizeParams struct {
	Rgrc  [3]rect
	Lppos uintptr
}

var (
	frameWin  *window
	frameOld  uintptr
	frameProc = windows.NewCallback(frameWndProc)
)

// ownTitleBar takes the caption away; onState hears "max", "normal" or "full" whenever the window changes size.
func (w *window) ownTitleBar(onState func(string)) {
	w.onState = onState
	frameWin = w
	frameOld, _, _ = procSetWindowLongPtrW.Call(w.hwnd, gwlpWndProc, frameProc)
	procSetWindowPos.Call(w.hwnd, 0, 0, 0, 0, 0, swpNoZOrder|swpNoOwnerZOrder|swpFrameChanged|0x0001|0x0002)
}

func frameWndProc(hwnd, msg, wp, lp uintptr) uintptr {
	w := frameWin
	switch {
	case msg == wmNCCalcSize && wp != 0 && w != nil && !w.full:
		// Windows works out the borders; the top one, where the caption was, is given back to the page. A maximized
		// window reaches past the screen by its border, so it keeps that much at the top.
		p := (*ncCalcSizeParams)(unsafe.Add(nil, lp)) // lp is a pointer Windows owns
		top := p.Rgrc[0].Top
		r, _, _ := procCallWindowProcW.Call(frameOld, hwnd, msg, wp, lp)
		p.Rgrc[0].Top = top
		if w.zoomed() {
			dpi, _, _ := procGetDpiForWindow.Call(hwnd)
			fy, _, _ := procGetSystemMetricDpi.Call(smCYFrame, dpi)
			pad, _, _ := procGetSystemMetricDpi.Call(smCXPaddedBorder, dpi)
			p.Rgrc[0].Top += int32(fy + pad)
		}
		return r
	case msg == wmSize && w != nil && w.onState != nil:
		r, _, _ := procCallWindowProcW.Call(frameOld, hwnd, msg, wp, lp)
		w.onState(w.state())
		return r
	}
	r, _, _ := procCallWindowProcW.Call(frameOld, hwnd, msg, wp, lp)
	return r
}

func (w *window) zoomed() bool {
	z, _, _ := procIsZoomed.Call(w.hwnd)
	return z != 0
}

func (w *window) state() string {
	switch {
	case w.full:
		return "full"
	case w.zoomed():
		return "max"
	}
	return "normal"
}

// drag moves the window as its caption would: the page calls it when the mouse goes down on its title bar.
func (w *window) drag() {
	procReleaseCapture.Call()
	procPostMessageW.Call(w.hwnd, wmNCLButtonDown, htCaption, 0)
}

func (w *window) minimize() { procShowWindow.Call(w.hwnd, swMinimize) }

func (w *window) toggleMaximize() {
	if w.full {
		w.toggleFullscreen()
		return
	}
	if w.zoomed() {
		procShowWindow.Call(w.hwnd, swRestore)
	} else {
		procShowWindow.Call(w.hwnd, swMaximize)
	}
}

func (w *window) close() { procPostMessageW.Call(w.hwnd, wmClose, 0, 0) }
