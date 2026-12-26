package main

import (
	"context"
	"net"
	"net/http"
	"path/filepath"
	"runtime"
	"time"
	"unsafe"

	webview2 "github.com/jchv/go-webview2"
	"golang.org/x/sys/windows"

	"nodo/enlace/link"
	"nodo/enlace/web"
)

var (
	user32               = windows.NewLazySystemDLL("user32.dll")
	procMessageBoxW      = user32.NewProc("MessageBoxW")
	procFindWindowW      = user32.NewProc("FindWindowW")
	procShowWindow       = user32.NewProc("ShowWindow")
	procSetForeground    = user32.NewProc("SetForegroundWindow")
	procSetWindowLongPtr = user32.NewProc("SetWindowLongPtrW")
	procCallWindowProc   = user32.NewProc("CallWindowProcW")
	procShellExecute     = windows.NewLazySystemDLL("shell32.dll").NewProc("ShellExecuteW")
	procSetExecState     = windows.NewLazySystemDLL("kernel32.dll").NewProc("SetThreadExecutionState")
	procDwmSetAttribute  = windows.NewLazySystemDLL("dwmapi.dll").NewProc("DwmSetWindowAttribute")
)

const (
	windowTitle = "Nodo Enlace"

	mbIconError   = 0x10
	mbIconInfo    = 0x40
	mbAskYesNo    = 0x04 | 0x30 | 0x100 // yes and no, a warning, «no» first
	idYes         = 6
	swRestore     = 9
	wmClose       = 0x0010
	gwlpWndProc   = ^uintptr(3) // -4
	dwmDarkTitle  = 20
	esContinuous  = 0x80000000
	esSystemAwake = 0x00000001
)

// window opens the program in its own window: its page, served on 127.0.0.1, in WebView2.
func window() {
	name, _ := windows.UTF16PtrFromString(`Local\NodoEnlace`)
	if _, err := windows.CreateMutex(nil, false, name); err == windows.ERROR_ALREADY_EXISTS {
		title, _ := windows.UTF16PtrFromString(windowTitle)
		if h, _, _ := procFindWindowW.Call(0, uintptr(unsafe.Pointer(title))); h != 0 {
			procShowWindow.Call(h, swRestore)
			procSetForeground.Call(h)
		}
		return
	}
	a, err := link.Open(settingsPath(), version)
	if err != nil {
		messageBox(0, "No se pudieron leer los ajustes de Nodo Enlace: "+err.Error(), mbIconError)
		return
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		messageBox(0, "Nodo Enlace no encontró un puerto libre en este equipo: "+err.Error(), mbIconError)
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	a.Start(ctx)
	defer a.Close()
	s := link.NewServer(a, web.UI())
	srv := &http.Server{Handler: s, ReadHeaderTimeout: 10 * time.Second}
	go func() { _ = srv.Serve(ln) }()
	defer srv.Close()
	go keepAwake(ctx, a.Live)

	w := webview2.NewWithOptions(webview2.WebViewOptions{
		DataPath:      filepath.Join(filepath.Dir(settingsPath()), "WebView2"),
		AutoFocus:     true,
		WindowOptions: webview2.WindowOptions{Title: windowTitle, Width: 1180, Height: 800, IconId: 1, Center: true},
	})
	if w == nil {
		noWebView()
		return
	}
	defer w.Destroy()
	w.SetSize(420, 520, webview2.HintMin)
	h := uintptr(w.Window())
	dark := int32(1)
	procDwmSetAttribute.Call(h, dwmDarkTitle, uintptr(unsafe.Pointer(&dark)), 4)
	askToClose(h, a.Live)
	w.Navigate(s.Enter(ln.Addr().String()))
	w.Run()
}

// askToClose asks before a click on the X cuts a stream.
func askToClose(h uintptr, live func() bool) {
	var old uintptr
	old, _, _ = procSetWindowLongPtr.Call(h, gwlpWndProc, windows.NewCallback(func(h, msg, wp, lp uintptr) uintptr {
		if msg == wmClose && live() &&
			messageBox(h, "Se está transmitiendo por aquí. Si cierras Nodo Enlace se corta la señal.\n\n¿Cerrar de todos modos?", mbAskYesNo) != idYes {
			return 0
		}
		r, _, _ := procCallWindowProc.Call(old, h, msg, wp, lp)
		return r
	}))
}

func messageBox(owner uintptr, text string, kind uintptr) uintptr {
	t, _ := windows.UTF16PtrFromString(text)
	c, _ := windows.UTF16PtrFromString(windowTitle)
	r, _, _ := procMessageBoxW.Call(owner, uintptr(unsafe.Pointer(t)), uintptr(unsafe.Pointer(c)), kind)
	return r
}

// noWebView: Windows 10 without Microsoft Edge WebView2 (Windows 11 always has it). The download page opens.
func noWebView() {
	messageBox(0, "Nodo Enlace necesita el componente Microsoft Edge WebView2, que Windows 11 ya trae.\n\n"+
		"Se abrirá la página de Microsoft para instalarlo; después abre Nodo Enlace otra vez.", mbIconInfo)
	op, _ := windows.UTF16PtrFromString("open")
	u, _ := windows.UTF16PtrFromString("https://developer.microsoft.com/microsoft-edge/webview2/")
	procShellExecute.Call(0, uintptr(unsafe.Pointer(op)), uintptr(unsafe.Pointer(u)), 0, 0, 1)
}

// keepAwake keeps the computer from sleeping while it streams.
func keepAwake(ctx context.Context, live func() bool) {
	runtime.LockOSThread() // Windows keeps the request per thread
	defer runtime.UnlockOSThread()
	defer procSetExecState.Call(esContinuous)
	was := false
	t := time.NewTicker(time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		if on := live(); on != was {
			was = on
			state := uintptr(esContinuous)
			if on {
				state |= esSystemAwake
			}
			procSetExecState.Call(state)
		}
	}
}
