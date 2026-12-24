package main

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

// The window draws its own title bar (titlebar_windows.go, in the page), as Nodo Play's does: Windows' caption is
// taken away, while the window keeps its borders for resizing, its shadow, the snap layouts and its place in the
// taskbar.

var (
	procSetWindowLongPtrW  = user32.NewProc("SetWindowLongPtrW")
	procCallWindowProcW    = user32.NewProc("CallWindowProcW")
	procSetWindowPos       = user32.NewProc("SetWindowPos")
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
	wmShowWindow     = 0x0018
	wmNCCalcSize     = 0x0083
	wmNCLButtonDown  = 0x00A1
	htCaption        = 2
	swMaximize       = 3
	swMinimize       = 6
	smCYFrame        = 33
	smCXPaddedBorder = 92
	swpNoZOrder      = 0x0004
	swpNoOwnerZOrder = 0x0200
	swpFrameChanged  = 0x0020
)

type rect struct{ Left, Top, Right, Bottom int32 }

type ncCalcSizeParams struct {
	Rgrc  [3]rect
	Lppos uintptr
}

// frame is the cabina's window, with its own title bar.
type frame struct {
	hwnd    uintptr
	onState func(string) // the page's title bar hears "max" or "normal"
	onHide  func(bool)   // the page hears it is out of sight, or back
	tray    *tray
}

var (
	theFrame  *frame
	frameOld  uintptr
	frameProc = windows.NewCallback(frameWndProc)
)

// own takes the caption away; onState hears the window's state whenever it changes size.
func (f *frame) own(onState func(string)) {
	f.onState = onState
	theFrame = f
	frameOld, _, _ = procSetWindowLongPtrW.Call(f.hwnd, gwlpWndProc, frameProc)
	procSetWindowPos.Call(f.hwnd, 0, 0, 0, 0, 0, swpNoZOrder|swpNoOwnerZOrder|swpFrameChanged|0x0001|0x0002)
}

func frameWndProc(hwnd, msg, wp, lp uintptr) uintptr {
	f := theFrame
	if f != nil && f.tray != nil {
		if r, done := f.trayMessage(msg, wp, lp); done {
			return r
		}
	}
	if msg == wmShowWindow && f != nil && f.onHide != nil {
		f.onHide(wp == 0)
	}
	switch {
	case msg == wmNCCalcSize && wp != 0 && f != nil:
		// Windows works out the borders; the top one, where the caption was, is given back to the page. A maximized
		// window reaches past the screen by its border, so it keeps that much at the top.
		p := (*ncCalcSizeParams)(unsafe.Add(nil, lp)) // lp is a pointer Windows owns
		top := p.Rgrc[0].Top
		r, _, _ := procCallWindowProcW.Call(frameOld, hwnd, msg, wp, lp)
		p.Rgrc[0].Top = top
		if f.zoomed() {
			dpi, _, _ := procGetDpiForWindow.Call(hwnd)
			fy, _, _ := procGetSystemMetricDpi.Call(smCYFrame, dpi)
			pad, _, _ := procGetSystemMetricDpi.Call(smCXPaddedBorder, dpi)
			p.Rgrc[0].Top += int32(fy + pad)
		}
		return r
	case msg == wmSize && f != nil && f.onState != nil:
		r, _, _ := procCallWindowProcW.Call(frameOld, hwnd, msg, wp, lp)
		f.onState(f.state())
		return r
	}
	r, _, _ := procCallWindowProcW.Call(frameOld, hwnd, msg, wp, lp)
	return r
}

func (f *frame) zoomed() bool {
	z, _, _ := procIsZoomed.Call(f.hwnd)
	return z != 0
}

func (f *frame) state() string {
	if f.zoomed() {
		return "max"
	}
	return "normal"
}

// drag moves the window as its caption would: the page calls it when the mouse goes down on its title bar.
func (f *frame) drag() {
	procReleaseCapture.Call()
	procPostMessageW.Call(f.hwnd, wmNCLButtonDown, htCaption, 0)
}

func (f *frame) minimize() { procShowWindow.Call(f.hwnd, swMinimize) }

func (f *frame) toggleMaximize() {
	if f.zoomed() {
		procShowWindow.Call(f.hwnd, swRestore)
	} else {
		procShowWindow.Call(f.hwnd, swMaximize)
	}
}

func (f *frame) close() { procPostMessageW.Call(f.hwnd, wmClose, 0, 0) }
