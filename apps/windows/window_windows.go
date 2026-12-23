package main

import (
	"log"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	user32               = windows.NewLazySystemDLL("user32.dll")
	procGetWindowLongW   = user32.NewProc("GetWindowLongW")
	procSetWindowLongW   = user32.NewProc("SetWindowLongW")
	procSetWindowPos     = user32.NewProc("SetWindowPos")
	procShowWindow       = user32.NewProc("ShowWindow")
	procMonitorFromWin   = user32.NewProc("MonitorFromWindow")
	procGetMonitorInfoW  = user32.NewProc("GetMonitorInfoW")
	procGetWindowPlace   = user32.NewProc("GetWindowPlacement")
	procSetWindowPlace   = user32.NewProc("SetWindowPlacement")
	procFindWindowW      = user32.NewProc("FindWindowW")
	procSetForegroundWin = user32.NewProc("SetForegroundWindow")
	procMessageBoxW      = user32.NewProc("MessageBoxW")
	shell32              = windows.NewLazySystemDLL("shell32.dll")
	procShellExecuteW    = shell32.NewProc("ShellExecuteW")
)

const (
	gwlStyle           = ^uintptr(15) // -16
	wsOverlappedWindow = 0x00CF0000
	swpNoZOrder        = 0x0004
	swpNoOwnerZOrder   = 0x0200
	swpFrameChanged    = 0x0020
	swMaximize         = 3
	swRestore          = 9
	monitorNearest     = 2
	mbIconError        = 0x10
	mbIconInfo         = 0x40
)

type rect struct{ Left, Top, Right, Bottom int32 }

type monitorInfo struct {
	Size    uint32
	Monitor rect
	Work    rect
	Flags   uint32
}

type windowPlacement struct {
	Length, Flags, ShowCmd uint32
	MinPos, MaxPos         struct{ X, Y int32 }
	Normal                 rect
	Device                 rect
}

// window is the app's main window: maximized at start, full screen with F11 or a double click on the picture.
type window struct {
	hwnd    uintptr
	full    bool
	style   uintptr
	placed  windowPlacement
	onState func(string) // the page's title bar hears "max", "normal" or "full"
}

func (w *window) maximize() { procShowWindow.Call(w.hwnd, swMaximize) }

func (w *window) toggleFullscreen() {
	if !w.full {
		w.style, _, _ = procGetWindowLongW.Call(w.hwnd, gwlStyle)
		w.placed.Length = uint32(unsafe.Sizeof(w.placed))
		procGetWindowPlace.Call(w.hwnd, uintptr(unsafe.Pointer(&w.placed)))
		mon, _, _ := procMonitorFromWin.Call(w.hwnd, monitorNearest)
		mi := monitorInfo{Size: uint32(unsafe.Sizeof(monitorInfo{}))}
		procGetMonitorInfoW.Call(mon, uintptr(unsafe.Pointer(&mi)))
		// full is set first: the frame (frame_windows.go) works out the borders by it while the style changes.
		w.full = true
		procSetWindowLongW.Call(w.hwnd, gwlStyle, w.style&^wsOverlappedWindow)
		r := mi.Monitor
		procSetWindowPos.Call(w.hwnd, 0, uintptr(r.Left), uintptr(r.Top), uintptr(r.Right-r.Left), uintptr(r.Bottom-r.Top),
			swpNoZOrder|swpNoOwnerZOrder|swpFrameChanged)
		w.tellState()
		return
	}
	w.full = false
	procSetWindowLongW.Call(w.hwnd, gwlStyle, w.style)
	procSetWindowPlace.Call(w.hwnd, uintptr(unsafe.Pointer(&w.placed)))
	procSetWindowPos.Call(w.hwnd, 0, 0, 0, 0, 0, swpNoZOrder|swpNoOwnerZOrder|swpFrameChanged|0x0001|0x0002)
	w.tellState()
}

func (w *window) tellState() {
	if w.onState != nil {
		w.onState(w.state())
	}
}

// firstInstance keeps one Nodo Play: a second start brings the open window to the front and ends.
func firstInstance() bool {
	name, _ := windows.UTF16PtrFromString(`Local\NodoPlay`)
	_, err := windows.CreateMutex(nil, false, name)
	if err != windows.ERROR_ALREADY_EXISTS {
		return true
	}
	title, _ := windows.UTF16PtrFromString("Nodo Play")
	if h, _, _ := procFindWindowW.Call(0, uintptr(unsafe.Pointer(title))); h != 0 {
		procShowWindow.Call(h, swRestore)
		procSetForegroundWin.Call(h)
	}
	return false
}

func messageBox(text string, icon uintptr) {
	t, _ := windows.UTF16PtrFromString(text)
	c, _ := windows.UTF16PtrFromString("Nodo Play")
	procMessageBoxW.Call(0, uintptr(unsafe.Pointer(t)), uintptr(unsafe.Pointer(c)), icon)
}

func fatal(lg *log.Logger, text string) {
	lg.Print(text)
	messageBox(text, mbIconError)
}

// noWebView: Windows 10 without Microsoft Edge WebView2 (Windows 11 always has it). The download page opens.
func noWebView(lg *log.Logger) {
	lg.Print("WebView2 runtime missing")
	messageBox("Nodo Play necesita el componente Microsoft Edge WebView2, que Windows 11 ya trae.\n\n"+
		"Se abrirá la página de Microsoft para instalarlo; después abra Nodo Play otra vez.", mbIconInfo)
	op, _ := windows.UTF16PtrFromString("open")
	u, _ := windows.UTF16PtrFromString("https://developer.microsoft.com/microsoft-edge/webview2/")
	procShellExecuteW.Call(0, uintptr(unsafe.Pointer(op)), uintptr(unsafe.Pointer(u)), 0, 0, 1)
}
