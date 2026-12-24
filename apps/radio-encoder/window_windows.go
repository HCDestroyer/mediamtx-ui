package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"flag"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime/debug"
	"strconv"
	"strings"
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

// windowTitle is the window's name in the taskbar; a second booth (other settings) adds its file's name.
var windowTitle = "Nodo Radio Cabina"

const (
	mbIconError = 0x10
	mbIconInfo  = 0x40
	swRestore   = 9
)

// window opens the booth in its own window: the local API on 127.0.0.1 and the interface in WebView2.
func window(args []string) {
	fs := flag.NewFlagSet("window", flag.ExitOnError)
	settings := fs.String("settings", windowSettings(), "the settings file")
	hidden := fs.Bool("min", false, "start in the notification area, without showing the window")
	_ = fs.Parse(args)
	path := *settings
	start := autostart{value: "NodoRadioCabina", args: "window -min"}
	lock := "NodoRadioCabina"
	if abs, err := filepath.Abs(path); err == nil && !strings.EqualFold(abs, windowSettings()) {
		// Another station on the same computer: its own window, next to the usual one.
		path = abs
		sum := sha256.Sum256([]byte(strings.ToLower(abs)))
		lock += "-" + hex.EncodeToString(sum[:8])
		windowTitle += " (" + strings.TrimSuffix(filepath.Base(abs), filepath.Ext(abs)) + ")"
		start = autostart{value: lock, args: `window -min -settings "` + abs + `"`}
	}
	if !firstInstance(lock) {
		return
	}
	_ = os.MkdirAll(filepath.Dir(path), 0o700)
	lf, _ := os.OpenFile(filepath.Join(filepath.Dir(path), "cabina.log"), os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	lg := log.New(lf, "", log.LstdFlags)
	lg.Printf("Nodo Radio Cabina %s starting", version)
	keepCrash(filepath.Join(filepath.Dir(path), "cabina-fallo.log"))
	b, err := booth.Open(path, findFFmpeg(""), version)
	if err != nil {
		messageBox("No se pudieron leer los ajustes de la cabina: "+err.Error(), mbIconError)
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	b.SetHost(start)
	b.ServeRemote(web.UI())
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
	tr := newTray(win.hwnd, b)
	win.tray = tr
	defer tr.remove()
	win.onHide = func(hidden bool) {
		w.Dispatch(func() { w.Eval("window.__cabinaHidden = " + strconv.FormatBool(hidden)) })
	}
	go keepAwake(ctx, b.OnAir)
	if *hidden {
		win.hide()
	}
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

// keepCrash leaves the report of a crash in path, added to the ones before: a window program has nowhere to print it.
func keepCrash(path string) {
	if st, err := os.Stat(path); err == nil && st.Size() > 1<<20 {
		_ = os.Remove(path)
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return
	}
	defer f.Close() // SetCrashOutput keeps its own handle
	_ = debug.SetCrashOutput(f, debug.CrashOptions{})
}

// firstInstance says whether no other window runs this booth; otherwise it brings that one forward.
func firstInstance(lock string) bool {
	name, _ := windows.UTF16PtrFromString(`Local\` + lock)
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
