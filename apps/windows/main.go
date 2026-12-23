// Nodo Play for Windows: the Nodo TV of the operator's server in a window of its own, with FFmpeg playing every
// channel's audio (AC3 and MP2 too, which the browser alone leaves silent). Build: apps/windows/build.sh.
package main

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strconv"

	webview2 "github.com/jchv/go-webview2"
)

// version is written by build.sh.
var version = "dev"

// bridge is put in every page before its own scripts: window.nodoPlay for the launcher and Nodo TV, F11 and a double
// click for full screen.
const bridge = `(function () {
  window.nodoPlay = {
    version: %q,
    open: function (req) { return window.nodoPlayOpen(req); },
    stop: function () { return window.nodoPlayStop(); },
    server: function (base) { return window.nodoPlayServer(base); },
    base: function (origin) { return window.nodoPlayBase(origin); },
    fullscreen: function () { return window.nodoPlayFullscreen(); },
    exit: function () { return window.nodoPlayExit(); },
    saved: function () { return window.nodoPlaySaved(); },
    remember: function (list, current) { return window.nodoPlayRemember(list, current || ""); }
  };
  document.addEventListener("keydown", function (ev) {
    if (ev.key === "F11") { ev.preventDefault(); window.nodoPlayFullscreen(); }
  }, true);
  document.addEventListener("dblclick", function (ev) {
    if (ev.target && ev.target.tagName === "VIDEO") window.nodoPlayFullscreen();
  }, true);
})();`

func main() {
	if !firstInstance() {
		return
	}
	data := filepath.Join(os.Getenv("LOCALAPPDATA"), "NodoPlay")
	_ = os.MkdirAll(data, 0o755)
	lg := openLog(filepath.Join(data, "nodo-play.log"))
	lg.Printf("Nodo Play %s starting", version)

	exe, _ := os.Executable()
	ffmpeg := filepath.Join(filepath.Dir(exe), "ffmpeg.exe")
	if _, err := os.Stat(ffmpeg); err != nil {
		lg.Printf("ffmpeg.exe missing next to the app: %v", err)
	}
	lns, port, err := listenLocal(data, lg)
	if err != nil {
		fatal(lg, "Nodo Play no encontró un puerto libre en este equipo: "+err.Error())
		return
	}
	lg.Printf("local port %d", port)
	servers := &Servers{log: lg, port: port, local: map[string]*proxied{}}
	player, err := NewPlayer(ffmpeg, filepath.Join(data, "canal"), lg, servers.Upstream)
	if err != nil {
		fatal(lg, "No se pudo preparar la carpeta de la app: "+err.Error())
		return
	}
	servers.player = player
	defer player.Stop()
	serveLocal(lns, servers, lg)
	saved := &Saved{path: filepath.Join(data, "servidores.json")}

	w := webview2.NewWithOptions(webview2.WebViewOptions{
		DataPath:  filepath.Join(data, "WebView2"),
		AutoFocus: true,
		WindowOptions: webview2.WindowOptions{
			Title: "Nodo Play", Width: 1280, Height: 720, IconId: 1, Center: true,
		},
	})
	if w == nil {
		noWebView(lg)
		return
	}
	defer w.Destroy()
	win := &window{hwnd: uintptr(w.Window())}
	win.ownTitleBar(func(state string) {
		w.Dispatch(func() { w.Eval("window.__nodoPlayFrame && window.__nodoPlayFrame(" + strconv.Quote(state) + ")") })
	})
	win.maximize()

	must(lg, w.Bind("nodoPlayOpen", func(req OpenRequest) (map[string]string, error) {
		u, err := player.Open(req)
		if err != nil {
			lg.Printf("open: %v", err)
			return nil, err
		}
		return map[string]string{"url": u}, nil
	}))
	must(lg, w.Bind("nodoPlayStop", func() { player.Stop() }))
	must(lg, w.Bind("nodoPlayServer", func(base string) (string, error) { return servers.Open(base) }))
	must(lg, w.Bind("nodoPlayBase", func(origin string) string { return servers.BaseOf(origin) }))
	must(lg, w.Bind("nodoPlayFullscreen", func() { win.toggleFullscreen() }))
	must(lg, w.Bind("nodoPlayExit", func() { w.Terminate() }))
	must(lg, w.Bind("nodoPlaySaved", func() savedServers { return saved.Load() }))
	must(lg, w.Bind("nodoPlayRemember", func(list []string, current string) error { return saved.Store(list, current) }))
	must(lg, w.Bind("nodoPlayDrag", func() { win.drag() }))
	must(lg, w.Bind("nodoPlayMinimize", func() { win.minimize() }))
	must(lg, w.Bind("nodoPlayMaximize", func() { win.toggleMaximize() }))
	must(lg, w.Bind("nodoPlayClose", func() { win.close() }))
	must(lg, w.Bind("nodoPlayState", func() string { return win.state() }))
	// titleBar goes in as it is: its styles have % signs.
	w.Init(fmt.Sprintf(bridge, version) + titleBar)
	w.Navigate(servers.launcher() + "/")
	w.Run()
	lg.Printf("Nodo Play closed")
}

func must(lg *log.Logger, err error) {
	if err != nil {
		lg.Printf("bind: %v", err)
	}
}

// openLog writes to the app's folder, starting over when the log passes 2 MB.
func openLog(path string) *log.Logger {
	if st, err := os.Stat(path); err == nil && st.Size() > 2<<20 {
		_ = os.Rename(path, path+".1")
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return log.New(os.Stderr, "", log.LstdFlags)
	}
	return log.New(f, "", log.LstdFlags)
}
