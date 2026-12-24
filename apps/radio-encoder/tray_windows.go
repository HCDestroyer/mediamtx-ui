package main

import (
	"context"
	"errors"
	"os"
	"runtime"
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	"nodo/radioenc/booth"
)

// The notification area: closing the window leaves the booth there, on the air. Its icon says whether it is on the
// air, a click brings the window back, and its menu goes on or off the air and ends the program.

var (
	procShellNotifyIcon    = shell32.NewProc("Shell_NotifyIconW")
	procLoadImageW         = user32.NewProc("LoadImageW")
	procCreatePopupMenu    = user32.NewProc("CreatePopupMenu")
	procAppendMenuW        = user32.NewProc("AppendMenuW")
	procTrackPopupMenu     = user32.NewProc("TrackPopupMenu")
	procDestroyMenu        = user32.NewProc("DestroyMenu")
	procGetCursorPos       = user32.NewProc("GetCursorPos")
	procRegisterWindowMsg  = user32.NewProc("RegisterWindowMessageW")
	procIsIconic           = user32.NewProc("IsIconic")
	procDestroyWindow      = user32.NewProc("DestroyWindow")
	procIsWindowVisible    = user32.NewProc("IsWindowVisible")
	kernel32               = windows.NewLazySystemDLL("kernel32.dll")
	procSetThreadExecState = kernel32.NewProc("SetThreadExecutionState")
	procGetModuleHandleW   = kernel32.NewProc("GetModuleHandleW")
)

const (
	wmTray        = 0x8000 + 77 // WM_APP + 77; the window's own messages use WM_APP alone
	wmNull        = 0
	wmLButtonUp   = 0x0202
	wmRButtonUp   = 0x0205
	ninBalloonHit = 0x0405
	swHide        = 0
	swShow        = 5

	nimAdd, nimModify, nimDelete                = 0, 1, 2
	nifMessage, nifIcon, nifTip, nifInfo        = 1, 2, 4, 0x10
	niifUser                                    = 4
	mfString, mfSeparator                       = 0, 0x800
	tpmRightButton, tpmReturnCmd                = 2, 0x100
	menuOpen, menuAir, menuQuit                 = 1, 2, 3
	mbYesNo, mbIconWarning, mbDefButton2        = 4, 0x30, 0x100
	idYes                                       = 6
	esContinuous, esSystem               uint32 = 0x80000000, 1
)

type notifyIconData struct {
	Size            uint32
	Hwnd            uintptr
	ID              uint32
	Flags           uint32
	CallbackMessage uint32
	Icon            uintptr
	Tip             [128]uint16
	State           uint32
	StateMask       uint32
	Info            [256]uint16
	Version         uint32
	InfoTitle       [64]uint16
	InfoFlags       uint32
	GUID            windows.GUID
	BalloonIcon     uintptr
}

type tray struct {
	hwnd    uintptr
	b       *booth.Booth
	icon    uintptr
	created uintptr // the message Explorer sends when it starts again, without its icons
	done    chan struct{}

	mu   sync.Mutex
	on   bool // what its tip says
	live bool
	told bool // the balloon that says where the booth went was shown
}

func newTray(hwnd uintptr, b *booth.Booth) *tray {
	t := &tray{hwnd: hwnd, b: b, done: make(chan struct{})}
	mod, _, _ := procGetModuleHandleW.Call(0)
	t.icon, _, _ = procLoadImageW.Call(mod, 1, 1 /* IMAGE_ICON */, 16, 16, 0)
	if t.icon == 0 { // a build without its resources
		t.icon, _, _ = procLoadImageW.Call(0, 32512 /* IDI_APPLICATION */, 1, 0, 0, 0x8000 /* LR_SHARED */)
	}
	name, _ := windows.UTF16PtrFromString("TaskbarCreated")
	t.created, _, _ = procRegisterWindowMsg.Call(uintptr(unsafe.Pointer(name)))
	t.on, t.live = b.OnAir(), b.Live()
	t.notify(nimAdd, "", "")
	go t.follow()
	return t
}

// follow keeps the icon's tip up to date.
func (t *tray) follow() {
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for {
		select {
		case <-t.done:
			return
		case <-tick.C:
		}
		on, live := t.b.OnAir(), t.b.Live()
		t.mu.Lock()
		same := on == t.on && live == t.live
		t.on, t.live = on, live
		t.mu.Unlock()
		if !same {
			t.notify(nimModify, "", "")
		}
	}
}

func (t *tray) notify(what uintptr, title, text string) {
	d := notifyIconData{Hwnd: t.hwnd, ID: 1, Flags: nifMessage | nifIcon | nifTip, CallbackMessage: wmTray, Icon: t.icon}
	d.Size = uint32(unsafe.Sizeof(d))
	t.mu.Lock()
	tip := windowTitle + " · Fuera del aire"
	if t.live {
		tip = windowTitle + " · Al aire"
	} else if t.on {
		tip = windowTitle + " · Sin conexión con el servidor"
	}
	t.mu.Unlock()
	put(d.Tip[:], tip)
	if text != "" {
		d.Flags |= nifInfo
		d.InfoFlags = niifUser
		put(d.InfoTitle[:], title)
		put(d.Info[:], text)
	}
	procShellNotifyIcon.Call(what, uintptr(unsafe.Pointer(&d)))
}

func put(dst []uint16, s string) {
	u, _ := windows.UTF16FromString(s)
	copy(dst[:len(dst)-1], u)
}

func (t *tray) remove() {
	close(t.done)
	t.notify(nimDelete, "", "")
}

// menu shows the icon's menu and answers what was chosen.
func (t *tray) menu() uintptr {
	m, _, _ := procCreatePopupMenu.Call()
	defer procDestroyMenu.Call(m)
	add := func(flags, id uintptr, text string) {
		p, _ := windows.UTF16PtrFromString(text)
		procAppendMenuW.Call(m, flags, id, uintptr(unsafe.Pointer(p)))
	}
	add(mfString, menuOpen, "Abrir la cabina")
	air := "Salir al aire"
	if t.b.OnAir() {
		air = "Cortar el aire"
	}
	add(mfString, menuAir, air)
	add(mfSeparator, 0, "")
	add(mfString, menuQuit, "Cerrar el programa")
	var at struct{ X, Y int32 }
	procGetCursorPos.Call(uintptr(unsafe.Pointer(&at)))
	procSetForegroun.Call(t.hwnd) // or the menu would stay open when clicking elsewhere
	id, _, _ := procTrackPopupMenu.Call(m, tpmRightButton|tpmReturnCmd, uintptr(at.X), uintptr(at.Y), 0, t.hwnd, 0)
	procPostMessageW.Call(t.hwnd, wmNull, 0, 0)
	return id
}

// trayMessage is the window's part of the notification area: the icon's clicks, and the X, which hides the window.
func (f *frame) trayMessage(msg, _, lp uintptr) (uintptr, bool) {
	t := f.tray
	switch msg {
	case t.created:
		t.notify(nimAdd, "", "")
		return 0, false
	case wmClose:
		if t.b.Window().CloseExits {
			f.quit()
		} else {
			f.hide()
			t.sayWhere()
		}
		return 0, true
	case wmTray:
		switch lp & 0xffff {
		case wmLButtonUp, ninBalloonHit:
			f.show()
		case wmRButtonUp:
			switch t.menu() {
			case menuOpen:
				f.show()
			case menuAir:
				if t.b.OnAir() {
					if ask("¿Cortar el aire? Los oyentes dejarán de recibir esta cabina.") {
						go t.b.SetOnAir(false)
					}
				} else if ask("¿Salir al aire? Los oyentes empezarán a recibir esta cabina.") {
					go func() {
						if errors.Is(t.b.SetOnAir(true), booth.ErrNoOutputs) {
							t.notify(nimModify, windowTitle, "Falta el servidor al que transmitir: agrégalo en Salidas.")
						}
					}()
				}
			case menuQuit:
				f.quit()
			}
		}
		return 0, true
	}
	return 0, false
}

// sayWhere tells, once per run, that the program is still there.
func (t *tray) sayWhere() {
	if t.told {
		return
	}
	t.told = true
	text := "La cabina sigue abierta aquí. Para cerrarla del todo, clic derecho en este icono."
	if t.b.Live() {
		text = "La cabina sigue al aire. Para cerrarla del todo, clic derecho en este icono."
	}
	t.notify(nimModify, windowTitle, text)
}

func (f *frame) hide() {
	procShowWindow.Call(f.hwnd, swHide)
}

func (f *frame) show() {
	if v, _, _ := procIsWindowVisible.Call(f.hwnd); v == 0 {
		procShowWindow.Call(f.hwnd, swShow)
	}
	if m, _, _ := procIsIconic.Call(f.hwnd); m != 0 {
		procShowWindow.Call(f.hwnd, swRestore)
	}
	procSetForegroun.Call(f.hwnd)
}

// quit ends the program, asking first while it is on the air.
func (f *frame) quit() {
	if f.tray.b.OnAir() && !ask("La cabina está al aire. ¿Cerrarla y cortar la emisión?") {
		return
	}
	procDestroyWindow.Call(f.hwnd)
}

func ask(text string) bool {
	t, _ := windows.UTF16PtrFromString(text)
	c, _ := windows.UTF16PtrFromString(windowTitle)
	r, _, _ := procMessageBoxW.Call(theFrame.hwnd, uintptr(unsafe.Pointer(t)), uintptr(unsafe.Pointer(c)), mbYesNo|mbIconWarning|mbDefButton2)
	return r == idYes
}

// keepAwake keeps the computer from going to sleep while the booth is on the air (its screen may turn off).
func keepAwake(ctx context.Context, onAir func() bool) {
	runtime.LockOSThread() // Windows keeps the request per thread
	defer runtime.UnlockOSThread()
	set := func(on bool) {
		v := esContinuous
		if on {
			v |= esSystem
		}
		procSetThreadExecState.Call(uintptr(v))
	}
	defer set(false)
	was := false
	t := time.NewTicker(time.Second)
	defer t.Stop()
	for {
		if on := onAir(); on != was {
			was = on
			set(on)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// autostart opens the booth with the user's session, in the notification area: a value of the Run key.
type autostart struct{ value, args string }

const runKey = `Software\Microsoft\Windows\CurrentVersion\Run`

func (a autostart) command() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	return `"` + exe + `" ` + a.args
}

func (a autostart) Autostart() bool {
	k, err := registry.OpenKey(registry.CURRENT_USER, runKey, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer k.Close()
	v, _, err := k.GetStringValue(a.value)
	return err == nil && v == a.command()
}

func (a autostart) SetAutostart(on bool) error {
	k, _, err := registry.CreateKey(registry.CURRENT_USER, runKey, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	if on {
		return k.SetStringValue(a.value, a.command())
	}
	if err := k.DeleteValue(a.value); err != nil && err != registry.ErrNotExist {
		return err
	}
	return nil
}
