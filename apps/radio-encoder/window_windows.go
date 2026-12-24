package main

import (
	"context"
	"flag"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"time"
	"unsafe"

	webview2 "github.com/jchv/go-webview2"
	"golang.org/x/sys/windows"

	"nodo/radioenc/booth"
	"nodo/radioenc/web"
)

var (
	user32           = windows.NewLazySystemDLL("user32.dll")
	procMessageBoxW  = user32.NewProc("MessageBoxW")
	procFindWindowW  = user32.NewProc("FindWindowW")
	procShowWindow   = user32.NewProc("ShowWindow")
	procSetForegroun = user32.NewProc("SetForegroundWindow")
	shell32          = windows.NewLazySystemDLL("shell32.dll")
	procShellExecute = shell32.NewProc("ShellExecuteW")
)

const (
	windowTitle = "Nodo Radio Cabina"
	mbIconError = 0x10
	mbIconInfo  = 0x40
	swRestore   = 9
)

// window opens the booth in its own window: the local API on 127.0.0.1 and the interface in WebView2.
func window(args []string) {
	fs := flag.NewFlagSet("window", flag.ExitOnError)
	settings := fs.String("settings", windowSettings(), "the settings file")
	_ = fs.Parse(args)
	if !firstInstance() {
		return
	}
	path := *settings
	_ = os.MkdirAll(filepath.Dir(path), 0o700)
	lf, _ := os.OpenFile(filepath.Join(filepath.Dir(path), "cabina.log"), os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	lg := log.New(lf, "", log.LstdFlags)
	lg.Printf("Nodo Radio Cabina %s starting", version)
	b, err := booth.Open(path, findFFmpeg(""), version)
	if err != nil {
		messageBox("No se pudieron leer los ajustes de la cabina: "+err.Error(), mbIconError)
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	b.Start(ctx)
	defer b.Close()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		messageBox("La cabina no encontró un puerto libre en este equipo: "+err.Error(), mbIconError)
		return
	}
	s := booth.NewWindowServer(b, web.UI())
	srv := &http.Server{Handler: s, ReadHeaderTimeout: 10 * time.Second}
	go func() { _ = srv.Serve(ln) }()
	defer srv.Close()

	w := webview2.NewWithOptions(webview2.WebViewOptions{
		DataPath:  filepath.Join(filepath.Dir(path), "WebView2"),
		AutoFocus: true,
		WindowOptions: webview2.WindowOptions{
			Title: windowTitle, Width: 1280, Height: 760, IconId: 1, Center: true,
		},
	})
	if w == nil {
		noWebView(lg)
		return
	}
	defer w.Destroy()
	w.SetSize(1024, 640, webview2.HintMin)
	win := &frame{hwnd: uintptr(w.Window())}
	win.own(func(state string) {
		w.Dispatch(func() { w.Eval("window.__cabinaFrame && window.__cabinaFrame(" + strconv.Quote(state) + ")") })
	})
	binds := map[string]any{
		"cabinaDrag":       win.drag,
		"cabinaMinimize":   win.minimize,
		"cabinaMaximize":   win.toggleMaximize,
		"cabinaClose":      win.close,
		"cabinaState":      win.state,
		"cabinaLog":        func(line string) { lg.Print("page ", line) },
		"cabinaPickFile":   func(current string) string { return pickTextFile(win.hwnd, current) },
		"cabinaPickFolder": func() string { return pickFolder(win.hwnd) },
		"cabinaPickAudio":  func(current string) string { return pickAudioFile(win.hwnd, current) },
	}
	for name, f := range binds {
		if err := w.Bind(name, f); err != nil {
			lg.Printf("bind %s: %v", name, err)
		}
	}
	w.Init(pageLog + titleBar)
	w.Navigate(s.Enter(ln.Addr().String()))
	w.Run()
	lg.Print("window closed")
}

func firstInstance() bool {
	name, _ := windows.UTF16PtrFromString(`Local\NodoRadioCabina`)
	_, err := windows.CreateMutex(nil, false, name)
	if err != windows.ERROR_ALREADY_EXISTS {
		return true
	}
	title, _ := windows.UTF16PtrFromString(windowTitle)
	if h, _, _ := procFindWindowW.Call(0, uintptr(unsafe.Pointer(title))); h != 0 {
		procShowWindow.Call(h, swRestore)
		procSetForegroun.Call(h)
	}
	return false
}

func messageBox(text string, icon uintptr) {
	t, _ := windows.UTF16PtrFromString(text)
	c, _ := windows.UTF16PtrFromString(windowTitle)
	procMessageBoxW.Call(0, uintptr(unsafe.Pointer(t)), uintptr(unsafe.Pointer(c)), icon)
}

// noWebView: Windows 10 without Microsoft Edge WebView2 (Windows 11 always has it). The download page opens.
func noWebView(lg *log.Logger) {
	lg.Print("WebView2 runtime missing")
	messageBox("La cabina necesita el componente Microsoft Edge WebView2, que Windows 11 ya trae.\n\n"+
		"Se abrirá la página de Microsoft para instalarlo; después abra la cabina otra vez.", mbIconInfo)
	op, _ := windows.UTF16PtrFromString("open")
	u, _ := windows.UTF16PtrFromString("https://developer.microsoft.com/microsoft-edge/webview2/")
	procShellExecute.Call(0, uintptr(unsafe.Pointer(op)), uintptr(unsafe.Pointer(u)), 0, 0, 1)
}
